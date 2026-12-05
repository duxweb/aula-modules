package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/host"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/task"
	"github.com/robfig/cron/v3"
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// OpsService manages dynamic cron schedules, queue job history, multi-worker stats, and ops AI tools.
type OpsService struct {
	kit       *aula.Kit
	mu        sync.Mutex
	reloadMu  sync.Mutex
	reloadGen uint64
	runner    *cron.Cron
	runCtx    context.Context
	started   bool
	running   map[uint64]bool
}

// NewOps creates an OpsService bound to kit.
func NewOps(kit *aula.Kit) *OpsService {
	return &OpsService{
		kit:     kit,
		running: map[uint64]bool{},
	}
}

// ScheduledJobInput carries fields for creating or updating a scheduled job.
type ScheduledJobInput struct {
	Name            string `json:"name"`
	TaskKey         string `json:"task_key"`
	CronExpr        string `json:"cron_expr"`
	Timezone        string `json:"timezone"`
	Mode            string `json:"mode"`
	Queue           string `json:"queue"`
	Params          string `json:"params"`
	AllowConcurrent bool   `json:"allow_concurrent"`
	Enabled         bool   `json:"enabled"`
	Description     string `json:"description"`
}

// QueueJobQuery filters persisted queue job records.
type QueueJobQuery struct {
	Queue    string
	Worker   string
	Status   string
	Keyword  string
	Page     int
	PageSize int
}

// QueueItemView merges event-declared metadata with live runa/queue counts.
type QueueItemView struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	LabelKey    string   `json:"label_key,omitempty"`
	Description string   `json:"description,omitempty"`
	Driver      string   `json:"driver"`
	Workers     []string `json:"workers"`
	Pending     int64    `json:"pending"`
	Delayed     int64    `json:"delayed"`
	Reserved    int64    `json:"reserved"`
	Failed      int64    `json:"failed"`
	Module      string   `json:"module,omitempty"`
}

// WorkerItemView merges event-declared metadata with live runa/queue worker stats.
type WorkerItemView struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	LabelKey    string   `json:"label_key,omitempty"`
	Description string   `json:"description,omitempty"`
	Queues      []string `json:"queues"`
	Concurrency int      `json:"concurrency"`
	Instances   int      `json:"instances"`
	Status      string   `json:"status"`
	Processed   int64    `json:"processed"`
	Succeeded   int64    `json:"succeeded"`
	Failed      int64    `json:"failed"`
	Retried     int64    `json:"retried"`
	Module      string   `json:"module,omitempty"`
}

// QueueSummaryView summarizes queue backlog, worker capacity, and 24h DB throughput.
type QueueSummaryView struct {
	TotalPending     int64   `json:"total_pending"`
	TotalDelayed     int64   `json:"total_delayed"`
	TotalReserved    int64   `json:"total_reserved"`
	TotalFailed      int64   `json:"total_failed"`
	WorkerGroups     int     `json:"worker_groups"`
	OnlineWorkers    int     `json:"online_workers"`
	TotalConcurrency int     `json:"total_concurrency"`
	Last1hTotal      int64   `json:"last_1h_total"`
	Last24hTotal     int64   `json:"last_24h_total"`
	Last24hSucceeded int64   `json:"last_24h_succeeded"`
	Last24hFailed    int64   `json:"last_24h_failed"`
	SuccessRate      float64 `json:"success_rate"`
	JobsPerMinute    float64 `json:"jobs_per_minute"`
	AvgDurationMs    int64   `json:"avg_duration_ms"`
	P95DurationMs    int64   `json:"p95_duration_ms"`
	HourlyProcessed  []int64 `json:"hourly_processed"`
	HourlyFailed     []int64 `json:"hourly_failed"`
}

// QueueOverview aggregates live queue/worker views with summary metrics.
type QueueOverview struct {
	Queues  []QueueItemView  `json:"queues"`
	Workers []WorkerItemView `json:"workers"`
	Summary QueueSummaryView `json:"summary"`
}

// ValidateAndPreviewCron parses a 5-field cron expression or descriptor and returns the next count run times.
func ValidateAndPreviewCron(expr, timezone string, count int) ([]time.Time, error) {
	spec := strings.TrimSpace(expr)
	if spec == "" {
		return nil, errors.New("cron expression is required")
	}
	if count <= 0 {
		count = 5
	}
	if count > 20 {
		count = 20
	}
	loc := time.Local
	if tz := strings.TrimSpace(timezone); tz != "" {
		loaded, err := time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
		}
		loc = loaded
	}
	sched, err := cronParser.Parse(spec)
	if err != nil {
		return nil, fmt.Errorf("invalid cron expression: %w", err)
	}
	now := time.Now().In(loc)
	runs := make([]time.Time, 0, count)
	cursor := now
	for range count {
		next := sched.Next(cursor)
		if next.IsZero() {
			break
		}
		runs = append(runs, next)
		cursor = next
	}
	return runs, nil
}

// RegisterBuiltins registers default & maintenance queues/workers and built-in maintenance tasks.
func (s *OpsService) RegisterBuiltins() error {
	if err := s.kit.AddQueueWorker(aula.WorkerDefinition{
		Name:        queue.DefaultWorker,
		Label:       "Default worker",
		LabelKey:    "system.queue.workerDefault",
		Description: "General purpose queue worker",
		Concurrency: queue.DefaultConcurrency,
	}); err != nil {
		return err
	}
	if err := s.kit.AddQueue(aula.QueueDefinition{
		Name:        queue.DefaultQueue,
		Label:       "Default queue",
		LabelKey:    "system.queue.queueDefault",
		Description: "General asynchronous jobs and events",
		Workers:     []string{queue.DefaultWorker},
	}); err != nil {
		return err
	}
	if err := s.kit.AddQueueWorker(aula.WorkerDefinition{
		Name:        "maintenance",
		Label:       "Maintenance worker",
		LabelKey:    "system.queue.workerMaintenance",
		Description: "Dedicated worker for cleanup and scheduled housekeeping",
		Concurrency: 2,
	}); err != nil {
		return err
	}
	if err := s.kit.AddQueue(aula.QueueDefinition{
		Name:        "maintenance",
		Label:       "Maintenance queue",
		LabelKey:    "system.queue.queueMaintenance",
		Description: "Scheduled housekeeping and log retention tasks",
		Workers:     []string{"maintenance"},
		Retry:       2,
		TimeoutSec:  120,
	}); err != nil {
		return err
	}

	builtins := []struct {
		spec    aula.ScheduledTask
		handler aula.TaskHandler
	}{
		{
			spec: aula.ScheduledTask{
				Key:          "system.logs.cleanup",
				Label:        "Clean expired audit logs",
				LabelKey:     "system.schedule.taskLogsCleanup",
				Description:  "Delete audit log records older than the retention window",
				DefaultCron:  "0 3 * * *",
				DefaultQueue: "maintenance",
				AIAllowed:    true,
				Params: []aula.ScheduledTaskParam{
					{Name: "days", Label: "Retention days", Default: "90", Description: "Delete logs older than this many days"},
				},
			},
			handler: func(ctx context.Context, params map[string]any) error {
				if s.kit.DB() == nil {
					return nil
				}
				days := intParam(params, "days", 90)
				cutoff := time.Now().AddDate(0, 0, -days)
				_, err := s.kit.DB().Use[model.Log]().Where(oro.Field("CreatedAt").Lt(cutoff)).Delete(ctx)
				return err
			},
		},
		{
			spec: aula.ScheduledTask{
				Key:          "system.sessions.cleanup",
				Label:        "Clean expired sessions",
				LabelKey:     "system.schedule.taskSessionsCleanup",
				Description:  "Remove expired administrator login sessions",
				DefaultCron:  "30 3 * * *",
				DefaultQueue: "maintenance",
				AIAllowed:    true,
			},
			handler: func(ctx context.Context, _ map[string]any) error {
				if s.kit.DB() == nil {
					return nil
				}
				_, err := s.kit.DB().Use[model.Session]().Where(oro.Field("Expires").Lt(time.Now().Unix())).Delete(ctx)
				return err
			},
		},
		{
			spec: aula.ScheduledTask{
				Key:          "system.queue.cleanup",
				Label:        "Clean queue job history",
				LabelKey:     "system.schedule.taskQueueCleanup",
				Description:  "Delete completed or failed queue job records older than the retention window",
				DefaultCron:  "0 4 * * *",
				DefaultQueue: "maintenance",
				AIAllowed:    true,
				Params: []aula.ScheduledTaskParam{
					{Name: "days", Label: "Retention days", Default: "30", Description: "Delete finished queue records older than this many days"},
				},
			},
			handler: func(ctx context.Context, params map[string]any) error {
				days := intParam(params, "days", 30)
				_, err := s.PurgeQueueJobs(ctx, "completed", days)
				return err
			},
		},
		{
			spec: aula.ScheduledTask{
				Key:          "system.schedule.cleanup",
				Label:        "Clean schedule run logs",
				LabelKey:     "system.schedule.taskScheduleCleanup",
				Description:  "Delete historical scheduled task run logs older than the retention window",
				DefaultCron:  "15 4 * * *",
				DefaultQueue: "maintenance",
				AIAllowed:    true,
				Params: []aula.ScheduledTaskParam{
					{Name: "days", Label: "Retention days", Default: "30", Description: "Delete schedule run logs older than this many days"},
				},
			},
			handler: func(ctx context.Context, params map[string]any) error {
				if s.kit.DB() == nil {
					return nil
				}
				days := intParam(params, "days", 30)
				cutoff := time.Now().AddDate(0, 0, -days)
				_, err := s.kit.DB().Use[model.ScheduleRunLog]().Where(oro.Field("StartedAt").Lt(cutoff)).Delete(ctx)
				return err
			},
		},
	}
	for _, item := range builtins {
		if err := s.kit.AddScheduledTask(item.spec, item.handler); err != nil {
			return err
		}
	}
	return nil
}

// InstallQueueObserver attaches push and execution middleware on Runa's queue registry to persist job history.
func (s *OpsService) InstallQueueObserver() {
	if s.kit == nil || s.kit.Queues() == nil {
		return
	}
	s.kit.Queues().UsePush(func(next queue.PushHandlerFunc) queue.PushHandlerFunc {
		return func(ctx context.Context, queueName string, job *queue.JobMessage) (string, error) {
			id, err := next(ctx, queueName, job)
			if err != nil || s.kit.DB() == nil || job == nil {
				return id, err
			}
			status := "pending"
			if job.RunAt.After(job.CreatedAt.Add(time.Second)) {
				status = "delayed"
			}
			record := model.QueueJobRecord{
				JobID:      id,
				Queue:      queueName,
				JobName:    job.Name,
				TaskName:   extractTaskName(job),
				Status:     status,
				Attempt:    job.Attempt,
				MaxAttempt: job.MaxAttempt,
				Payload:    storeQueuePayload(job.Payload),
				QueuedAt:   job.CreatedAt,
				RunAt:      job.RunAt,
			}
			_, _ = s.kit.DB().Use[model.QueueJobRecord]().Create(context.Background(), &record)
			return id, nil
		}
	})
	s.kit.Queues().Use(queue.All, func(next queue.HandlerFunc) queue.HandlerFunc {
		return func(ctx context.Context, message *queue.JobMessage) error {
			started := time.Now()
			workerName := aula.QueueWorkerFromContext(ctx)
			if s.kit.DB() != nil && message != nil {
				s.upsertQueueJobStart(message, workerName, started)
			}
			err := next(ctx, message)
			if s.kit.DB() != nil && message != nil {
				finished := time.Now()
				durationMs := finished.Sub(started).Milliseconds()
				status := "succeeded"
				errMsg := ""
				if err != nil {
					errMsg = truncateString(err.Error(), 4096)
					if message.Attempt < message.MaxAttempt {
						status = "retried"
					} else {
						status = "failed"
					}
				}
				_, _ = s.kit.DB().Use[model.QueueJobRecord]().
					Where(oro.Field("JobID").Eq(message.ID)).
					Update(context.Background(), map[string]any{
						"Worker":     workerName,
						"Status":     status,
						"Attempt":    message.Attempt,
						"Error":      errMsg,
						"DurationMs": durationMs,
						"FinishedAt": finished,
					})
			}
			return err
		}
	})
}

func (s *OpsService) upsertQueueJobStart(message *queue.JobMessage, workerName string, started time.Time) {
	affected, err := s.kit.DB().Use[model.QueueJobRecord]().
		Where(oro.Field("JobID").Eq(message.ID)).
		Update(context.Background(), map[string]any{
			"Worker":    workerName,
			"Status":    "running",
			"Attempt":   message.Attempt,
			"StartedAt": started,
		})
	if err == nil && affected > 0 {
		return
	}
	record := model.QueueJobRecord{
		JobID:      message.ID,
		Queue:      message.Queue,
		Worker:     workerName,
		JobName:    message.Name,
		TaskName:   extractTaskName(message),
		Status:     "running",
		Attempt:    message.Attempt,
		MaxAttempt: message.MaxAttempt,
		Payload:    storeQueuePayload(message.Payload),
		QueuedAt:   message.CreatedAt,
		RunAt:      message.RunAt,
		StartedAt:  &started,
	}
	_, _ = s.kit.DB().Use[model.QueueJobRecord]().Create(context.Background(), &record)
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

// HostUnit returns a Runa host.Unit that runs the DB-backed dynamic cron scheduler during serve.
func (s *OpsService) HostUnit() host.Unit {
	return &opsScheduleHost{ops: s, status: host.Created}
}

type opsScheduleHost struct {
	ops    *OpsService
	mu     sync.Mutex
	status host.Status
}

func (*opsScheduleHost) Name() string { return "system.schedule" }

func (h *opsScheduleHost) Status() host.Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status
}

func (h *opsScheduleHost) Start(ctx context.Context) error {
	h.mu.Lock()
	if h.status == host.Running || h.status == host.Starting {
		h.mu.Unlock()
		return nil
	}
	h.status = host.Starting
	h.mu.Unlock()

	if err := h.ops.StartScheduler(ctx); err != nil {
		h.mu.Lock()
		h.status = host.Failed
		h.mu.Unlock()
		return err
	}
	h.mu.Lock()
	h.status = host.Running
	h.mu.Unlock()
	return nil
}

func (h *opsScheduleHost) Stop(ctx context.Context) error {
	h.mu.Lock()
	h.status = host.Stopping
	h.mu.Unlock()
	err := h.ops.StopScheduler(ctx)
	h.mu.Lock()
	if err != nil {
		h.status = host.Failed
	} else {
		h.status = host.Stopped
	}
	h.mu.Unlock()
	return err
}

// StartScheduler loads enabled scheduled jobs from the database and starts the cron loop.
func (s *OpsService) StartScheduler(ctx context.Context) error {
	s.mu.Lock()
	s.started = true
	s.runCtx = ctx
	s.mu.Unlock()
	return s.ReloadScheduler(ctx)
}

// StopScheduler stops the cron loop and waits for active jobs or ctx cancellation.
func (s *OpsService) StopScheduler(ctx context.Context) error {
	s.mu.Lock()
	s.reloadGen++
	runner := s.runner
	s.runner = nil
	s.started = false
	s.mu.Unlock()
	if runner == nil {
		return nil
	}
	stopped := runner.Stop()
	select {
	case <-stopped.Done():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ReloadScheduler rebuilds the active cron runner from database records when the scheduler is running.
// Concurrent reloads are serialized and guarded by a monotonic generation counter so stale schedules
// can never overwrite newer state or resurrect a stopped scheduler.
func (s *OpsService) ReloadScheduler(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()

	s.mu.Lock()
	started := s.started
	runCtx := s.runCtx
	if !started || s.kit.DB() == nil {
		s.mu.Unlock()
		return nil
	}
	s.reloadGen++
	gen := s.reloadGen
	s.mu.Unlock()
	if runCtx == nil {
		runCtx = context.Background()
	}
	jobs, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("Enabled").Eq(true)).Get(ctx)
	if err != nil {
		return err
	}
	nextRunner := cron.New(cron.WithParser(cronParser))
	for _, job := range jobs {
		loc := time.Local
		if tz := strings.TrimSpace(job.Timezone); tz != "" {
			if loaded, tzErr := time.LoadLocation(tz); tzErr == nil {
				loc = loaded
			}
		}
		sched, parseErr := cronParser.Parse(strings.TrimSpace(job.CronExpr))
		if parseErr != nil {
			continue
		}
		jobID := job.ID
		nextRunner.Schedule(&locSchedule{sched: sched, loc: loc}, cron.FuncJob(func() {
			_, _ = s.RunJob(runCtx, jobID, "cron")
		}))
	}

	s.mu.Lock()
	if !s.started || s.reloadGen != gen {
		s.mu.Unlock()
		return nil
	}
	nextRunner.Start()
	prev := s.runner
	s.runner = nextRunner
	s.mu.Unlock()
	if prev != nil {
		prev.Stop()
	}
	return nil
}

type locSchedule struct {
	sched cron.Schedule
	loc   *time.Location
}

func (l *locSchedule) Next(t time.Time) time.Time {
	return l.sched.Next(t.In(l.loc))
}

// ListTasks returns all event-registered and runa/task-registered schedulable tasks.
func (s *OpsService) ListTasks(ctx context.Context) ([]aula.ScheduledTask, error) {
	return s.kit.CollectScheduledTasks(ctx)
}

// ListJobs lists configured scheduled jobs with optional keyword and enabled filters.
func (s *OpsService) ListJobs(ctx context.Context, keyword, status string) ([]model.ScheduledJob, error) {
	q := s.kit.DB().Use[model.ScheduledJob]().OrderBy("ID")
	if status == "enabled" {
		q = q.Where(oro.Field("Enabled").Eq(true))
	} else if status == "disabled" {
		q = q.Where(oro.Field("Enabled").Eq(false))
	}
	rows, err := q.Get(ctx)
	if err != nil {
		return nil, err
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))
	out := make([]model.ScheduledJob, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		item := *row
		if kw != "" && !strings.Contains(strings.ToLower(item.Name), kw) && !strings.Contains(strings.ToLower(item.TaskKey), kw) && !strings.Contains(strings.ToLower(item.Description), kw) {
			continue
		}
		if item.Enabled {
			if runs, err := ValidateAndPreviewCron(item.CronExpr, item.Timezone, 1); err == nil && len(runs) > 0 {
				next := runs[0]
				item.NextRunAt = &next
			}
		} else {
			item.NextRunAt = nil
		}
		out = append(out, item)
	}
	return out, nil
}

// GetJob loads one scheduled job by ID.
func (s *OpsService) GetJob(ctx context.Context, id uint64) (*model.ScheduledJob, error) {
	row, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(id)).First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, errors.New("scheduled job not found")
	}
	if row.Enabled {
		if runs, previewErr := ValidateAndPreviewCron(row.CronExpr, row.Timezone, 1); previewErr == nil && len(runs) > 0 {
			next := runs[0]
			row.NextRunAt = &next
		}
	}
	return row, nil
}

// CreateJob validates and creates a scheduled job, then reloads the cron scheduler.
func (s *OpsService) CreateJob(ctx context.Context, input ScheduledJobInput) (*model.ScheduledJob, error) {
	row, err := s.prepareJob(ctx, model.ScheduledJob{}, input)
	if err != nil {
		return nil, err
	}
	created, err := s.kit.DB().Use[model.ScheduledJob]().Create(ctx, &row)
	if err != nil {
		return nil, err
	}
	_ = s.ReloadScheduler(ctx)
	return created, nil
}

// UpdateJob validates and updates an existing scheduled job, then reloads the cron scheduler.
func (s *OpsService) UpdateJob(ctx context.Context, id uint64, input ScheduledJobInput) (*model.ScheduledJob, error) {
	existing, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(id)).First(ctx)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("scheduled job not found")
	}
	row, err := s.prepareJob(ctx, *existing, input)
	if err != nil {
		return nil, err
	}
	if _, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(id)).Update(ctx, map[string]any{
		"Name":            row.Name,
		"TaskKey":         row.TaskKey,
		"OwnerID":         row.OwnerID,
		"CronExpr":        row.CronExpr,
		"Timezone":        row.Timezone,
		"Mode":            row.Mode,
		"Queue":           row.Queue,
		"Params":          row.Params,
		"AllowConcurrent": row.AllowConcurrent,
		"Enabled":         row.Enabled,
		"Description":     row.Description,
		"NextRunAt":       row.NextRunAt,
	}); err != nil {
		return nil, err
	}
	_ = s.ReloadScheduler(ctx)
	return &row, nil
}

// DeleteJob removes a scheduled job and its run logs, then reloads the cron scheduler.
func (s *OpsService) DeleteJob(ctx context.Context, id uint64) error {
	_, _ = s.kit.DB().Use[model.ScheduleRunLog]().Where(oro.Field("JobID").Eq(id)).Delete(ctx)
	_, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(id)).Delete(ctx)
	if err != nil {
		return err
	}
	_ = s.ReloadScheduler(ctx)
	return nil
}

// UpsertManagedJob creates or updates a module-managed scheduled job identified by ManagedKey.
func (s *OpsService) UpsertManagedJob(ctx context.Context, input aula.ManagedScheduledJob) (*model.ScheduledJob, error) {
	key := strings.TrimSpace(input.Key)
	if key == "" {
		return nil, errors.New("managed job key is required")
	}
	if s.kit.DB() == nil {
		return nil, nil
	}
	existing, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ManagedKey").Eq(key)).First(ctx)
	if err != nil {
		return nil, err
	}
	if existing != nil && input.PreserveSchedule {
		targetTaskKey := strings.TrimSpace(input.TaskKey)
		targetMode := strings.TrimSpace(input.Mode)
		if targetMode == "" {
			targetMode = existing.Mode
		}
		targetQueue := strings.TrimSpace(input.Queue)
		if targetMode == "queue" && targetQueue == "" {
			targetQueue = existing.Queue
		}
		if existing.TaskKey == targetTaskKey && existing.Mode == targetMode && existing.Queue == targetQueue {
			return existing, nil
		}
		updates := map[string]any{
			"TaskKey": targetTaskKey,
			"Mode":    targetMode,
			"Queue":   targetQueue,
		}
		if existing.LastStatus == "failed" && existing.TaskKey != targetTaskKey {
			updates["LastStatus"] = ""
			updates["LastError"] = ""
		}
		if _, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(existing.ID)).Update(ctx, updates); err != nil {
			return nil, err
		}
		existing.TaskKey = targetTaskKey
		existing.Mode = targetMode
		existing.Queue = targetQueue
		if _, cleared := updates["LastStatus"]; cleared {
			existing.LastStatus = ""
			existing.LastError = ""
		}
		_ = s.ReloadScheduler(ctx)
		return existing, nil
	}
	paramsJSON := ""
	if len(input.Params) > 0 {
		raw, err := json.Marshal(input.Params)
		if err != nil {
			return nil, err
		}
		paramsJSON = string(raw)
	}
	jobInput := ScheduledJobInput{
		Name:            input.Name,
		TaskKey:         input.TaskKey,
		CronExpr:        input.CronExpr,
		Timezone:        input.Timezone,
		Mode:            input.Mode,
		Queue:           input.Queue,
		Params:          paramsJSON,
		AllowConcurrent: input.AllowConcurrent,
		Enabled:         input.Enabled,
		Description:     input.Description,
	}
	if existing == nil {
		row, err := s.prepareJobWithOwner(ctx, model.ScheduledJob{ManagedKey: key}, jobInput, input.OwnerID)
		if err != nil {
			return nil, err
		}
		row.ManagedKey = key
		created, err := s.kit.DB().Use[model.ScheduledJob]().Create(ctx, &row)
		if err != nil {
			return nil, err
		}
		_ = s.ReloadScheduler(ctx)
		return created, nil
	}
	row, err := s.prepareJobWithOwner(ctx, *existing, jobInput, input.OwnerID)
	if err != nil {
		return nil, err
	}
	if _, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(existing.ID)).Update(ctx, map[string]any{
		"ManagedKey":      key,
		"Name":            row.Name,
		"TaskKey":         row.TaskKey,
		"OwnerID":         row.OwnerID,
		"CronExpr":        row.CronExpr,
		"Timezone":        row.Timezone,
		"Mode":            row.Mode,
		"Queue":           row.Queue,
		"Params":          row.Params,
		"AllowConcurrent": row.AllowConcurrent,
		"Enabled":         row.Enabled,
		"Description":     row.Description,
		"NextRunAt":       row.NextRunAt,
	}); err != nil {
		return nil, err
	}
	_ = s.ReloadScheduler(ctx)
	return &row, nil
}

// DeleteManagedJob removes all scheduled jobs matching ManagedKey and their run logs.
func (s *OpsService) DeleteManagedJob(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" || s.kit.DB() == nil {
		return nil
	}
	rows, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ManagedKey").Eq(key)).Get(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		_, _ = s.kit.DB().Use[model.ScheduleRunLog]().Where(oro.Field("JobID").Eq(row.ID)).Delete(ctx)
		if _, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(row.ID)).Delete(ctx); err != nil {
			return err
		}
	}
	_ = s.ReloadScheduler(ctx)
	return nil
}

func (s *OpsService) prepareJob(ctx context.Context, base model.ScheduledJob, input ScheduledJobInput) (model.ScheduledJob, error) {
	return s.prepareJobWithOwner(ctx, base, input, 0)
}

func (s *OpsService) prepareJobWithOwner(ctx context.Context, base model.ScheduledJob, input ScheduledJobInput, managedOwnerID uint64) (model.ScheduledJob, error) {
	name := strings.TrimSpace(input.Name)
	taskKey := strings.TrimSpace(input.TaskKey)
	cronExpr := strings.TrimSpace(input.CronExpr)
	if name == "" {
		return base, errors.New("job name is required")
	}
	if taskKey == "" {
		return base, errors.New("task key is required")
	}
	tasks, err := s.ListTasks(ctx)
	if err != nil {
		return base, err
	}
	found := false
	for _, t := range tasks {
		if t.Key == taskKey {
			if t.RunAsAdministrator {
				if managedOwnerID != 0 {
					base.OwnerID = managedOwnerID
				} else {
					actor, err := s.kit.ReportActor(ctx)
					if err != nil {
						return base, err
					}
					base.OwnerID = actor.ID
				}
			} else {
				base.OwnerID = 0
			}
			if input.Queue == "" {
				input.Queue = t.DefaultQueue
			}
			found = true
			break
		}
	}
	if !found {
		return base, fmt.Errorf("task %q is not registered", taskKey)
	}
	runs, err := ValidateAndPreviewCron(cronExpr, input.Timezone, 1)
	if err != nil {
		return base, err
	}
	mode := strings.ToLower(strings.TrimSpace(input.Mode))
	if mode != "direct" {
		mode = "queue"
	}
	queueName := strings.TrimSpace(input.Queue)
	if queueName == "" {
		queueName = queue.DefaultQueue
	}
	params := strings.TrimSpace(input.Params)
	if params != "" {
		var check map[string]any
		if err := json.Unmarshal([]byte(params), &check); err != nil {
			return base, fmt.Errorf("params must be a valid JSON object: %w", err)
		}
	}
	base.Name = name
	base.TaskKey = taskKey
	base.CronExpr = cronExpr
	base.Timezone = strings.TrimSpace(input.Timezone)
	base.Mode = mode
	base.Queue = queueName
	base.Params = params
	base.AllowConcurrent = input.AllowConcurrent
	base.Enabled = input.Enabled
	base.Description = strings.TrimSpace(input.Description)
	if base.Enabled && len(runs) > 0 {
		next := runs[0]
		base.NextRunAt = &next
	} else {
		base.NextRunAt = nil
	}
	return base, nil
}

const scheduledJobLockTTL = 5 * time.Minute

func (s *OpsService) acquireJobRunGuard(ctx context.Context, jobID uint64) (func(), bool, error) {
	var locker lock.Locker
	if s.kit != nil {
		locker = s.kit.Locker()
	}
	if locker != nil {
		key := fmt.Sprintf("system:schedule:job:%d", jobID)
		lease, ok, err := locker.Try(ctx, key, lock.TTL(scheduledJobLockTTL))
		if err != nil {
			return nil, false, err
		}
		if !ok {
			return nil, false, nil
		}
		renewCtx, stopRenew := context.WithCancel(context.WithoutCancel(ctx))
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(scheduledJobLockTTL / 3)
			defer ticker.Stop()
			for {
				select {
				case <-renewCtx.Done():
					return
				case <-ticker.C:
					_ = lease.Renew(renewCtx, scheduledJobLockTTL)
				}
			}
		}()
		release := func() {
			stopRenew()
			<-done
			relCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = lease.Release(relCtx)
		}
		return release, true, nil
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
		return nil, false, nil
	}
	return func() {
		s.mu.Lock()
		delete(s.running, jobID)
		s.mu.Unlock()
	}, true, nil
}

// RunJob triggers a scheduled job immediately (from cron, manual click, or AI tool) and records a run log.
func (s *OpsService) RunJob(ctx context.Context, id uint64, trigger string) (*model.ScheduleRunLog, error) {
	job, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(id)).First(ctx)
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, errors.New("scheduled job not found")
	}
	if trigger == "" {
		trigger = "manual"
	}
	if !job.AllowConcurrent {
		release, acquired, lockErr := s.acquireJobRunGuard(ctx, id)
		if lockErr != nil {
			return nil, lockErr
		}
		if !acquired {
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
			createdLog, _ := s.kit.DB().Use[model.ScheduleRunLog]().Create(ctx, &logRow)
			if createdLog != nil {
				return createdLog, nil
			}
			return &logRow, nil
		}
		defer release()
	}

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
	if createdLog, createErr := s.kit.DB().Use[model.ScheduleRunLog]().Create(ctx, &logRow); createErr == nil && createdLog != nil {
		logRow = *createdLog
	}

	queueJobID, execErr := s.kit.DispatchScheduledTask(ctx, job.TaskKey, params, job.Queue, job.Mode)
	finished := time.Now()
	durationMs := finished.Sub(started).Milliseconds()
	logRow.QueueJobID = queueJobID
	logRow.DurationMs = durationMs
	logRow.FinishedAt = &finished

	job.LastRunAt = &started
	job.LastDurationMs = durationMs
	job.RunCount++
	if execErr != nil {
		logRow.Status = "failed"
		logRow.Error = truncateString(execErr.Error(), 4096)
		job.LastStatus = "failed"
		job.LastError = logRow.Error
		job.FailCount++
	} else {
		if job.Mode == "queue" && queueJobID != "" {
			logRow.Status = "queued"
			job.LastStatus = "queued"
		} else {
			logRow.Status = "succeeded"
			job.LastStatus = "succeeded"
		}
		job.LastError = ""
	}
	if job.Enabled {
		if runs, previewErr := ValidateAndPreviewCron(job.CronExpr, job.Timezone, 1); previewErr == nil && len(runs) > 0 {
			next := runs[0]
			job.NextRunAt = &next
		}
	}
	if logRow.ID > 0 {
		_, _ = s.kit.DB().Use[model.ScheduleRunLog]().Where(oro.Field("ID").Eq(logRow.ID)).Update(ctx, map[string]any{
			"QueueJobID": logRow.QueueJobID,
			"Status":     logRow.Status,
			"Error":      logRow.Error,
			"DurationMs": logRow.DurationMs,
			"FinishedAt": logRow.FinishedAt,
		})
	}
	_, _ = s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(job.ID)).Update(ctx, map[string]any{
		"LastRunAt":      job.LastRunAt,
		"LastStatus":     job.LastStatus,
		"LastDurationMs": job.LastDurationMs,
		"LastError":      job.LastError,
		"NextRunAt":      job.NextRunAt,
		"RunCount":       job.RunCount,
		"FailCount":      job.FailCount,
	})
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
	base := s.kit.DB().Use[model.ScheduleRunLog]().Where(oro.Field("JobID").Eq(jobID))
	total, err := base.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := base.OrderByDesc("StartedAt").OrderByDesc("ID").Limit(pageSize).Offset((page - 1) * pageSize).Get(ctx)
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

// QueueOverview combines live runa/queue QueueInfo + WorkerInfo, event definitions, and 24h DB metrics.
func (s *OpsService) QueueOverview(ctx context.Context) (*QueueOverview, error) {
	defs, err := s.kit.CollectQueueDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	qMeta := make(map[string]aula.QueueDefinition, len(defs.Queues))
	for _, q := range defs.Queues {
		qMeta[q.Name] = q
	}
	wMeta := make(map[string]aula.WorkerDefinition, len(defs.Workers))
	for _, w := range defs.Workers {
		wMeta[w.Name] = w
	}

	overview := &QueueOverview{
		Summary: QueueSummaryView{
			HourlyProcessed: make([]int64, 24),
			HourlyFailed:    make([]int64, 24),
		},
	}
	if s.kit.Queues() != nil {
		for _, info := range s.kit.Queues().QueueInfo(ctx) {
			meta := qMeta[info.Name]
			label := meta.Label
			if label == "" {
				label = info.Name
			}
			overview.Queues = append(overview.Queues, QueueItemView{
				Name:        info.Name,
				Label:       label,
				LabelKey:    meta.LabelKey,
				Description: meta.Description,
				Driver:      info.Driver,
				Workers:     info.Workers,
				Pending:     info.Pending,
				Delayed:     info.Delayed,
				Reserved:    info.Reserved,
				Failed:      info.Failed,
				Module:      meta.Module,
			})
			overview.Summary.TotalPending += info.Pending
			overview.Summary.TotalDelayed += info.Delayed
			overview.Summary.TotalReserved += info.Reserved
			overview.Summary.TotalFailed += info.Failed
		}
		for _, info := range s.kit.Queues().WorkerInfo(ctx) {
			meta := wMeta[info.Name]
			label := meta.Label
			if label == "" {
				label = info.Name
			}
			overview.Workers = append(overview.Workers, WorkerItemView{
				Name:        info.Name,
				Label:       label,
				LabelKey:    meta.LabelKey,
				Description: meta.Description,
				Queues:      info.Queues,
				Concurrency: info.Concurrency,
				Instances:   info.Instances,
				Status:      info.Status,
				Processed:   info.Processed,
				Succeeded:   info.Succeeded,
				Failed:      info.Failed,
				Retried:     info.Retried,
				Module:      meta.Module,
			})
			overview.Summary.WorkerGroups++
			overview.Summary.OnlineWorkers += info.Instances
			overview.Summary.TotalConcurrency += info.Concurrency
		}
	}
	if s.kit.DB() != nil {
		now := time.Now()
		since := now.Add(-24 * time.Hour)
		hourAgo := now.Add(-time.Hour)
		recent, qErr := s.kit.DB().Use[model.QueueJobRecord]().Select("Status", "QueuedAt", "DurationMs").Where(oro.Field("QueuedAt").Gte(since)).Get(ctx)
		if qErr == nil {
			var durSum int64
			durations := make([]int64, 0, len(recent))
			for _, rec := range recent {
				if rec == nil {
					continue
				}
				overview.Summary.Last24hTotal++
				if rec.QueuedAt.After(hourAgo) {
					overview.Summary.Last1hTotal++
				}
				hourOffset := int(now.Sub(rec.QueuedAt) / time.Hour)
				if hourOffset < 0 {
					hourOffset = 0
				} else if hourOffset > 23 {
					hourOffset = 23
				}
				bucket := 23 - hourOffset
				overview.Summary.HourlyProcessed[bucket]++
				switch rec.Status {
				case "succeeded":
					overview.Summary.Last24hSucceeded++
				case "failed":
					overview.Summary.Last24hFailed++
					overview.Summary.HourlyFailed[bucket]++
				}
				if rec.DurationMs > 0 {
					durSum += rec.DurationMs
					durations = append(durations, rec.DurationMs)
				}
			}
			if len(durations) > 0 {
				overview.Summary.AvgDurationMs = durSum / int64(len(durations))
				sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
				p95Idx := int(float64(len(durations)-1) * 0.95)
				overview.Summary.P95DurationMs = durations[p95Idx]
			}
			if finished := overview.Summary.Last24hSucceeded + overview.Summary.Last24hFailed; finished > 0 {
				overview.Summary.SuccessRate = math.Round(float64(overview.Summary.Last24hSucceeded)*1000/float64(finished)) / 10
			} else {
				overview.Summary.SuccessRate = 100
			}
			if overview.Summary.Last1hTotal > 0 {
				overview.Summary.JobsPerMinute = math.Round(float64(overview.Summary.Last1hTotal)*10/60.0) / 10
			} else if overview.Summary.Last24hTotal > 0 {
				overview.Summary.JobsPerMinute = math.Round(float64(overview.Summary.Last24hTotal)*10/1440.0) / 10
			}
		}
	}
	return overview, nil
}

// ListQueueJobs returns filtered, paginated queue job records.
func (s *OpsService) ListQueueJobs(ctx context.Context, query QueueJobQuery) ([]model.QueueJobRecord, int64, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 || query.PageSize > 100 {
		query.PageSize = 20
	}
	q := s.kit.DB().Use[model.QueueJobRecord]()
	if v := strings.TrimSpace(query.Queue); v != "" {
		q = q.Where(oro.Field("Queue").Eq(v))
	}
	if v := strings.TrimSpace(query.Worker); v != "" {
		q = q.Where(oro.Field("Worker").Eq(v))
	}
	if v := strings.TrimSpace(query.Status); v != "" {
		q = q.Where(oro.Field("Status").Eq(v))
	}
	if kw := strings.TrimSpace(query.Keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where(oro.Or(
			oro.Field("JobID").Like(like),
			oro.Field("TaskName").Like(like),
			oro.Field("JobName").Like(like),
			oro.Field("Error").Like(like),
		))
	}
	total, err := q.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.OrderByDesc("QueuedAt").OrderByDesc("ID").Limit(query.PageSize).Offset((query.Page - 1) * query.PageSize).Get(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.QueueJobRecord, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			out = append(out, *row)
		}
	}
	return out, total, nil
}

// GetQueueJob returns a single queue job record by database ID.
func (s *OpsService) GetQueueJob(ctx context.Context, id uint64) (*model.QueueJobRecord, error) {
	row, err := s.kit.DB().Use[model.QueueJobRecord]().Where(oro.Field("ID").Eq(id)).First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, errors.New("queue job not found")
	}
	return row, nil
}

// RetryQueueJob re-enqueues a stored job onto Runa's queue registry.
func (s *OpsService) RetryQueueJob(ctx context.Context, id uint64) (string, error) {
	if s.kit.Queues() == nil {
		return "", errors.New("queue registry is not configured")
	}
	row, err := s.GetQueueJob(ctx, id)
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(row.Payload, truncatedPayloadMarker) || len(row.Payload) >= maxStoredQueuePayloadBytes {
		return "", errors.New("queue job payload was truncated and cannot be safely retried")
	}
	return s.kit.Queues().PushMessage(ctx, row.Queue, row.JobName, []byte(row.Payload), queue.PushOptions{
		Retry: row.MaxAttempt,
	})
}

// DeleteQueueJob removes one persisted queue job record.
func (s *OpsService) DeleteQueueJob(ctx context.Context, id uint64) error {
	_, err := s.kit.DB().Use[model.QueueJobRecord]().Where(oro.Field("ID").Eq(id)).Delete(ctx)
	return err
}

// PurgeQueueJobs deletes queue job history records matching status ("completed", "failed", or "all") and optional age.
func (s *OpsService) PurgeQueueJobs(ctx context.Context, status string, olderThanDays int) (int64, error) {
	if s.kit.DB() == nil {
		return 0, nil
	}
	q := s.kit.DB().Use[model.QueueJobRecord]()
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed":
		q = q.Where(oro.Field("Status").Eq("failed"))
	case "completed", "succeeded":
		q = q.Where(oro.Field("Status").In("succeeded", "failed"))
	}
	if olderThanDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -olderThanDays)
		q = q.Where(oro.Field("QueuedAt").Lt(cutoff))
	}
	return q.Delete(ctx)
}

// --- AI Tools ---

type aiScheduleListInput struct {
	Keyword string `json:"keyword,omitempty" desc:"Optional keyword to filter scheduled jobs"`
}

type aiScheduleSaveInput struct {
	ID              uint64         `json:"id,omitempty" desc:"Scheduled job ID when updating; omit to create"`
	Name            string         `json:"name" desc:"Display name of the scheduled job"`
	TaskKey         string         `json:"task_key" desc:"Registered task key (must have ai_allowed=true)"`
	CronExpr        string         `json:"cron_expr" desc:"5-field cron expression (e.g. '0 3 * * *') or descriptor ('@hourly', '@daily')"`
	Timezone        string         `json:"timezone,omitempty" desc:"Optional IANA timezone (e.g. Asia/Shanghai)"`
	Mode            string         `json:"mode,omitempty" desc:"Execution mode: 'queue' (default) or 'direct'"`
	Queue           string         `json:"queue,omitempty" desc:"Target queue name when mode is 'queue'"`
	Params          map[string]any `json:"params,omitempty" desc:"Optional task parameter object"`
	AllowConcurrent bool           `json:"allow_concurrent,omitempty" desc:"Whether overlapping runs are allowed"`
	Enabled         *bool          `json:"enabled,omitempty" desc:"Whether the schedule is active (defaults to true)"`
	Description     string         `json:"description,omitempty" desc:"Optional description"`
}

type aiScheduleRunInput struct {
	ID uint64 `json:"id" desc:"Scheduled job ID to trigger immediately"`
}

type aiQueueStatsInput struct{}

type aiQueueJobsInput struct {
	Queue    string `json:"queue,omitempty" desc:"Filter by queue name"`
	Worker   string `json:"worker,omitempty" desc:"Filter by worker name"`
	Status   string `json:"status,omitempty" desc:"Filter by status: pending, delayed, running, succeeded, retried, failed"`
	Keyword  string `json:"keyword,omitempty" desc:"Filter by job ID, task name, or error text"`
	Page     int    `json:"page,omitempty" desc:"Page number (default 1)"`
	PageSize int    `json:"page_size,omitempty" desc:"Items per page (default 20, max 50)"`
}

type aiQueueRetryInput struct {
	ID uint64 `json:"id" desc:"Queue job record ID to retry"`
}

// RegisterTools exposes scheduled task and queue inspection/management tools to the admin AI assistant.
func (s *OpsService) RegisterTools() error {
	if err := s.kit.RegisterTool(
		tool.Define[aiScheduleListInput, map[string]any]{
			Name:        "system.schedule.list",
			Description: "List all registered schedulable tasks and currently configured cron jobs with their status and next run times",
			Permission:  "system.schedule.list",
			Risk:        tool.Read,
			Handler: func(ctx context.Context, input aiScheduleListInput) (map[string]any, error) {
				tasks, err := s.ListTasks(ctx)
				if err != nil {
					return nil, err
				}
				jobs, err := s.ListJobs(ctx, input.Keyword, "")
				if err != nil {
					return nil, err
				}
				return map[string]any{"tasks": tasks, "jobs": jobs}, nil
			},
		},
		aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "ops", Label: "List scheduled tasks", LabelKey: "system.tool.scheduleList"},
	); err != nil {
		return err
	}

	if err := s.kit.RegisterTool(
		tool.Define[aiScheduleSaveInput, *model.ScheduledJob]{
			Name:        "system.schedule.save",
			Description: "Create or update a cron scheduled job for an AI-allowed registered task",
			Permission:  "system.schedule.create",
			Risk:        tool.Write,
			Handler: func(ctx context.Context, input aiScheduleSaveInput) (*model.ScheduledJob, error) {
				tasks, err := s.ListTasks(ctx)
				if err != nil {
					return nil, err
				}
				allowed := false
				for _, t := range tasks {
					if t.Key == strings.TrimSpace(input.TaskKey) {
						allowed = t.AIAllowed
						break
					}
				}
				if !allowed {
					return nil, fmt.Errorf("task %q is not registered or not allowed for AI scheduling", input.TaskKey)
				}
				enabled := true
				if input.Enabled != nil {
					enabled = *input.Enabled
				}
				paramsJSON := ""
				if len(input.Params) > 0 {
					raw, mErr := json.Marshal(input.Params)
					if mErr != nil {
						return nil, mErr
					}
					paramsJSON = string(raw)
				}
				req := ScheduledJobInput{
					Name:            input.Name,
					TaskKey:         input.TaskKey,
					CronExpr:        input.CronExpr,
					Timezone:        input.Timezone,
					Mode:            input.Mode,
					Queue:           input.Queue,
					Params:          paramsJSON,
					AllowConcurrent: input.AllowConcurrent,
					Enabled:         enabled,
					Description:     input.Description,
				}
				if input.ID > 0 {
					return s.UpdateJob(ctx, input.ID, req)
				}
				return s.CreateJob(ctx, req)
			},
		},
		aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "ops", Label: "Save scheduled task", LabelKey: "system.tool.scheduleSave"},
	); err != nil {
		return err
	}

	if err := s.kit.RegisterTool(
		tool.Define[aiScheduleRunInput, *model.ScheduleRunLog]{
			Name:        "system.schedule.run",
			Description: "Trigger a configured scheduled job immediately and return its run log",
			Permission:  "system.schedule.run",
			Risk:        tool.Write,
			Handler: func(ctx context.Context, input aiScheduleRunInput) (*model.ScheduleRunLog, error) {
				return s.RunJob(ctx, input.ID, "ai")
			},
		},
		aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "ops", Label: "Run scheduled task", LabelKey: "system.tool.scheduleRun"},
	); err != nil {
		return err
	}

	if err := s.kit.RegisterTool(
		tool.Define[aiQueueStatsInput, *QueueOverview]{
			Name:        "system.queue.stats",
			Description: "Inspect live queue backlogs, multi-worker online instances/concurrency, and 24-hour job throughput & failures",
			Permission:  "system.queue.list",
			Risk:        tool.Read,
			Handler: func(ctx context.Context, _ aiQueueStatsInput) (*QueueOverview, error) {
				return s.QueueOverview(ctx)
			},
		},
		aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "ops", Label: "Queue statistics", LabelKey: "system.tool.queueStats"},
	); err != nil {
		return err
	}

	if err := s.kit.RegisterTool(
		tool.Define[aiQueueJobsInput, map[string]any]{
			Name:        "system.queue.jobs",
			Description: "Query persisted queue job execution records filtered by queue, worker, status, or keyword",
			Permission:  "system.queue.list",
			Risk:        tool.Read,
			Handler: func(ctx context.Context, input aiQueueJobsInput) (map[string]any, error) {
				size := input.PageSize
				if size <= 0 {
					size = 20
				}
				if size > 50 {
					size = 50
				}
				rows, total, err := s.ListQueueJobs(ctx, QueueJobQuery{
					Queue:    input.Queue,
					Worker:   input.Worker,
					Status:   input.Status,
					Keyword:  input.Keyword,
					Page:     input.Page,
					PageSize: size,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"total": total, "items": rows}, nil
			},
		},
		aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "ops", Label: "List queue jobs", LabelKey: "system.tool.queueJobs"},
	); err != nil {
		return err
	}

	return s.kit.RegisterTool(
		tool.Define[aiQueueRetryInput, map[string]any]{
			Name:        "system.queue.retry",
			Description: "Retry a failed queue job by re-enqueueing its payload onto its original queue",
			Permission:  "system.queue.retry",
			Risk:        tool.Write,
			Handler: func(ctx context.Context, input aiQueueRetryInput) (map[string]any, error) {
				newJobID, err := s.RetryQueueJob(ctx, input.ID)
				if err != nil {
					return nil, err
				}
				return map[string]any{"retried_from": input.ID, "new_job_id": newJobID}, nil
			},
		},
		aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "ops", Label: "Retry queue job", LabelKey: "system.tool.queueRetry"},
	)
}

func intParam(params map[string]any, key string, fallback int) int {
	if params == nil {
		return fallback
	}
	raw, ok := params[key]
	if !ok || raw == nil {
		return fallback
	}
	switch v := raw.(type) {
	case int:
		if v > 0 {
			return v
		}
	case float64:
		if int(v) > 0 {
			return int(v)
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

const (
	maxStoredQueuePayloadBytes = 16384
	truncatedPayloadMarker     = "\n...[truncated]"
)

func storeQueuePayload(raw []byte) string {
	if len(raw) <= maxStoredQueuePayloadBytes {
		return string(raw)
	}
	return truncateString(string(raw), maxStoredQueuePayloadBytes-len(truncatedPayloadMarker)) + truncatedPayloadMarker
}

func truncateString(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
