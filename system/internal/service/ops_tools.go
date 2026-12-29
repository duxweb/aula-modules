package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/runa/ai/tool"
)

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
				jobs, err := s.ListJobs(ctx, "", "")
				if err != nil {
					return nil, err
				}
				taskByKey := make(map[string]aula.ScheduledTask, len(tasks))
				for _, spec := range tasks {
					taskByKey[spec.Key] = spec
				}
				var translate aula.Translate
				if s.kit != nil {
					translate = s.kit.TranslatorFor(s.kit.Locale(aula.LocaleFromContext(ctx)))
				}
				views := FilterAndDecorateJobs(jobs, taskByKey, translate, input.Keyword)
				return map[string]any{"tasks": tasks, "jobs": views}, nil
			},
		},
		aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "ops", Label: "List scheduled tasks", LabelKey: "system.tool.scheduleList"},
	); err != nil {
		return err
	}

	if err := s.kit.RegisterTool(
		tool.Define[aiScheduleSaveInput, *model.ScheduledJob]{
			Name:        "system.schedule.save",
			Description: "Create a schedule for an AI-enabled task. Updating a schedule also requires system.schedule.edit.",
			Permission:  "system.schedule.create",
			Risk:        tool.Write,
			Handler: func(ctx context.Context, input aiScheduleSaveInput) (*model.ScheduledJob, error) {
				if input.ID != 0 && !s.kit.AdminAllowed(ctx, "system.schedule.edit") {
					return nil, errors.New("permission system.schedule.edit is required")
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
					viaAI:           true,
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
			Description: "Trigger an AI-enabled scheduled job immediately and return its run log",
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
