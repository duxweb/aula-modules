package service

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/driver/sqlite"
	"github.com/duxweb/runa/queue"
)

func TestTruncateStringUTF8RuneSafe(t *testing.T) {
	s := "你好世界"
	got := truncateString(s, 5)
	if !utf8.ValidString(got) {
		t.Fatalf("truncateString produced invalid UTF-8: %q", got)
	}
	if got != "你" {
		t.Fatalf("truncateString(%q, 5) = %q, want %q", s, got, "你")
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
	app := aula.New().Database(db)
	app.Kit().Queues().RegisterDriver("memory", queue.MemoryDriver())
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	ops := NewOps(app.Kit())
	huge := []byte(strings.Repeat("你", 6000)) // 18000 bytes > 16384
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
}
