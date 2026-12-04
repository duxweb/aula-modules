package reportservice

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/queue"
)

func TestScheduledSnapshotSyncAndDispatch(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	permissions := []string{"data.report.create", "data.report.edit", "data.report.delete", "test.sales.list"}
	owner := adminContext(14, 0, permissions...)
	db, err := aula.OpenDatabase(owner, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "report.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	app := aula.New().Database(db)
	kit := app.Kit()
	if err = kit.Models(model.Report{}, model.ReportSnapshot{}); err != nil {
		t.Fatal(err)
	}
	if err = kit.AddQueueWorker(aula.WorkerDefinition{Name: "data", Label: "Data worker", Concurrency: 2}); err != nil {
		t.Fatal(err)
	}
	if err = kit.AddQueue(aula.QueueDefinition{Name: "data", Label: "Data jobs", Workers: []string{"data"}, Retry: 2, TimeoutSec: 300}); err != nil {
		t.Fatal(err)
	}
	svc := New(kit)
	if err = svc.RegisterJobs(); err != nil {
		t.Fatal(err)
	}
	managed := map[string]aula.ManagedScheduledJob{}
	if err = aula.Handle(kit, aula.ScheduleUpsert, func(_ context.Context, job aula.ManagedScheduledJob) (bool, error) {
		managed[job.Key] = job
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = aula.Handle(kit, aula.ScheduleDelete, func(_ context.Context, key string) (bool, error) {
		delete(managed, key)
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = aula.Handle(kit, aula.ReportAdminIdentity, func(_ context.Context, id uint64) (*aula.ReportAdministrator, error) {
		if id != 14 {
			return nil, nil
		}
		return &aula.ReportAdministrator{ID: id, Permissions: permissions}, nil
	}); err != nil {
		t.Fatal(err)
	}
	executed := make(chan aula.ReportActor, 2)
	ds := aula.ReportDataset{Key: "test.sales", Permission: "test.sales.list", Fields: []aula.ReportField{{Name: "value", Type: "number", Role: "metric", DefaultVisible: true}}}
	if err = kit.AddReportDataset(ds, func(ctx context.Context, _ aula.ReportQuery) (*aula.ReportResult, error) {
		actor, err := kit.ReportActor(ctx)
		if err != nil {
			return nil, err
		}
		executed <- actor
		return &aula.ReportResult{Rows: []map[string]any{{"value": 1}}, Total: 1}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = app.Freeze(owner); err != nil {
		t.Fatal(err)
	}
	if err = svc.SyncSchedules(owner); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"report:snapshots.cleanup", "report:exports.cleanup", "report:exports.recover"} {
		job, ok := managed[key]
		if !ok || !job.PreserveSchedule {
			t.Fatalf("missing maintenance schedule %s: %+v", key, job)
		}
	}
	d := model.Definition{Name: "Sales", Slug: "sales", DatasetKey: ds.Key}
	realtime, err := svc.Save(owner, 0, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := managed[reportScheduleKey(realtime.ID)]; ok {
		t.Fatal("realtime report should not create a scheduled job")
	}
	manual := adminContext(14, 0, "*")
	if _, err := svc.QueueSnapshot(manual, realtime.ID); err == nil {
		t.Fatal("manual snapshot of realtime report was accepted")
	}
	d.Refresh = model.RefreshConfig{Mode: "scheduled", CronExpr: "0 9 * * *", Timezone: "Asia/Shanghai"}
	d.Slug = "daily-sales"
	row, err := svc.Save(owner, 0, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueueSnapshot(owner, row.ID); err == nil {
		t.Fatal("manual snapshot without permission was accepted")
	}
	job, ok := managed[reportScheduleKey(row.ID)]
	if !ok || job.TaskKey != "data.report.snapshot" || job.OwnerID != 14 || job.CronExpr != "0 9 * * *" || job.Timezone != "Asia/Shanghai" || !job.Enabled {
		t.Fatalf("unexpected managed schedule: %+v", job)
	}
	params := map[string]any{"report_id": strconv.FormatUint(row.ID, 10), "_schedule_admin": strconv.FormatUint(job.OwnerID, 10)}
	if _, err = kit.DispatchScheduledTask(owner, job.TaskKey, params, job.Queue, job.Mode); err != nil {
		t.Fatal(err)
	}
	unit := queue.NewUnit(kit.Queues(), "data")
	if err = unit.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unit.Stop(context.Background()) })
	select {
	case actor := <-executed:
		if actor.ID != 14 {
			t.Fatal(actor)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reports worker did not run owner-scoped cron job")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		count, e := db.Use[model.ReportSnapshot]().Where("ReportID", row.ID).Where("Status", "succeeded").Where("Trigger", "cron").Count(owner)
		if e != nil {
			t.Fatal(e)
		}
		if count == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing cron snapshot")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Switching back to realtime deletes the managed schedule.
	d.Refresh = model.RefreshConfig{Mode: "realtime"}
	if _, err = svc.Save(owner, row.ID, d); err != nil {
		t.Fatal(err)
	}
	if _, ok := managed[reportScheduleKey(row.ID)]; ok {
		t.Fatal("schedule was not deleted when switching to realtime")
	}
	// Re-enabling scheduled creates it again; deleting the report removes it.
	d.Refresh = model.RefreshConfig{Mode: "scheduled", CronExpr: "0 10 * * *"}
	if _, err = svc.Save(owner, row.ID, d); err != nil {
		t.Fatal(err)
	}
	if _, ok := managed[reportScheduleKey(row.ID)]; !ok {
		t.Fatal("schedule was not recreated when switching back to scheduled")
	}
	if err = svc.Delete(owner, row.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := managed[reportScheduleKey(row.ID)]; ok {
		t.Fatal("schedule was not deleted when report was deleted")
	}
}
