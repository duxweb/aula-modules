package admin_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/setup"
)

func TestModuleShutdownDrainsTelemetry(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dsn := filepath.Join(root, "telemetry_shutdown.sqlite")

	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    dsn,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	app := aula.New().Database(db).Use(knowledge.Module{IndexPath: ":memory:"})
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}

	state, err := service.FromKit(app.Kit())
	if err != nil {
		t.Fatal(err)
	}
	base, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{Name: "Telemetry KB", Scope: "general", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := state.IngestText(ctx, base, "Drain Doc", "# Drain\n\nTelemetry shutdown drain verification token zulu42.", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Perform a search without explicitly calling Flush(); telemetry is buffered asynchronously.
	resp, err := state.Search(ctx, service.SearchInput{KnowledgeBaseID: base.ID, Query: "zulu42", Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Total == 0 {
		t.Fatal("expected search hit before shutdown")
	}

	// Graceful shutdown must invoke knowledge.Module.Shutdown -> state.Close() -> stopTelemetry()
	// BEFORE the database is closed, draining buffered search logs and chunk hit counts.
	if err := app.Runa().Shutdown(ctx); err != nil {
		t.Fatalf("graceful shutdown failed: %v", err)
	}

	// Verify persisted telemetry via a fresh DB connection.
	verifyDB, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    dsn,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = verifyDB.Close(ctx) })
	if err := verifyDB.Register(&model.KnowledgeBase{}, &model.Document{}, &model.Chunk{}, &model.SearchLog{}); err != nil {
		t.Fatal(err)
	}

	logs, err := verifyDB.Use[model.SearchLog]().Where("Query", "zulu42").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 {
		t.Fatalf("expected 1 persisted search log after shutdown drain, got %d", len(logs))
	}
	chunks, err := verifyDB.Use[model.Chunk]().Where("DocumentID", doc.ID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var totalHits int64
	for _, ch := range chunks {
		totalHits += ch.HitCount
	}
	if totalHits < 1 {
		t.Fatalf("expected chunk HitCount >= 1 after shutdown drain, got %d", totalHits)
	}
}
