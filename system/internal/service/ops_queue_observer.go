package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/task"
)

// History is best effort. Keep observer writes independent of a canceled job
// (using context.Background so writes also stay on the default/platform database
// in multi-database deployments) and bound their wait so a slow database cannot
// stall a queue indefinitely.
const queueHistoryTimeout = 2 * time.Second

// InstallQueueObserver records the producer and worker sides of a delivery.
func (s *OpsService) InstallQueueObserver() {
	if s.kit == nil || s.kit.Queues() == nil {
		return
	}
	s.kit.Queues().UsePush(func(next queue.PushHandlerFunc) queue.PushHandlerFunc {
		return func(ctx context.Context, name string, job *queue.JobMessage) (string, error) {
			id, err := next(ctx, name, job)
			if err != nil || s.kit.DB() == nil || job == nil || id == "" {
				return id, err
			}
			record := queueRecord(job)
			record.JobID, record.Queue = id, name
			record.Status = "pending"
			if job.RunAt.After(job.CreatedAt.Add(time.Second)) {
				record.Status = "delayed"
			}
			writeCtx, cancel := context.WithTimeout(context.Background(), queueHistoryTimeout)
			defer cancel()
			if _, err := s.insertQueueHistory(writeCtx, record); err != nil {
				s.kit.Logger().WarnContext(ctx, "could not record queued job", "job_id", id, "error", err)
			}
			return id, nil
		}
	})
	s.kit.Queues().Use(queue.All, s.observeQueueRun)
}

func (s *OpsService) observeQueueRun(next queue.HandlerFunc) queue.HandlerFunc {
	return func(ctx context.Context, msg *queue.JobMessage) (err error) {
		if s.kit.DB() == nil || msg == nil {
			return next(ctx, msg)
		}
		started := time.Now()
		worker := aula.QueueWorkerFromContext(ctx)
		if startErr := s.startQueueHistory(msg, worker, started); startErr != nil {
			s.kit.Logger().WarnContext(ctx, "could not record queue start", "job_id", msg.ID, "error", startErr)
		}
		defer func() {
			failure := err
			recovered := recover()
			if recovered != nil {
				failure = errors.New("queue job panic")
			} else if failure == nil {
				failure = ctx.Err()
			}
			if writeErr := s.finishQueueHistory(msg, worker, started, failure); writeErr != nil {
				s.kit.Logger().WarnContext(ctx, "could not record queue result", "job_id", msg.ID, "error", writeErr)
			}
			if recovered != nil {
				panic(recovered)
			}
		}()
		if err := ctx.Err(); err != nil {
			return err
		}
		return next(ctx, msg)
	}
}

func queueRecord(msg *queue.JobMessage) *model.QueueJobRecord {
	return &model.QueueJobRecord{
		JobID: msg.ID, Queue: msg.Queue, JobName: msg.Name, TaskName: extractTaskName(msg),
		Attempt: msg.Attempt, MaxAttempt: msg.MaxAttempt, Payload: storeQueuePayload(msg.Payload), Meta: storeQueueMeta(msg.Meta),
		QueuedAt: msg.CreatedAt, RunAt: msg.RunAt,
	}
}

// Either the worker or the producer may write first. The late insert must
// preserve an existing job, including one already completed by a fast worker.
func (s *OpsService) insertQueueHistory(ctx context.Context, record *model.QueueJobRecord) (int64, error) {
	return s.kit.DB().Use[model.QueueJobRecord]().UpsertMany(ctx, []*model.QueueJobRecord{record}, oro.ConflictBy("JobID").DoNothing())
}

func (s *OpsService) startQueueHistory(msg *queue.JobMessage, worker string, started time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), queueHistoryTimeout)
	defer cancel()
	advance := func() (int64, error) {
		updates := oro.Map{
			"Worker": worker, "Status": "running", "Attempt": msg.Attempt, "StartedAt": started,
			"Error": "", "DurationMs": 0, "FinishedAt": nil,
		}
		if meta := storeQueueMeta(msg.Meta); meta != "" {
			updates["Meta"] = meta
		}
		return s.kit.DB().Use[model.QueueJobRecord]().Where("JobID", msg.ID).
			Where(oro.Field("Attempt").Lt(msg.Attempt)).
			Update(ctx, updates)
	}
	if changed, err := advance(); err != nil || changed > 0 {
		return err
	}
	record := queueRecord(msg)
	record.Worker, record.Status, record.StartedAt = worker, "running", &started
	if added, err := s.insertQueueHistory(ctx, record); err != nil || added > 0 {
		return err
	}
	// The producer inserted its pending row between the update and the insert.
	_, err := advance()
	return err
}

func (s *OpsService) finishQueueHistory(msg *queue.JobMessage, worker string, started time.Time, runErr error) error {
	finished := time.Now()
	status, detail := "succeeded", ""
	if runErr != nil {
		detail = truncateString(runErr.Error(), 4096)
		status = "failed"
		// Runa numbers attempts from one and MaxAttempt counts retries.
		if msg.Attempt <= msg.MaxAttempt {
			status = "retried"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), queueHistoryTimeout)
	defer cancel()
	// A stale worker may return after its lease expired and a new delivery began.
	_, err := s.kit.DB().Use[model.QueueJobRecord]().Where("JobID", msg.ID).
		Where("Attempt", msg.Attempt).Where("Status", "running").
		Update(ctx, oro.Map{
			"Worker": worker, "Status": status, "Error": detail,
			"DurationMs": finished.Sub(started).Milliseconds(), "FinishedAt": finished,
		})
	return err
}

func extractTaskName(job *queue.JobMessage) string {
	if job == nil {
		return ""
	}
	if job.Name == queue.InternalTaskJob || job.Name == queue.InternalEventJob {
		var msg task.Message
		if json.Unmarshal(job.Payload, &msg) == nil && msg.Name != "" {
			return msg.Name
		}
	}
	return job.Name
}
