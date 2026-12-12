package service

import (
	"context"
	"errors"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/schedule"
)

// OpsService manages dynamic cron schedules, queue job history, multi-worker stats, and ops AI tools.
type OpsService struct {
	kit     *aula.Kit
	mu      sync.Mutex
	syncMu  sync.Mutex
	unit    *schedule.Unit
	running map[uint64]bool
}

// NewOps creates an OpsService bound to kit.
func NewOps(kit *aula.Kit) *OpsService {
	return &OpsService{
		kit:     kit,
		running: map[uint64]bool{},
	}
}

// RegisterBuiltins registers default & maintenance queues/workers and built-in maintenance tasks.
func (s *OpsService) RegisterBuiltins() error {
	if err := s.kit.AddWorkerQueue(
		aula.QueueDefinition{
			Name:        queue.DefaultQueue,
			Label:       "Default queue",
			LabelKey:    "system.queue.queueDefault",
			Description: "General asynchronous jobs and events",
		},
		aula.WorkerDefinition{
			Name:        queue.DefaultWorker,
			Label:       "Default worker",
			LabelKey:    "system.queue.workerDefault",
			Description: "General purpose queue worker",
			Concurrency: queue.DefaultConcurrency,
		},
	); err != nil {
		return err
	}
	if err := s.kit.AddWorkerQueue(
		aula.QueueDefinition{
			Name:        "maintenance",
			Label:       "Maintenance queue",
			LabelKey:    "system.queue.queueMaintenance",
			Description: "Scheduled housekeeping and log retention tasks",
			Retry:       2,
			TimeoutSec:  120,
		},
		aula.WorkerDefinition{
			Name:        "maintenance",
			Label:       "Maintenance worker",
			LabelKey:    "system.queue.workerMaintenance",
			Description: "Dedicated worker for cleanup and scheduled housekeeping",
			Concurrency: 2,
		},
	); err != nil {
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
				days, err := retentionDays(params, 90)
				if err != nil {
					return err
				}
				cutoff := time.Now().AddDate(0, 0, -days)
				_, err = s.kit.DB().Use[model.Log]().Where(oro.Field("CreatedAt").Lt(cutoff)).Delete(ctx)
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
				days, err := retentionDays(params, 30)
				if err != nil {
					return err
				}
				_, err = s.PurgeQueueJobs(ctx, "completed", days)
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
				days, err := retentionDays(params, 30)
				if err != nil {
					return err
				}
				cutoff := time.Now().AddDate(0, 0, -days)
				_, err = s.kit.DB().Use[model.ScheduleRunLog]().Where(oro.Field("StartedAt").Lt(cutoff)).Delete(ctx)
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

func retentionDays(params map[string]any, fallback int) (int, error) {
	raw, ok := params["days"]
	if !ok || raw == nil || raw == "" {
		return fallback, nil
	}
	days, ok := core.CastOK[int](raw)
	now := time.Now()
	if !ok || days <= 0 || days > now.Year()*366 || now.AddDate(0, 0, -days).Year() < 1 {
		return 0, errors.New("invalid retention period")
	}
	return days, nil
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
