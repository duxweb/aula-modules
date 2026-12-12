package service

import (
	"context"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/runtime"
)

func newConsistencyApp(t *testing.T) *aula.App {
	t.Helper()
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "consistency.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.ScheduledJob{}, &model.ScheduleRunLog{}, &model.QueueJobRecord{}, &model.StatBucket{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	a := aula.New(runtime.BasePath(t.TempDir())).Database(db)
	t.Cleanup(func() { _ = a.Runa().Shutdown(ctx) })
	return a
}

func TestConcurrentRunCountersAndDeleteRollback(t *testing.T) {
	ctx := t.Context()
	app := newConsistencyApp(t)
	kit := app.Kit()
	db := kit.DB()
	started := make(chan struct{}, 2)
	release := make(chan struct{}, 2)
	defer close(release)
	if err := kit.AddScheduledTask(aula.ScheduledTask{Key: "test.parallel", Label: "Parallel"}, func(context.Context, map[string]any) error {
		started <- struct{}{}
		<-release
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	ops := NewOps(kit)
	job, err := ops.CreateJob(ctx, ScheduledJobInput{Name: "Parallel", TaskKey: "test.parallel", CronExpr: "0 * * * *", Mode: "direct", AllowConcurrent: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() { _, e := ops.RunJob(ctx, job.ID, "manual"); done <- e }()
		select {
		case <-started:
		case e := <-done:
			t.Fatal(e)
		case <-time.After(3 * time.Second):
			t.Fatal("task timed out")
		}
	}
	for range 2 {
		release <- struct{}{}
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	updated, err := ops.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := db.Use[model.ScheduleRunLog]().Where("JobID", job.ID).Count(ctx)
	if err != nil || logs != 2 || updated.RunCount != 2 || updated.LastStatus != "succeeded" {
		t.Fatalf("logs=%d job=%+v err=%v", logs, updated, err)
	}
	raw, err := db.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "CREATE TRIGGER keep_job BEFORE DELETE ON system_scheduled_jobs BEGIN SELECT RAISE(ABORT,'keep job'); END"); err != nil {
		t.Fatal(err)
	}
	if err := ops.DeleteJob(ctx, job.ID); err == nil {
		t.Fatal("job deletion unexpectedly succeeded")
	}
	logs, err = db.Use[model.ScheduleRunLog]().Where("JobID", job.ID).Count(ctx)
	if err != nil || logs != 2 {
		t.Fatalf("remaining logs=%d, err=%v", logs, err)
	}
}

func TestPurgeQueueJobsRequiresExplicitScope(t *testing.T) {
	ctx := t.Context()
	app := newConsistencyApp(t)
	kit := app.Kit()
	db := kit.DB()
	ops := NewOps(kit)
	for _, status := range []string{"succeeded", "failed", "running"} {
		if _, err := db.Use[model.QueueJobRecord]().Create(ctx, &model.QueueJobRecord{JobID: status, JobName: "example", Queue: "default", Status: status, QueuedAt: time.Now().AddDate(0, 0, -10)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		status string
		days   int
	}{{"typo", 1}, {"", 1}, {"all", -1}, {"all", math.MaxInt}} {
		if n, err := ops.PurgeQueueJobs(ctx, tc.status, tc.days); err == nil || n != 0 {
			t.Fatalf("invalid purge %+v: n=%d, err=%v", tc, n, err)
		}
	}
	if n, err := ops.PurgeQueueJobs(ctx, "succeeded", 1); err != nil || n != 1 {
		t.Fatalf("succeeded: n=%d err=%v", n, err)
	}
	if n, err := ops.PurgeQueueJobs(ctx, "all", 0); err != nil || n != 2 {
		t.Fatalf("all: n=%d err=%v", n, err)
	}
}

func TestStatStoreLiveRankingAndExtrema(t *testing.T) {
	ctx := t.Context()
	app := newConsistencyApp(t)
	kit := app.Kit()
	stats := kit.Stats()
	stats.SetStore(NewStatsStore(kit))
	hit := aula.StatHit{Domain: "posts", Metric: "views", HasValue: true, At: time.Now()}
	for i, name := range []string{"a", "b"} {
		hit.Count = int64(10 - i)
		hit.Dims = map[string]string{"target": name}
		stats.Record(ctx, hit)
	}
	if err := stats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	filtered, err := NewStatsStore(kit).QueryStatDimensions(ctx, aula.StatQuery{Domain: "posts", Dim: "target", Limit: 1}, []string{"b"})
	if err != nil || len(filtered) != 1 || filtered[0].DimValue != "b" {
		t.Fatalf("dimension filter before limit: %+v err=%v", filtered, err)
	}
	hit.Count = 2
	hit.Value = 5
	stats.Record(ctx, hit)
	query := aula.StatQuery{Domain: "posts", Limit: 1}
	check := func() {
		t.Helper()
		pts, err := stats.Query(ctx, query)
		if err != nil || len(pts) != 1 || pts[0].DimValue != "b" || pts[0].PV != 11 || !pts[0].HasValue || pts[0].MinValue != 0 || pts[0].MaxValue != 5 {
			t.Fatalf("top bucket=%+v err=%v", pts, err)
		}
	}
	check()
	if err := stats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestStatStoreBatchesAndConcurrentWriters(t *testing.T) {
	ctx := t.Context()
	app := newConsistencyApp(t)
	kit := app.Kit()
	store := NewStatsStore(kit)
	rows := make([]aula.StatDelta, 130)
	for i := range rows {
		rows[i] = aula.StatDelta{Domain: "a", Metric: "views", Dim: "target", DimValue: strconv.Itoa(i), Bucket: "2026-01-01", Granularity: aula.StatDay, PV: 1}
	}
	if err := store.FlushStats(ctx, rows); err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		d := &rows[i]
		d.HasValue = true
		d.SumValue = -5
		d.MinValue = -5
		d.MaxValue = -5
	}
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- NewStatsStore(kit).FlushStats(ctx, rows) }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	pts, err := store.QueryStats(ctx, aula.StatQuery{Domain: "a"})
	if err != nil || len(pts) != len(rows) {
		t.Fatalf("got %d points: %v", len(pts), err)
	}
	for _, pt := range pts {
		if pt.PV != 3 || pt.SumValue != -10 || !pt.HasValue || pt.MinValue != -5 || pt.MaxValue != -5 {
			t.Fatalf("unexpected point: %+v", pt)
		}
	}
}
