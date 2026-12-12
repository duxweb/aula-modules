package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/runa/queue"
)

func TestQueueObserverMatchesWorkerRetries(t *testing.T) {
	app := newConsistencyApp(t)
	ctx := t.Context()
	kit := app.Kit()
	reg := kit.Queues()
	reg.Worker(queue.DefaultWorker, queue.Concurrency(1), queue.PollInterval(5*time.Millisecond))
	// Capture the history after the observer runs, before Runa retries.
	type result struct {
		row *model.QueueJobRecord
		err error
	}
	observed := make(chan result, 6)
	reg.Use(queue.All, func(next queue.HandlerFunc) queue.HandlerFunc {
		return func(callCtx context.Context, msg *queue.JobMessage) error {
			defer func() {
				row, err := kit.DB().Use[model.QueueJobRecord]().Where("JobID", msg.ID).First(ctx)
				observed <- result{row, err}
			}()
			return next(callCtx, msg)
		}
	})
	NewOps(kit).InstallQueueObserver()
	for _, name := range []string{"error", "panic", "timeout"} {
		reg.Job[string](name, func(jobCtx context.Context, _ *queue.Job[string]) error {
			switch name {
			case "error":
				return errors.New("unavailable")
			case "panic":
				panic("broken worker")
			default:
				<-jobCtx.Done()
				return nil
			}
		}, queue.Retry(1), queue.RetryDelay(5*time.Millisecond))
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	unit := queue.NewUnit(reg, queue.DefaultWorker)
	if err := unit.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := unit.Stop(shutdown); err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{"error", "panic", "timeout"} {
		timeout := 2 * time.Second
		if name == "timeout" {
			timeout = 100 * time.Millisecond
		}
		id, err := reg.Push(ctx, queue.DefaultQueue, name, "fixture", queue.Timeout(timeout))
		if err != nil {
			t.Fatal(err)
		}
		for i, status := range []string{"retried", "failed"} {
			select {
			case event := <-observed:
				r := event.row
				if event.err != nil || r == nil || r.JobID != id || r.Attempt != i+1 || r.Status != status || r.Error == "" || r.FinishedAt == nil {
					t.Errorf("%s attempt %d expected %s, got %+v: %v", name, i+1, status, r, event.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s attempt %d timed out", name, i+1)
			}
		}
	}
}

func testQueueReplicas(t *testing.T, first, second *OpsService) {
	t.Helper()
	ctx := t.Context()
	db := first.kit.DB()
	now := time.Now()
	original := queue.JobMessage{ID: fmt.Sprintf("delivery-%d", now.UnixNano()), Name: "test.delivery", Queue: queue.DefaultQueue, Payload: []byte(`"fixture"`), CreatedAt: now, RunAt: now, Attempt: 1, MaxAttempt: 1}
	current := original
	current.Attempt = 2
	load := func() *model.QueueJobRecord {
		t.Helper()
		row, err := db.Use[model.QueueJobRecord]().Where("JobID", original.ID).First(ctx)
		if err != nil || row == nil {
			t.Fatalf("missing job: %v", err)
		}
		return row
	}
	// The worker beat the producer and the original lease has expired.
	if err := first.startQueueHistory(&original, "original", now); err != nil {
		t.Fatal(err)
	}
	if err := second.startQueueHistory(&current, "current", now); err != nil {
		t.Fatal(err)
	}
	if err := first.finishQueueHistory(&original, "original", now, nil); err != nil {
		t.Fatal(err)
	}
	pending := queueRecord(&original)
	pending.Attempt, pending.Status = 0, "pending"
	if _, err := first.insertQueueHistory(ctx, pending); err != nil {
		t.Fatal(err)
	}
	row := load()
	if row.Status != "running" || row.Attempt != 2 || row.Worker != "current" || row.FinishedAt != nil {
		t.Fatalf("stale history applied: %+v", row)
	}
	if _, err := first.RetryQueueJob(ctx, row.ID); err == nil {
		t.Fatal("an active job was retried")
	}
	if err := second.finishQueueHistory(&current, "current", now, errors.New("final failure")); err != nil {
		t.Fatal(err)
	}
	if row = load(); row.Status != "failed" || row.FinishedAt == nil {
		t.Fatalf("unexpected final history: %+v", row)
	}
	var accepted atomic.Int32
	var group sync.WaitGroup
	start := make(chan struct{})
	for i := range 8 {
		node := []*OpsService{first, second}[i%2]
		group.Go(func() {
			<-start
			if id, err := node.RetryQueueJob(ctx, row.ID); err == nil {
				if id == "" {
					t.Error("empty queue ID")
				}
				accepted.Add(1)
			} else if !errors.Is(err, errQueueRetryState) {
				t.Error(err)
			}
		})
	}
	close(start)
	group.Wait()
	if accepted.Load() != 1 || load().Status != "retried" {
		t.Fatalf("%d manual retries accepted, status %s", accepted.Load(), load().Status)
	}
}

func TestQueueRetryRestoresRejectedPush(t *testing.T) {
	app := newConsistencyApp(t)
	s := NewOps(app.Kit())
	ctx := t.Context()
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := s.kit.DB().Use[model.QueueJobRecord]().Create(ctx, &model.QueueJobRecord{JobID: "rejected", JobName: "missing", Queue: "missing", Status: "failed", Payload: `"fixture"`, QueuedAt: time.Now(), RunAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RetryQueueJob(ctx, row.ID); err == nil {
		t.Fatal("unexpected push to a missing queue")
	}
	got, err := s.GetQueueJob(ctx, row.ID)
	if err != nil || got.Status != "failed" {
		t.Fatalf("unexpected retry state: %+v %v", got, err)
	}
}

func TestQueueOverviewAndRetention(t *testing.T) {
	for _, raw := range []any{0, -1, 1.5, "invalid", "99999999999999", []any{1}} {
		if _, err := retentionDays(map[string]any{"days": raw}, 30); err == nil {
			t.Errorf("accepted invalid retention %v", raw)
		}
	}
	for _, raw := range []any{nil, "", 30, " 30 ", int64(30), 30.0} {
		if days, err := retentionDays(map[string]any{"days": raw}, 30); days != 30 || err != nil {
			t.Errorf("retention %v returned %d, %v", raw, days, err)
		}
	}
	app := newConsistencyApp(t)
	ctx := t.Context()
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	s := NewOps(app.Kit())
	now := time.Now()
	jobs := s.kit.DB().Use[model.QueueJobRecord]()
	for i, offset := range []time.Duration{-time.Hour, -time.Minute, -48 * time.Hour, time.Hour} {
		_, err := jobs.Create(ctx, &model.QueueJobRecord{JobID: fmt.Sprint(i), JobName: "summary", Queue: queue.DefaultQueue, Status: "succeeded", QueuedAt: now.Add(offset), RunAt: now, DurationMs: int64(i + 1)})
		if err != nil {
			t.Fatal(err)
		}
	}
	view, err := s.QueueOverview(ctx)
	if err != nil || view.Summary.Last24hTotal != 2 || view.Summary.P95DurationMs != 2 {
		t.Fatalf("unexpected history: %+v %v", view, err)
	}
	failed, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.QueueOverview(failed); err == nil {
		t.Fatal("returned a partial overview after cancellation")
	}
}
