package reportservice

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/task"
)

func paramID(params map[string]any, name string) (uint64, error) {
	id, err := strconv.ParseUint(fmt.Sprint(params[name]), 10, 64)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("expected a positive %s", name)
	}
	return id, nil
}

func reportScheduleKey(id uint64) string {
	return "report:snapshot:" + strconv.FormatUint(id, 10)
}

func (s *Service) RegisterJobs() error {
	k := s.Kit
	// Keep the durable generation handler separate from administrator-created subscriptions.
	k.Tasks().Register[map[string]any]("data.report.generate_export", func(ctx context.Context, item *task.TaskOf[map[string]any]) error {
		id, err := paramID(item.Payload, "export_id")
		if err != nil {
			return err
		}
		return s.generateExport(ctx, id)
	}, task.Meta("aula.internal", true))
	idParam := aula.ScheduledTaskParam{Name: "report_id", Label: "Report ID", Required: true}
	for _, entry := range []struct {
		spec    aula.ScheduledTask
		handler aula.TaskHandler
	}{
		{aula.ScheduledTask{Key: "data.report.snapshot", Label: "Generate report snapshot", LabelKey: "report.task.snapshot", RunAsAdministrator: true, Params: []aula.ScheduledTaskParam{idParam}}, func(ctx context.Context, p map[string]any) error {
			id, err := paramID(p, "report_id")
			if err != nil {
				return err
			}
			actor, err := paramID(p, "_schedule_admin")
			if err != nil {
				return err
			}
			ctx, err = k.WithReportActor(ctx, actor)
			if err != nil {
				return err
			}
			trigger := "cron"
			if p["trigger"] == "manual" {
				trigger = "manual"
			}
			if trigger == "manual" {
				if !k.ReportAllowed(ctx, "data.report.snapshot") {
					return aula.ReportPermissionDenied("data.report.snapshot")
				}
			} else {
				row, err := k.DB().Use[model.Report]().UsePrimary().Select("ID", "OwnerID", "Enabled", "Refresh").Where("ID", id).First(ctx)
				if err != nil || row == nil {
					return err
				}
				if !row.IsEnabled() || row.Refresh.Mode != "scheduled" {
					return nil
				}
				if !k.ReportAllowed(ctx, "data.report.snapshot") &&
					!(row.OwnerID == actor && (k.ReportAllowed(ctx, "data.report.create") || k.ReportAllowed(ctx, "data.report.edit"))) {
					return aula.ReportPermissionDenied("data.report.snapshot")
				}
			}
			_, err = s.Snapshot(ctx, id, trigger)
			return err
		}},
		{aula.ScheduledTask{Key: "data.report.export", Label: "Export a report", LabelKey: "report.task.export", RunAsAdministrator: true, AIAllowed: true, Params: []aula.ScheduledTaskParam{idParam, {Name: "format", Label: "File format", Default: "xlsx"}}}, func(ctx context.Context, p map[string]any) error {
			actor, err := paramID(p, "_schedule_admin")
			if err != nil {
				return err
			}
			id, err := paramID(p, "report_id")
			if err != nil {
				return err
			}
			ctx, err = k.WithReportActor(ctx, actor)
			if err != nil {
				return err
			}
			format, _ := p["format"].(string)
			_, _, err = s.Export(ctx, ExportInput{QueryInput: QueryInput{ReportID: id}, Format: format, Async: true})
			return err
		}},
		{aula.ScheduledTask{Key: "data.report.snapshots.cleanup", Label: "Clean report snapshots", LabelKey: "report.task.snapshotCleanup", DefaultCron: "15 3 * * *"}, func(ctx context.Context, _ map[string]any) error { return s.CleanupSnapshots(ctx) }},
		{aula.ScheduledTask{Key: "data.report.exports.cleanup", Label: "Clean expired exports", LabelKey: "report.task.exportCleanup", DefaultCron: "30 3 * * *"}, func(ctx context.Context, _ map[string]any) error { return s.cleanupExports(ctx) }},
		{aula.ScheduledTask{Key: "data.report.exports.recover", Label: "Recover stalled exports", LabelKey: "report.task.exportRecover", DefaultCron: "*/5 * * * *"}, func(ctx context.Context, _ map[string]any) error { return s.RecoverExports(ctx) }},
	} {
		entry.spec.DefaultQueue = "data"
		if err := k.AddScheduledTask(entry.spec, entry.handler); err != nil {
			return err
		}
	}
	return nil
}

type SnapshotJob struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func (s *Service) QueueSnapshot(ctx context.Context, id uint64) (SnapshotJob, error) {
	if !s.Kit.ReportAllowed(ctx, "data.report.snapshot") {
		return SnapshotJob{}, aula.ReportPermissionDenied("data.report.snapshot")
	}
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return SnapshotJob{}, err
	}
	row, err := s.Get(ctx, id, "")
	if err != nil {
		return SnapshotJob{}, err
	}
	if !row.IsEnabled() || row.Refresh.Mode != "scheduled" {
		return SnapshotJob{}, invalid("Enable scheduled refresh before requesting a snapshot")
	}
	job, err := s.dispatchSnapshot(ctx, id, actor.ID, "manual")
	return SnapshotJob{job, "pending"}, err
}

func (s *Service) dispatchSnapshot(ctx context.Context, id, owner uint64, trigger string) (string, error) {
	return s.Kit.DispatchScheduledTask(ctx, "data.report.snapshot", map[string]any{"report_id": strconv.FormatUint(id, 10), "_schedule_admin": strconv.FormatUint(owner, 10), "trigger": trigger}, "data", "queue")
}

// RecoverExports re-enqueues stalled export records via the unified queue.
func (s *Service) RecoverExports(ctx context.Context) error {
	return s.recoverExports(ctx, time.Now().UTC().Truncate(time.Second))
}

func (s *Service) syncReportSchedule(ctx context.Context, row *model.Report) error {
	if row == nil || row.ID == 0 {
		return nil
	}
	key := reportScheduleKey(row.ID)
	if row.Refresh.Mode != "scheduled" {
		return s.Kit.DeleteScheduledJob(ctx, key)
	}
	name := row.Name
	if name == "" {
		name = row.Slug
	}
	return s.Kit.UpsertScheduledJob(ctx, aula.ManagedScheduledJob{
		Key:         key,
		Name:        name,
		TaskKey:     "data.report.snapshot",
		OwnerID:     row.OwnerID,
		CronExpr:    row.Refresh.CronExpr,
		Timezone:    row.Refresh.Timezone,
		Mode:        "queue",
		Queue:       "data",
		Params:      map[string]any{"report_id": strconv.FormatUint(row.ID, 10)},
		Enabled:     row.IsEnabled(),
		Description: "/data/reports/v/" + row.Slug,
	})
}

func (s *Service) deleteReportSchedule(ctx context.Context, id uint64) error {
	if id == 0 {
		return nil
	}
	return s.Kit.DeleteScheduledJob(ctx, reportScheduleKey(id))
}

// SyncSchedules ensures built-in maintenance jobs and all scheduled reports are registered
// in the system's unified scheduled job registry.
func (s *Service) SyncSchedules(ctx context.Context) error {
	var failures error
	for _, job := range []aula.ManagedScheduledJob{
		{Key: "report:snapshots.cleanup", Name: "Clean report snapshots", TaskKey: "data.report.snapshots.cleanup", CronExpr: "15 3 * * *", Mode: "queue", Queue: "data", Enabled: true, PreserveSchedule: true},
		{Key: "report:exports.cleanup", Name: "Clean expired exports", TaskKey: "data.report.exports.cleanup", CronExpr: "30 3 * * *", Mode: "queue", Queue: "data", Enabled: true, PreserveSchedule: true},
		{Key: "report:exports.recover", Name: "Recover stalled exports", TaskKey: "data.report.exports.recover", CronExpr: "*/5 * * * *", Mode: "queue", Queue: "data", Enabled: true, PreserveSchedule: true},
	} {
		failures = errors.Join(failures, s.Kit.UpsertScheduledJob(ctx, job))
	}
	if s.Kit.DB() == nil {
		return failures
	}
	var cursor uint64
	for {
		rows, err := s.Kit.DB().Use[model.Report]().UsePrimary().Where(oro.Field("ID").Gt(cursor)).OrderBy("ID").Limit(200).Get(ctx)
		if err != nil {
			return errors.Join(failures, err)
		}
		if len(rows) == 0 {
			return failures
		}
		for _, row := range rows {
			cursor = row.ID
			if row.Refresh.Mode == "scheduled" {
				failures = errors.Join(failures, s.syncReportSchedule(ctx, row))
			}
		}
	}
}
