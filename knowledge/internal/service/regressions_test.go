package service

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dslipak/pdf"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula/setup"
)

func TestParseQAFileZipEntryLimit(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := range 4097 {
		w, err := zw.Create(fmt.Sprintf("f%d.txt", i))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseQAFile("qa.xlsx", buf.Bytes()); err == nil || !strings.Contains(err.Error(), "too many entries") {
		t.Fatalf("expected too many entries error, got %v", err)
	}
}

func TestReadDocumentAndGetTOCEnforceEnabled(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "enabled.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.KnowledgeBase{}, &model.Document{}, &model.Chunk{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db)
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	svc := &Service{Kit: app.Kit()}
	base, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{Name: "B1", Scope: "general", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := svc.IngestText(ctx, base, "Doc 1", "# Title\n\nBody text for testing.", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Disable document -> ReadDocument must fail.
	if _, err := db.Use[model.Document]().Where("ID", doc.ID).Update(ctx, map[string]any{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadDocument(ctx, ReadInput{DocumentID: doc.ID}); err == nil {
		t.Fatal("expected ReadDocument to reject disabled document")
	}

	// Re-enable document, disable base -> both ReadDocument and GetTOC(DocumentID) must fail.
	if _, err := db.Use[model.Document]().Where("ID", doc.ID).Update(ctx, map[string]any{"Enabled": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.KnowledgeBase]().Where("ID", base.ID).Update(ctx, map[string]any{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadDocument(ctx, ReadInput{DocumentID: doc.ID}); err == nil {
		t.Fatal("expected ReadDocument to reject disabled base")
	}
	if _, err := svc.GetTOC(ctx, TOCInput{DocumentID: doc.ID}); err == nil {
		t.Fatal("expected GetTOC(DocumentID) to reject disabled base")
	}
}

func TestOpenBleveEngineDoesNotDeleteOnCorruptPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "corrupt.bleve")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(dir, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBleveEngine(dir); err == nil {
		t.Fatal("expected OpenBleveEngine to return error on invalid index directory")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("OpenBleveEngine deleted existing directory on open error: %v", err)
	}
}

func TestGroupPDFTextIntoRowsTransitiveSort(t *testing.T) {
	texts := []pdf.Text{
		{S: "A", X: 50, Y: 10.0, FontSize: 10},
		{S: "B", X: 10, Y: 8.5, FontSize: 10},
		{S: "C", X: 30, Y: 7.0, FontSize: 10},
		{S: "D", X: 20, Y: 10.0, FontSize: 10},
		{S: "E", X: 5, Y: 2.0, FontSize: 10},
	}
	rows := groupPDFTextIntoRows(texts)
	if len(rows) < 2 {
		t.Fatalf("expected at least 2 rows, got %d", len(rows))
	}
	// First row should be sorted left-to-right by X.
	for i := 1; i < len(rows[0]); i++ {
		if rows[0][i].X < rows[0][i-1].X {
			t.Fatalf("row 0 not sorted by X: %+v", rows[0])
		}
	}
}

func TestSafeHTTPClientSingleton(t *testing.T) {
	c1 := safeHTTPClient()
	c2 := safeHTTPClient()
	if c1 != c2 {
		t.Fatal("expected safeHTTPClient to return singleton client")
	}
}

func TestUpdateDocumentFieldsPropagatesBleveError(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "bleve_err.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.KnowledgeBase{}, &model.Document{}, &model.Chunk{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db)
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	idx, err := OpenBleveEngine(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Kit: app.Kit(), Index: idx}

	base, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{Name: "KB", Scope: "general", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := db.Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		Title:           "Doc",
		Filename:        "doc.md",
		SourceType:      "text",
		Status:          "ready",
		Enabled:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Close the underlying Bleve index so DeleteByField returns an error.
	_ = idx.index.Close()

	disabled := false
	if _, err := svc.UpdateDocumentFields(ctx, doc.ID, UpdateDocumentInput{Enabled: &disabled}); err == nil {
		t.Fatal("expected UpdateDocumentFields to return Bleve error instead of silently succeeding")
	}
}

func TestReconcileDocumentIndexFromSQL(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "reconcile.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.KnowledgeBase{}, &model.Document{}, &model.Chunk{}, &model.SearchLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db)
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	idx, err := OpenBleveEngine(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Kit: app.Kit(), Index: idx}
	t.Cleanup(func() { _ = svc.Close() })

	base, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{Name: "Reconcile KB", Scope: "general", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := svc.IngestText(ctx, base, "Recovery Guide", "# Recovery\n\nDeterministic quantum reconciliation token alpha99.", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Simulate Bleve index drift (entries deleted out-of-band while SQL is intact).
	if err := svc.Index.DeleteByField("doc_id", fmt.Sprintf("%d", doc.ID)); err != nil {
		t.Fatal(err)
	}
	drifted, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "alpha99"})
	if err != nil {
		t.Fatal(err)
	}
	if drifted.Total != 0 {
		t.Fatalf("expected 0 hits after Bleve drift, got %d", drifted.Total)
	}

	indexed, err := svc.ReconcileDocumentIndex(ctx, doc.ID)
	if err != nil {
		t.Fatalf("ReconcileDocumentIndex failed: %v", err)
	}
	if indexed == 0 {
		t.Fatal("expected at least 1 chunk re-indexed")
	}
	recovered, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "alpha99"})
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Total == 0 {
		t.Fatal("expected search hit after ReconcileDocumentIndex")
	}

	// 2. Simulate a document marked failed after Bleve indexing failed with SQL chunks intact.
	if err := svc.Index.DeleteByField("doc_id", fmt.Sprintf("%d", doc.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.Document]().Where("ID", doc.ID).Update(ctx, map[string]any{
		"Status": "failed",
		"Error":  "simulated bleve write failure",
	}); err != nil {
		t.Fatal(err)
	}
	indexed, err = svc.ReconcileDocumentIndex(ctx, doc.ID)
	if err != nil {
		t.Fatalf("ReconcileDocumentIndex on failed doc returned error: %v", err)
	}
	if indexed == 0 {
		t.Fatal("expected chunks re-indexed for failed document")
	}
	reloaded, err := db.Use[model.Document]().Where("ID", doc.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != "ready" || reloaded.Error != "" {
		t.Fatalf("expected document restored to ready with empty error, got status=%q error=%q", reloaded.Status, reloaded.Error)
	}

	// 3. Disabled document in SQL must have its Bleve entries purged.
	if _, err := db.Use[model.Document]().Where("ID", doc.ID).Update(ctx, map[string]any{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	indexed, err = svc.ReconcileDocumentIndex(ctx, doc.ID)
	if err != nil {
		t.Fatalf("ReconcileDocumentIndex on disabled doc failed: %v", err)
	}
	if indexed != 0 {
		t.Fatalf("expected 0 chunks indexed for disabled doc, got %d", indexed)
	}
	afterDisable, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "alpha99"})
	if err != nil {
		t.Fatal(err)
	}
	if afterDisable.Total != 0 {
		t.Fatalf("expected 0 hits after reconciling disabled doc, got %d", afterDisable.Total)
	}
}

func TestBuildChunkHitUpdateSQLDialects(t *testing.T) {
	pgSQL, pgArgs := buildChunkHitUpdateSQL("knowledge_chunks", "postgres", 3, []uint64{10, 20})
	wantPG := "UPDATE knowledge_chunks SET hit_count = hit_count + $1 WHERE id IN ($2,$3)"
	if pgSQL != wantPG {
		t.Fatalf("postgres SQL = %q, want %q", pgSQL, wantPG)
	}
	if len(pgArgs) != 3 || pgArgs[0] != int64(3) || pgArgs[1] != uint64(10) || pgArgs[2] != uint64(20) {
		t.Fatalf("postgres args = %#v", pgArgs)
	}

	mySQL, myArgs := buildChunkHitUpdateSQL("knowledge_chunks", "mysql", 2, []uint64{5, 6})
	wantMy := "UPDATE knowledge_chunks SET hit_count = hit_count + ? WHERE id IN (?,?)"
	if mySQL != wantMy {
		t.Fatalf("mysql SQL = %q, want %q", mySQL, wantMy)
	}
	if len(myArgs) != 3 || myArgs[0] != int64(2) || myArgs[1] != uint64(5) || myArgs[2] != uint64(6) {
		t.Fatalf("mysql args = %#v", myArgs)
	}

	sqliteSQL, _ := buildChunkHitUpdateSQL("knowledge_chunks", "sqlite", 1, []uint64{7})
	if sqliteSQL != "UPDATE knowledge_chunks SET hit_count = hit_count + ? WHERE id IN (?)" {
		t.Fatalf("sqlite SQL = %q", sqliteSQL)
	}
}

func TestSyncFromDBOrphanCleanupAndEmptyPurge(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "sync_test.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.KnowledgeBase{}, &model.Document{}, &model.Chunk{}, &model.SearchLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db)
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	idx, err := OpenBleveEngine(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Kit: app.Kit(), Index: idx}
	t.Cleanup(func() { _ = svc.Close() })

	base, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{Name: "Sync KB", Scope: "general", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	doc1, err := svc.IngestText(ctx, base, "Doc One", "Unique token zeta111 for first doc.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	doc2, err := svc.IngestText(ctx, base, "Doc Two", "Unique token omega222 for second doc.", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: Equal counts (1 SQL enabled chunk vs 1 Bleve doc), but Bleve holds an orphan ID and lacks doc2.
	if _, err := db.Use[model.Document]().Where("ID", doc1.ID).Update(ctx, map[string]any{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Index.DeleteByField("doc_id", fmt.Sprintf("%d", doc2.ID)); err != nil {
		t.Fatal(err)
	}
	// Now Bleve has only doc1's chunk (count=1) while SQL has only doc2's chunk enabled (count=1).
	if err := svc.SyncFromDB(ctx); err != nil {
		t.Fatalf("SyncFromDB equal-count drift failed: %v", err)
	}
	resOld, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "zeta111"})
	if err != nil {
		t.Fatal(err)
	}
	if resOld.Total != 0 {
		t.Fatalf("expected disabled doc1 orphan to be purged by SyncFromDB, got %d hits", resOld.Total)
	}
	resNew, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "omega222"})
	if err != nil {
		t.Fatal(err)
	}
	if resNew.Total == 0 {
		t.Fatal("expected missing enabled doc2 to be indexed by SyncFromDB")
	}

	// Case 2: 0 enabled bases/docs in SQL must purge all existing Bleve docs.
	if _, err := db.Use[model.KnowledgeBase]().Where("ID", base.ID).Update(ctx, map[string]any{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncFromDB(ctx); err != nil {
		t.Fatalf("SyncFromDB empty purge failed: %v", err)
	}
	count, err := svc.Index.DocCount()
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected Bleve index to be empty after disabling all bases, got %d docs", count)
	}
}
