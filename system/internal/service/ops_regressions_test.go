package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/driver/sqlite"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/runtime"
)

func TestTruncateStringUTF8RuneSafe(t *testing.T) {
	s := "€€€€"
	got := truncateString(s, 5)
	if !utf8.ValidString(got) {
		t.Fatalf("truncateString produced invalid UTF-8: %q", got)
	}
	if got != "€" {
		t.Fatalf("truncateString(%q, 5) = %q, want %q", s, got, "€")
	}
	if truncateString(s, 100) != s {
		t.Fatalf("expected unchanged string when within limit")
	}
}

func TestRetryQueueJobRejectsTruncatedPayload(t *testing.T) {
	ctx := context.Background()
	db, err := oro.Open(oro.Config{Connections: map[string]oro.ConnectionConfig{"default": {Driver: sqlite.Open(":memory:")}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.QueueJobRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New(runtime.BasePath(t.TempDir())).Database(db)
	app.Kit().Queues().RegisterDriver("memory", queue.MemoryDriver())
	app.Kit().Queues().Job[string]("demo", func(context.Context, *queue.Job[string]) error { return nil })
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	ops := NewOps(app.Kit())
	huge := []byte(strings.Repeat("€", 6000)) // 18000 bytes > 16384
	stored := storeQueuePayload(huge)
	if !utf8.ValidString(stored) {
		t.Fatal("storeQueuePayload produced invalid UTF-8")
	}
	rec, err := db.Use[model.QueueJobRecord]().Create(ctx, &model.QueueJobRecord{
		JobID:   "job-trunc-1",
		Queue:   "default",
		JobName: "demo",
		Status:  "failed",
		Payload: stored,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ops.RetryQueueJob(ctx, rec.ID); err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("expected truncated payload rejection, got %v", err)
	}
	exact := storeQueuePayload([]byte(`"` + strings.Repeat("a", maxStoredQueuePayloadBytes-2) + `"`))
	if _, err := db.Use[model.QueueJobRecord]().Where("ID", rec.ID).Update(ctx, oro.Map{"Payload": exact}); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.RetryQueueJob(ctx, rec.ID); err != nil {
		t.Fatalf("retry of complete payload: %v", err)
	}

}

func TestRunJobDistributedLockAndLocalFallback(t *testing.T) {
	ctx := context.Background()
	db, err := oro.Open(oro.Config{Connections: map[string]oro.ConnectionConfig{"default": {Driver: sqlite.Open(":memory:")}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.ScheduledJob{}, &model.ScheduleRunLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New(runtime.BasePath(t.TempDir())).Database(db)
	kit := app.Kit()

	started := make(chan struct{}, 1)
	releaseTask := make(chan struct{})
	var runs atomic.Int32
	if err := kit.AddScheduledTask(aula.ScheduledTask{
		Key:   "test.blocking",
		Label: "Blocking Task",
	}, func(_ context.Context, _ map[string]any) error {
		runs.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		<-releaseTask
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	opsNodeA := NewOps(kit)
	opsNodeB := NewOps(kit) // distinct OpsService instance sharing kit.Locker()

	job, err := opsNodeA.CreateJob(ctx, ScheduledJobInput{
		Name:            "No Overlap",
		TaskKey:         "test.blocking",
		CronExpr:        "0 * * * *",
		Mode:            "direct",
		AllowConcurrent: false,
		Enabled:         true,
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	var firstLog *model.ScheduleRunLog
	var firstErr error
	go func() {
		defer wg.Done()
		firstLog, firstErr = opsNodeA.RunJob(ctx, job.ID, "manual")
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first task execution")
	}

	// Second instance sharing distributed kit.Locker() must skip concurrent run.
	secondLog, secondErr := opsNodeB.RunJob(ctx, job.ID, "cron")
	if secondErr != nil {
		t.Fatalf("second RunJob unexpected err: %v", secondErr)
	}
	if secondLog == nil || secondLog.Status != "skipped" {
		t.Fatalf("expected skipped status on concurrent run, got %+v", secondLog)
	}

	close(releaseTask)
	wg.Wait()
	if firstErr != nil || firstLog == nil || firstLog.Status != "succeeded" {
		t.Fatalf("first RunJob failed: log=%+v err=%v", firstLog, firstErr)
	}
	if runs.Load() != 1 {
		t.Fatalf("expected 1 execution, got %d", runs.Load())
	}

	// Verify local fallback when kit/locker is nil.
	localOps := NewOps(nil)
	ok, err := localOps.tryRunJob(ctx, 99, func(ctx context.Context) error {
		nested, err := localOps.tryRunJob(ctx, 99, func(context.Context) error { t.Fatal("concurrent local run"); return nil })
		if nested || err != nil {
			t.Fatalf("local guard contention: acquired=%v err=%v", nested, err)
		}
		return context.Canceled
	})
	if !ok || err != context.Canceled {
		t.Fatalf("callback error lost: acquired=%v err=%v", ok, err)
	}
	if ok, err := localOps.tryRunJob(ctx, 99, func(context.Context) error { return nil }); err != nil || !ok {
		t.Fatalf("guard not released after failure: acquired=%v err=%v", ok, err)
	}
}

func TestReloadSchedulerSerializedAndGenerationGuarded(t *testing.T) {
	ctx := context.Background()
	db, err := oro.Open(oro.Config{Connections: map[string]oro.ConnectionConfig{"default": {Driver: sqlite.Open(":memory:")}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.ScheduledJob{}, &model.ScheduleRunLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New(runtime.BasePath(t.TempDir())).Database(db)
	kit := app.Kit()
	if err := kit.AddScheduledTask(aula.ScheduledTask{Key: "test.noop", Label: "Noop"}, func(context.Context, map[string]any) error {
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	ops := NewOps(kit)
	if err := ops.StartScheduler(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ops.StopScheduler(ctx) })

	for i := range 3 {
		if _, err := ops.CreateJob(ctx, ScheduledJobInput{
			Name:     fmt.Sprintf("Job %d", i+1),
			TaskKey:  "test.noop",
			CronExpr: "0 * * * *",
			Mode:     "direct",
			Enabled:  true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ops.ReloadScheduler(ctx); err != nil {
				t.Errorf("ReloadScheduler: %v", err)
			}
		}()
	}
	wg.Wait()

	if entries := kit.Schedules().ActiveEntries(); entries != 3 {
		t.Fatalf("expected 3 active cron entries after concurrent reloads, got entries=%d", entries)
	}
	if gen := kit.Schedules().ReloadGeneration(); gen < 12 {
		t.Fatalf("expected monotonic generation >= 12, got %d", gen)
	}

	if err := ops.StopScheduler(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ops.ReloadScheduler(ctx); err != nil {
		t.Fatal(err)
	}
	if entries := kit.Schedules().ActiveEntries(); entries != 0 {
		t.Fatalf("ReloadScheduler must not install a runner after StopScheduler, got entries=%d", entries)
	}
}

func TestUpsertManagedJobPreserveScheduleHealsDriftedBinding(t *testing.T) {
	ctx := context.Background()
	db, err := oro.Open(oro.Config{Connections: map[string]oro.ConnectionConfig{"default": {Driver: sqlite.Open(":memory:")}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.ScheduledJob{}, &model.ScheduleRunLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New(runtime.BasePath(t.TempDir())).Database(db)
	kit := app.Kit()
	if err := kit.AddScheduledTask(aula.ScheduledTask{Key: "data.report.snapshots.cleanup", Label: "Clean report snapshots"}, func(context.Context, map[string]any) error {
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	// Seed a stale legacy row with an old task key, old queue, custom cron, and failure status.
	stale, err := db.Use[model.ScheduledJob]().Create(ctx, &model.ScheduledJob{
		ManagedKey: "report:snapshots.cleanup",
		Name:       "Clean report snapshots",
		TaskKey:    "report.snapshots.cleanup",
		CronExpr:   "45 4 * * *",
		Mode:       "queue",
		Queue:      "reports",
		Enabled:    true,
		LastStatus: "failed",
		LastError:  "aula: scheduled task report.snapshots.cleanup has no execution listener",
	})
	if err != nil {
		t.Fatal(err)
	}

	ops := NewOps(kit)
	healed, err := ops.UpsertManagedJob(ctx, aula.ManagedScheduledJob{
		Key:              "report:snapshots.cleanup",
		Name:             "Clean report snapshots",
		TaskKey:          "data.report.snapshots.cleanup",
		CronExpr:         "15 3 * * *",
		Mode:             "queue",
		Queue:            "data",
		Enabled:          true,
		PreserveSchedule: true,
	})
	if err != nil {
		t.Fatalf("UpsertManagedJob: %v", err)
	}
	if healed.ID != stale.ID {
		t.Fatalf("expected same row ID %d, got %d", stale.ID, healed.ID)
	}
	if healed.TaskKey != "data.report.snapshots.cleanup" || healed.Queue != "data" {
		t.Fatalf("expected healed binding data.report.snapshots.cleanup/data, got %s/%s", healed.TaskKey, healed.Queue)
	}
	if healed.CronExpr != "45 4 * * *" {
		t.Fatalf("expected user custom cron 45 4 * * * to be preserved, got %q", healed.CronExpr)
	}
	if healed.LastStatus != "" || healed.LastError != "" {
		t.Fatalf("expected stale failure cleared, got status=%q err=%q", healed.LastStatus, healed.LastError)
	}
}
