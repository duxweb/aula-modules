package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/schedule"
	"github.com/duxweb/runa/task"
)

func scheduleNode(t *testing.T, root string, cfg setup.DatabaseConfig, first bool, runs *atomic.Int32) *OpsService {
	t.Helper()
	ctx := t.Context()
	db, err := aula.OpenDatabase(ctx, root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	if err := db.Register(&model.ScheduledJob{}, &model.ScheduleRunLog{}, &model.QueueJobRecord{}); err != nil {
		t.Fatal(err)
	}
	if first {
		if err := db.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	app := aula.New(runtime.BasePath(t.TempDir())).Database(db)
	app.Kit().Queues().Job[string]("test.delivery", func(context.Context, *queue.Job[string]) error { return nil })
	err = app.Kit().AddScheduledTask(aula.ScheduledTask{Key: "test.replica", Label: "Replica"}, func(context.Context, map[string]any) error { runs.Add(1); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	return NewOps(app.Kit())
}

// Each node has its own runtime and lock provider. Only the database is shared.
func TestCronAcrossReplicas(t *testing.T) {
	for _, driver := range []string{"sqlite", "mysql", "pgsql"} {
		t.Run(driver, func(t *testing.T) {
			dsn := "schedules.sqlite"
			if driver != "sqlite" {
				key := map[string]string{"mysql": "AULA_TEST_MYSQL_DSN", "pgsql": "AULA_TEST_PGSQL_DSN"}[driver]
				dsn = os.Getenv(key)
				if dsn == "" {
					t.Skipf("set %s to an empty disposable database", key)
				}
			}
			ctx := t.Context()
			root := t.TempDir()
			cfg := setup.DatabaseConfig{Driver: driver, DSN: dsn}
			var runs atomic.Int32
			first := scheduleNode(t, root, cfg, true, &runs)
			second := scheduleNode(t, root, cfg, false, &runs)
			nodes := []*OpsService{first, second}
			db := first.kit.DB()

			t.Run("one run per occurrence", func(t *testing.T) {
				job, err := first.CreateJob(ctx, ScheduledJobInput{Name: "Daily", TaskKey: "test.replica", CronExpr: "0 0 1 1 *", Mode: "direct", Enabled: true})
				if err != nil {
					t.Fatal(err)
				}
				past := time.Now().Add(-time.Hour)
				if _, err := db.Use[model.ScheduledJob]().Where("ID", job.ID).Update(ctx, oro.Map{"NextRunAt": past}); err != nil {
					t.Fatal(err)
				}
				for _, node := range nodes {
					if _, err := node.RunJob(ctx, job.ID, "cron"); err != nil {
						t.Fatal(err)
					}
				}
				if runs.Load() != 1 {
					t.Fatalf("same clock occurrence was dispatched %d times", runs.Load())
				}
				if _, err := second.RunJob(ctx, job.ID, "manual"); err != nil {
					t.Fatal(err)
				}
				if runs.Load() != 2 {
					t.Fatal("manual execution was suppressed")
				}
			})

			t.Run("one queue dispatch per occurrence", func(t *testing.T) {
				dispatch := &replicaTestDispatcher{}
				for _, node := range nodes {
					node.kit.Tasks().QueueDispatcher(dispatch)
				}
				job, err := first.CreateJob(ctx, ScheduledJobInput{Name: "Queued", TaskKey: "test.replica", CronExpr: "0 0 1 1 *", Timezone: "Asia/Tokyo", Mode: "queue", AllowConcurrent: true, Enabled: true})
				if err != nil {
					t.Fatal(err)
				}
				// All callbacks have already read the same due row. A local lock
				// or a pre-dispatch read cannot protect this race.
				for occurrence := int32(1); occurrence <= 2; occurrence++ {
					past := time.Now().Add(-time.Minute).In(time.FixedZone("date line", 14*3600)).Truncate(time.Second)
					if _, err := db.Use[model.ScheduledJob]().Where("ID", job.ID).Update(ctx, oro.Map{"NextRunAt": past}); err != nil {
						t.Fatal(err)
					}
					snapshot, err := db.Use[model.ScheduledJob]().Where("ID", job.ID).First(ctx)
					if err != nil {
						t.Fatal(err)
					}
					if snapshot.NextRunAt == nil || !snapshot.NextRunAt.Equal(past) {
						t.Fatalf("unexpected due time %v, expected %v", snapshot.NextRunAt, past)
					}
					dispatch.fail.Store(occurrence == 2)
					var group sync.WaitGroup
					start := make(chan struct{})
					var claimed atomic.Int32
					for i := range 8 {
						node := nodes[i%len(nodes)]
						group.Go(func() {
							<-start
							log, err := node.executeJob(ctx, snapshot, "cron")
							if log == nil {
								if err != nil {
									t.Error(err)
								}
								return
							}
							claimed.Add(1)
							if dispatch.fail.Load() {
								if err == nil || log.Status != "failed" {
									t.Errorf("failed dispatch recorded as %s: %v", log.Status, err)
								}
							} else if err != nil || log.Status != "queued" || log.QueueJobID != "queue-replica" {
								t.Errorf("unexpected queue log %+v: %v", log, err)
							}
						})
					}
					close(start)
					group.Wait()
					if claimed.Load() != 1 || dispatch.calls.Load() != occurrence {
						t.Fatalf("occurrence %d was claimed %d times, total dispatches %d", occurrence, claimed.Load(), dispatch.calls.Load())
					}
				}
				saved, err := first.GetJob(ctx, job.ID)
				if err != nil || saved.RunCount != 2 || saved.FailCount != 1 {
					t.Fatalf("unexpected counts %+v: %v", saved, err)
				}
			})

			t.Run("history across deliveries", func(t *testing.T) { testQueueReplicas(t, first, second) })
			t.Run("concurrent bootstrap", func(t *testing.T) {
				spec := aula.ManagedScheduledJob{Key: fmt.Sprintf("test.boot.%d", time.Now().UnixNano()), TaskKey: "test.replica", CronExpr: "0 0 * * *", Mode: "direct", Enabled: true, Name: "Bootstrap", PreserveSchedule: true}
				var group sync.WaitGroup
				start := make(chan struct{})
				ids := make(chan uint64, 8)
				for i := range cap(ids) {
					node := nodes[i%len(nodes)]
					group.Go(func() {
						<-start
						job, err := node.UpsertManagedJob(ctx, spec)
						if err != nil {
							t.Error(err)
							return
						}
						ids <- job.ID
					})
				}
				close(start)
				group.Wait()
				close(ids)
				rows, err := db.Use[model.ScheduledJob]().Where("ManagedKey", spec.Key).Get(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) != 1 {
					t.Fatalf("created %d jobs for the same managed key", len(rows))
				}
				for id := range ids {
					if id != rows[0].ID {
						t.Fatalf("inconsistent managed job ID %d", id)
					}
				}
			})
		})
	}
}

type replicaTestDispatcher struct {
	calls atomic.Int32
	fail  atomic.Bool
}

func (d *replicaTestDispatcher) Dispatch(context.Context, task.Message) (string, error) {
	d.calls.Add(1)
	if d.fail.Load() {
		return "", errors.New("queue unavailable")
	}
	return "queue-replica", nil
}

func TestScheduleLegacyOwnership(t *testing.T) {
	var runs atomic.Int32
	s := scheduleNode(t, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "legacy.db"}, true, &runs)
	ctx := t.Context()
	db := s.kit.DB()
	insert := func(key string) uint64 {
		t.Helper()
		row, err := db.Use[model.ScheduledJob]().Create(ctx, &model.ScheduledJob{ManagedKey: key, Name: "Old schedule", TaskKey: "test.replica", CronExpr: "0 * * * *", Enabled: true, Mode: "direct"})
		if err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	owner := insert("legacy")
	insert("legacy")
	manualA, manualB := insert(""), insert("")
	check := func(ids ...uint64) {
		t.Helper()
		if err := s.SyncSchedules(ctx); err != nil {
			t.Fatal(err)
		}
		entries := s.kit.Schedules().Info()
		if len(entries) != len(ids) {
			t.Fatalf("expected jobs %v, got %+v", ids, entries)
		}
		for _, entry := range entries {
			found := false
			for _, id := range ids {
				if entry.Name == fmt.Sprintf("system:job:%d", id) {
					found = true
				}
			}
			if !found {
				t.Fatalf("unexpected job %s", entry.Name)
			}
		}
	}
	check(owner, manualA, manualB)
	if _, err := s.runJob(ctx, owner, "cron", &schedule.Info{Spec: "15 * * * *", Enabled: true}); err != nil || runs.Load() != 0 {
		t.Fatalf("stale callback executed: %v", err)
	}
	if _, err := db.Use[model.ScheduledJob]().Where("ID", owner).Update(ctx, oro.Map{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	check(manualA, manualB)
	saved, err := s.UpsertManagedJob(ctx, aula.ManagedScheduledJob{Key: "legacy", TaskKey: "test.replica", PreserveSchedule: true, Enabled: true})
	if err != nil || saved.ID != owner || saved.Enabled {
		t.Fatalf("lost the disabled schedule: %+v %v", saved, err)
	}
	count, err := db.Use[model.ScheduledJob]().Count(ctx)
	if err != nil || count != 4 {
		t.Fatalf("unexpected legacy row count %d: %v", count, err)
	}
}

func TestScheduleRollbackAndCommit(t *testing.T) {
	var runs atomic.Int32
	s := scheduleNode(t, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "commit.db"}, true, &runs)
	ctx := t.Context()
	db := s.kit.DB()
	rollback := errors.New("rollback schedule change")
	var id uint64
	upsert := func(txCtx context.Context) error {
		job, err := s.UpsertManagedJob(txCtx, aula.ManagedScheduledJob{Key: "test.atomic", TaskKey: "test.replica", Name: "Atomic", CronExpr: "0 0 1 1 *", Mode: "direct", Enabled: true})
		if err != nil {
			return err
		}
		id = job.ID
		if len(s.kit.Schedules().Info()) != 0 {
			return errors.New("schedule loaded before outer commit")
		}
		return nil
	}
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		if err := upsert(txCtx); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) || len(s.kit.Schedules().Info()) != 0 {
		t.Fatalf("unexpected rolled back registry: %v", err)
	}
	if err := db.TransactionContext(ctx, upsert); err != nil || len(s.kit.Schedules().Info()) != 1 {
		t.Fatalf("registry not loaded on commit: %v", err)
	}
	raw, err := db.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.ScheduledJob]().Where("ID", id).Update(ctx, oro.Map{"NextRunAt": nil}); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "CREATE TRIGGER reject_log BEFORE INSERT ON system_schedule_logs BEGIN SELECT RAISE(ABORT,'no log'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunJob(ctx, id, "cron"); err == nil || runs.Load() != 0 {
		t.Fatalf("unexpected failed claim: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "DROP TRIGGER reject_log"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunJob(ctx, id, "cron"); err != nil || runs.Load() != 1 {
		t.Fatalf("claim did not roll back: %v", err)
	}
}

func TestSchedulePreviewMatchesRuna(t *testing.T) {
	for _, expr := range []string{"TZ=UTC", "CRON_TZ=Invalid/Location 0 0 * * *", "invalid", "0 0 31 2 *", "0s", "-1m", "@every 0s"} {
		if _, err := ValidateAndPreviewCron(expr, "", 1); err == nil {
			t.Errorf("unexpected valid preview %q", expr)
		}
	}
	preview, err := ValidateAndPreviewCron("0 15 * * *", "Asia/Tokyo", 21)
	if err != nil || len(preview) != 20 || preview[0].Hour() != 15 || preview[0].Location().String() != "Asia/Tokyo" {
		t.Fatalf("unexpected timezone or limit: %v %v", preview, err)
	}
	info := schedule.Info{Spec: "0 15 * * *", Timezone: "Asia/Tokyo", Enabled: true}
	for i := 1; i < len(preview); i++ {
		if !preview[i].Equal(info.NextRunAt(preview[i-1])) {
			t.Fatalf("preview drift at %d", i)
		}
	}
}

func TestScheduleUnchangedRegistration(t *testing.T) {
	s := scheduleNode(t, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "reconcile.db"}, true, &atomic.Int32{})
	ctx := t.Context()
	spec := aula.ManagedScheduledJob{Key: "test.register", TaskKey: "test.replica", Name: "Unchanged", CronExpr: "0 0 1 1 *", Mode: "direct", Enabled: true}
	job, err := s.UpsertManagedJob(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if _, err := s.kit.DB().Use[model.ScheduledJob]().Where("ID", job.ID).Update(ctx, oro.Map{"NextRunAt": past}); err != nil {
		t.Fatal(err)
	}
	same, err := s.UpsertManagedJob(ctx, spec)
	if err != nil || same.NextRunAt == nil || !same.NextRunAt.Equal(past) {
		t.Errorf("reconciliation dropped a due run: %+v %v", same, err)
	}
	spec.Key = "test.disabled"
	spec.Enabled = false
	disabled, err := s.UpsertManagedJob(ctx, spec)
	if err != nil || disabled.Enabled || len(s.kit.Schedules().Info()) != 1 {
		t.Fatalf("disabled schedule registered: %+v %v", disabled, err)
	}
}

func TestScheduledTaskPanicFinishesHistory(t *testing.T) {
	app := newConsistencyApp(t)
	ctx := t.Context()
	if err := app.Kit().AddScheduledTask(aula.ScheduledTask{Key: "demo.panic", Label: "Panic"}, func(context.Context, map[string]any) error {
		panic("task terminated")
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	s := NewOps(app.Kit())
	job, err := s.CreateJob(ctx, ScheduledJobInput{Name: "Panic", TaskKey: "demo.panic", Mode: "direct", CronExpr: "0 1 * * *", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	row, err := s.RunJob(ctx, job.ID, "manual")
	if err == nil || row == nil || row.Status != "failed" || row.FinishedAt == nil {
		t.Fatalf("unexpected failure record: %+v %v", row, err)
	}
	saved, err := s.GetJob(ctx, job.ID)
	if err != nil || saved.FailCount != 1 || saved.LastStatus != "failed" {
		t.Fatalf("unexpected failure count: %+v %v", saved, err)
	}
}
