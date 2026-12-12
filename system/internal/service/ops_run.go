package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/schedule"
)

const scheduledJobLockTTL = 5 * time.Minute

func (s *OpsService) tryRunJob(ctx context.Context, jobID uint64, fn func(context.Context) error) (bool, error) {
	if s.kit != nil && s.kit.Locker() != nil {
		key := fmt.Sprintf("system:schedule:job:%d", jobID)
		return lock.TryWith(ctx, s.kit.Locker(), key, fn, lock.TTL(scheduledJobLockTTL), lock.AutoRenew(true))
	}
	s.mu.Lock()
	if s.running == nil {
		s.running = map[uint64]bool{}
	}
	busy := s.running[jobID]
	if !busy {
		s.running[jobID] = true
	}
	s.mu.Unlock()
	if busy {
		return false, nil
	}
	defer func() {
		s.mu.Lock()
		delete(s.running, jobID)
		s.mu.Unlock()
	}()
	return true, fn(ctx)
}

// RunJob triggers a scheduled job immediately (from cron, manual click, or AI tool) and records a run log.
func (s *OpsService) RunJob(ctx context.Context, id uint64, trigger string) (*model.ScheduleRunLog, error) {
	return s.runJob(ctx, id, trigger, nil)
}

func (s *OpsService) runJob(ctx context.Context, id uint64, trigger string, registered *schedule.Info) (*model.ScheduleRunLog, error) {
	job, err := s.kit.DB().Use[model.ScheduledJob]().UsePrimary().Where(oro.Field("ID").Eq(id)).First(ctx)
	if err != nil {
		return nil, err
	}
	// Ignore callbacks from a retired or stale schedule on another replica.
	if registered != nil && (job == nil || !job.Enabled || strings.TrimSpace(job.CronExpr) != registered.Spec || strings.TrimSpace(job.Timezone) != registered.Timezone) {
		return nil, s.ReloadScheduler(ctx)
	}
	if job == nil {
		return nil, errors.New("scheduled job not found")
	}
	if trigger == "ai" {
		tasks, err := s.ListTasks(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := scheduledTask(tasks, job.TaskKey, true); err != nil {
			return nil, err
		}
	}
	if trigger == "cron" && !job.Enabled {
		return nil, nil
	}
	if trigger == "" {
		trigger = "manual"
	}
	if job.AllowConcurrent {
		return s.executeJob(ctx, job, trigger)
	}
	var result *model.ScheduleRunLog
	acquired, err := s.tryRunJob(ctx, id, func(work context.Context) error {
		row, err := s.executeJob(work, job, trigger)
		result = row
		return err
	})
	if err != nil || acquired {
		return result, err
	}
	now := time.Now()
	logRow := model.ScheduleRunLog{
		JobID:      job.ID,
		JobName:    job.Name,
		TaskKey:    job.TaskKey,
		Trigger:    trigger,
		Mode:       job.Mode,
		Queue:      job.Queue,
		Status:     "skipped",
		Params:     job.Params,
		Error:      "skipped because previous run is still active",
		StartedAt:  now,
		FinishedAt: &now,
	}
	return s.kit.DB().Use[model.ScheduleRunLog]().Create(ctx, &logRow)
}

// A lock prevents overlap, but a second replica can arrive after a short
// job finishes. Advance the due time and write the running log in the same
// transaction. Dispatch only after commit, outside the retryable callback.
func (s *OpsService) beginRun(ctx context.Context, job *model.ScheduledJob, row model.ScheduleRunLog) (*model.ScheduleRunLog, error) {
	db := s.kit.DB()
	if row.Trigger != "cron" {
		return db.Use[model.ScheduleRunLog]().Create(ctx, &row)
	}
	if job.NextRunAt != nil && job.NextRunAt.After(row.StartedAt) {
		return nil, nil
	}
	info := schedule.Info{Spec: strings.TrimSpace(job.CronExpr), Timezone: strings.TrimSpace(job.Timezone), Enabled: true}
	next := info.NextRunAt(row.StartedAt)
	if next.IsZero() {
		return nil, errors.New("scheduled job has no upcoming occurrence")
	}
	var log *model.ScheduleRunLog
	err := db.Transaction(ctx, func(tx *oro.DB) error {
		log = nil
		updated, err := tx.Use[model.ScheduledJob]().
			Where("ID", job.ID).Where("Enabled", true).
			Where("CronExpr", job.CronExpr).Where("Timezone", job.Timezone).
			Where(oro.Or(oro.Field("NextRunAt").IsNull(), oro.Field("NextRunAt").Lte(row.StartedAt))).
			Update(ctx, oro.Map{"NextRunAt": next})
		if err != nil || updated == 0 {
			return err
		}
		attempt := row
		log, err = tx.Use[model.ScheduleRunLog]().Create(ctx, &attempt)
		return err
	}, oro.TxAttempts(3))
	return log, err
}

func (s *OpsService) executeJob(ctx context.Context, job *model.ScheduledJob, trigger string) (*model.ScheduleRunLog, error) {
	params := map[string]any{}
	if strings.TrimSpace(job.Params) != "" {
		_ = json.Unmarshal([]byte(job.Params), &params)
	}
	if params == nil {
		params = map[string]any{}
	}
	// The scheduler sets the actor from the saved subscription, never from user parameters.
	delete(params, "_schedule_admin")
	if job.OwnerID != 0 {
		params["_schedule_admin"] = strconv.FormatUint(job.OwnerID, 10)
	}
	started := time.Now()
	logRow := model.ScheduleRunLog{
		JobID:     job.ID,
		JobName:   job.Name,
		TaskKey:   job.TaskKey,
		Trigger:   trigger,
		Mode:      job.Mode,
		Queue:     job.Queue,
		Status:    "running",
		Params:    job.Params,
		StartedAt: started,
	}
	createdLog, err := s.beginRun(ctx, job, logRow)
	if err != nil || createdLog == nil {
		return nil, err
	}
	logRow = *createdLog

	queueJobID, execErr := s.kit.DispatchScheduledTask(ctx, job.TaskKey, params, job.Queue, job.Mode)
	if execErr == nil {
		execErr = context.Cause(ctx)
	}
	finished := time.Now()
	durationMs := finished.Sub(started).Milliseconds()
	logRow.QueueJobID = queueJobID
	logRow.DurationMs = durationMs
	logRow.FinishedAt = &finished

	counts := oro.Map{"RunCount": oro.Increment(1)}
	switch {
	case execErr != nil:
		logRow.Status = "failed"
		logRow.Error = truncateString(execErr.Error(), 4096)
		counts["FailCount"] = oro.Increment(1)
	case job.Mode == "queue" && queueJobID != "":
		logRow.Status = "queued"
	default:
		logRow.Status = "succeeded"
	}

	// A task timeout must not leave the history record in the running state.
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err = s.kit.DB().Transaction(finishCtx, func(tx *oro.DB) error {
		if _, err := tx.Use[model.ScheduleRunLog]().Where("ID", logRow.ID).Update(finishCtx, oro.Map{
			"QueueJobID": logRow.QueueJobID, "Status": logRow.Status, "Error": logRow.Error,
			"DurationMs": logRow.DurationMs, "FinishedAt": logRow.FinishedAt,
		}); err != nil {
			return err
		}
		q := tx.Use[model.ScheduledJob]().Where("ID", job.ID)
		if _, err := q.Update(finishCtx, counts); err != nil {
			return err
		}
		// An earlier run may complete after a later one. Count both but
		// keep the status of the most recently started run.
		_, err := q.Where(oro.Or(oro.Field("LastRunAt").IsNull(), oro.Field("LastRunAt").Lte(started))).Update(finishCtx, oro.Map{
			"LastRunAt": started, "LastStatus": logRow.Status, "LastDurationMs": durationMs, "LastError": logRow.Error,
		})
		return err
	})
	if err != nil {
		return &logRow, errors.Join(execErr, err)
	}
	return &logRow, execErr
}

// ListJobLogs returns paginated execution history for one scheduled job.
func (s *OpsService) ListJobLogs(ctx context.Context, jobID uint64, page, pageSize int) ([]model.ScheduleRunLog, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	_, _, offset, err := (aula.PageQuery{Page: page, PageSize: pageSize}).Checked()
	if err != nil {
		return nil, 0, err
	}
	base := s.kit.DB().Use[model.ScheduleRunLog]().Where(oro.Field("JobID").Eq(jobID))
	total, err := base.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := base.OrderByDesc("StartedAt").OrderByDesc("ID").Limit(pageSize).Offset(offset).Get(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.ScheduleRunLog, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			out = append(out, *row)
		}
	}
	return out, total, nil
}
