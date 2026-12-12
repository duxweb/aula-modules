package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
)

func newFeatureTestService(t *testing.T) (*Service, *model.KnowledgeBase, *model.KnowledgeBase) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "features.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	if err := db.Register(&model.KnowledgeBase{}, &model.Document{}, &model.Chunk{}, &model.SearchLog{}, &model.PendingCleanup{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	app := aula.New().Database(db)
	app.Kit().Storage().RegisterDriver("local", storage.LocalDriver(storage.Root(filepath.Join(root, "storage"))))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	svc, err := New(app.Kit(), nil, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	if err := svc.RegisterJobs(); err != nil {
		t.Fatal(err)
	}

	base1, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{
		Name:          "Primary KB",
		Scope:         "general",
		ChunkStrategy: "heading",
		ChunkSize:     800,
		ChunkOverlap:  100,
		Enabled:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	base2, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{
		Name:          "Archive KB",
		Scope:         "general",
		ChunkStrategy: "heading",
		ChunkSize:     800,
		ChunkOverlap:  100,
		Enabled:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, base1, base2
}

func TestSHA256DeduplicationSkipAndOverwrite(t *testing.T) {
	ctx := context.Background()
	svc, base, _ := newFeatureTestService(t)

	// 1. Text deduplication: allow, skip, overwrite
	content := "# Policy\n\nAll employees must follow the security checklist."
	res1, err := svc.IngestTextWithOptions(ctx, base, "Security v1", content, "", IngestOptions{
		Tags:     []string{"security"},
		Metadata: map[string]string{"owner": "secops"},
	})
	if err != nil {
		t.Fatalf("ingest text 1: %v", err)
	}
	if res1.Duplicate || res1.Document.ContentHash != SHA256Hex([]byte(content)) {
		t.Fatalf("unexpected initial result: dup=%v hash=%q", res1.Duplicate, res1.Document.ContentHash)
	}

	// Skip policy returns existing doc with Duplicate=true.
	resSkip, err := svc.IngestTextWithOptions(ctx, base, "Security Dup", content, "", IngestOptions{
		DuplicatePolicy: DuplicatePolicySkip,
	})
	if err != nil {
		t.Fatalf("ingest text skip: %v", err)
	}
	if !resSkip.Duplicate || resSkip.Document.ID != res1.Document.ID {
		t.Fatalf("expected skip duplicate of doc %d, got dup=%v id=%d", res1.Document.ID, resSkip.Duplicate, resSkip.Document.ID)
	}

	// Overwrite policy preserves Document.ID and updates metadata/title in-place.
	resOver, err := svc.IngestTextWithOptions(ctx, base, "Security v2", content, "", IngestOptions{
		DuplicatePolicy: DuplicatePolicyOverwrite,
		Tags:            []string{"security", "updated"},
	})
	if err != nil {
		t.Fatalf("ingest text overwrite: %v", err)
	}
	if resOver.Duplicate || resOver.Document.ID != res1.Document.ID || resOver.Document.Title != "Security v2" {
		t.Fatalf("expected in-place overwrite preserving id=%d, got dup=%v id=%d title=%q", res1.Document.ID, resOver.Duplicate, resOver.Document.ID, resOver.Document.Title)
	}

	// Default allow policy creates a new document.
	resAllow, err := svc.IngestTextWithOptions(ctx, base, "Security Copy", content, "", IngestOptions{})
	if err != nil {
		t.Fatalf("ingest text allow: %v", err)
	}
	if resAllow.Duplicate || resAllow.Document.ID == res1.Document.ID {
		t.Fatalf("expected new document under allow policy, got id=%d", resAllow.Document.ID)
	}

	// 2. File bytes deduplication
	fileBytes := []byte("# Handbook\n\nWelcome to Aula Knowledge.")
	fRes1, err := svc.IngestDocumentWithOptions(ctx, base, DocumentSource{
		Filename: "handbook.md",
		Data:     fileBytes,
		Text:     string(fileBytes),
	}, ".md", IngestOptions{})
	if err != nil {
		t.Fatalf("ingest file 1: %v", err)
	}
	fResSkip, err := svc.IngestDocumentWithOptions(ctx, base, DocumentSource{
		Filename: "handbook-copy.md",
		Data:     fileBytes,
		Text:     string(fileBytes),
	}, ".md", IngestOptions{DuplicatePolicy: DuplicatePolicySkip})
	if err != nil {
		t.Fatalf("ingest file skip: %v", err)
	}
	if !fResSkip.Duplicate || fResSkip.Document.ID != fRes1.Document.ID {
		t.Fatalf("expected file skip duplicate of %d, got dup=%v id=%d", fRes1.Document.ID, fResSkip.Duplicate, fResSkip.Document.ID)
	}

	// 3. QA deduplication
	pairs := []QAPair{{Question: "What is Aula?", Answer: "An admin and AI platform."}}
	qaRes1, err := svc.IngestQAWithOptions(ctx, base, "FAQ v1", pairs, IngestOptions{})
	if err != nil {
		t.Fatalf("ingest qa 1: %v", err)
	}
	qaResOver, err := svc.IngestQAWithOptions(ctx, base, "FAQ v2", pairs, IngestOptions{DuplicatePolicy: DuplicatePolicyOverwrite})
	if err != nil {
		t.Fatalf("ingest qa overwrite: %v", err)
	}
	if qaResOver.Duplicate || qaResOver.Document.ID != qaRes1.Document.ID || qaResOver.Document.Title != "FAQ v2" {
		t.Fatalf("expected qa overwrite preserving id=%d, got id=%d title=%q", qaRes1.Document.ID, qaResOver.Document.ID, qaResOver.Document.Title)
	}

	// 4. URL deduplication
	svc.FetchWebPageFunc = func(_ context.Context, _ string) (string, string, error) {
		return "Docs Home", "# Docs\n\nOfficial documentation content.", nil
	}
	urlRes1, err := svc.IngestURLWithOptions(ctx, base, "https://docs.example.com/start", IngestOptions{})
	if err != nil {
		t.Fatalf("ingest url 1: %v", err)
	}
	urlResSkip, err := svc.IngestURLWithOptions(ctx, base, "https://docs.example.com/start", IngestOptions{DuplicatePolicy: DuplicatePolicySkip})
	if err != nil {
		t.Fatalf("ingest url skip: %v", err)
	}
	if !urlResSkip.Duplicate || urlResSkip.Document.ID != urlRes1.Document.ID {
		t.Fatalf("expected url skip duplicate of %d, got dup=%v id=%d", urlRes1.Document.ID, urlResSkip.Duplicate, urlResSkip.Document.ID)
	}
}

func TestDocumentTagsAndBlevePreFiltering(t *testing.T) {
	ctx := context.Background()
	svc, base, _ := newFeatureTestService(t)

	docFin, err := svc.IngestTextWithOptions(ctx, base, "Finance Reimbursement", "Reimbursement approval workflow for travel expenses.", "", IngestOptions{
		Tags: []string{"finance", "2025"},
	})
	if err != nil {
		t.Fatal(err)
	}
	docHR, err := svc.IngestTextWithOptions(ctx, base, "HR Onboarding", "Reimbursement approval workflow for new hire equipment.", "", IngestOptions{
		Tags: []string{"hr", "2025"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Filter by "finance" -> only docFin returned.
	res, err := svc.Search(ctx, SearchInput{
		KnowledgeBaseID: base.ID,
		Query:           "Reimbursement approval",
		Tags:            []string{"finance"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].DocumentID != docFin.Document.ID {
		t.Fatalf("expected only finance doc %d, got %+v", docFin.Document.ID, res.Items)
	}

	// Update tags on docHR to include "finance" -> Bleve re-indexes -> both returned!
	newTags := []string{"hr", "finance"}
	if _, err := svc.UpdateDocumentFields(ctx, docHR.Document.ID, UpdateDocumentInput{Tags: &newTags}); err != nil {
		t.Fatal(err)
	}
	resAfter, err := svc.Search(ctx, SearchInput{
		KnowledgeBaseID: base.ID,
		Query:           "Reimbursement approval",
		Tags:            []string{"finance"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resAfter.Items) != 2 {
		t.Fatalf("expected 2 hits after tag update, got %d", len(resAfter.Items))
	}
}

func TestSearchHitCountAndSearchLogs(t *testing.T) {
	ctx := context.Background()
	svc, base, _ := newFeatureTestService(t)

	docRes, err := svc.IngestTextWithOptions(ctx, base, "Latency Guide", "Bleve BM25 indexing delivers sub-millisecond retrieval.", "", IngestOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Hit twice.
	for range 2 {
		res, err := svc.Search(ctx, SearchInput{
			KnowledgeBaseID: base.ID,
			Query:           "sub-millisecond retrieval",
			Source:          "ai",
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Items) == 0 {
			t.Fatal("expected at least 1 hit")
		}
	}

	if err := svc.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	chunks, err := svc.Kit.DB().Use[model.Chunk]().Where("DocumentID", docRes.Document.ID).Get(ctx)
	if err != nil || len(chunks) == 0 {
		t.Fatalf("load chunks: %v len=%d", err, len(chunks))
	}
	if chunks[0].HitCount != 2 {
		t.Fatalf("expected chunk hit_count=2, got %d", chunks[0].HitCount)
	}

	// Zero-hit query should also be logged.
	zeroRes, err := svc.Search(ctx, SearchInput{
		KnowledgeBaseID: base.ID,
		Query:           "nonexistentquantumtermxyz",
		Source:          "admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(zeroRes.Items) != 0 {
		t.Fatalf("expected 0 hits, got %d", len(zeroRes.Items))
	}

	if err := svc.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	logs, err := svc.Kit.DB().Use[model.SearchLog]().OrderByDesc("ID").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 3 {
		t.Fatalf("expected 3 search logs, got %d", len(logs))
	}
	if logs[0].HitCount != 0 || logs[0].Source != "admin" {
		t.Fatalf("expected latest log to be zero-hit admin search, got %+v", logs[0])
	}
	if logs[1].HitCount != 1 || logs[1].TopScore <= 0 || logs[1].Source != "ai" {
		t.Fatalf("expected previous log to be ai hit with score > 0, got %+v", logs[1])
	}
}

func TestScheduledURLSync(t *testing.T) {
	ctx := context.Background()
	svc, base, _ := newFeatureTestService(t)

	// Verify scheduled task registration.
	tasks, err := svc.Kit.CollectScheduledTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, spec := range tasks {
		if spec.Key == TaskURLSync && spec.DefaultCron == "0 4 * * *" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected scheduled task %q with cron 0 4 * * *, got %+v", TaskURLSync, tasks)
	}

	currentMD := "# Release Notes\n\nVersion 1.0 introduces Bleve search."
	svc.FetchWebPageFunc = func(_ context.Context, _ string) (string, string, error) {
		return "Release Notes", currentMD, nil
	}

	urlRes, err := svc.IngestURLWithOptions(ctx, base, "https://docs.example.com/releases", IngestOptions{
		SyncInterval: SyncIntervalDaily,
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := urlRes.Document
	initialChunks, err := svc.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).Get(ctx)
	if err != nil || len(initialChunks) == 0 {
		t.Fatalf("load initial chunks: %v", err)
	}
	initialChunkID := initialChunks[0].ID

	// Not due yet -> Checked == 0.
	resNotDue, err := svc.SyncDueURLDocuments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if resNotDue.Checked != 0 {
		t.Fatalf("expected 0 checked when not due, got %+v", resNotDue)
	}

	// Force LastSyncedAt to 25 hours ago -> due, but content unchanged -> NO re-chunk!
	past := time.Now().UTC().Add(-25 * time.Hour)
	if _, err := svc.Kit.DB().Use[model.Document]().Where("ID", doc.ID).Update(ctx, oro.Map{"LastSyncedAt": &past}); err != nil {
		t.Fatal(err)
	}
	resUnchanged, err := svc.SyncDueURLDocuments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if resUnchanged.Checked != 1 || resUnchanged.Unchanged != 1 || resUnchanged.Updated != 0 {
		t.Fatalf("expected unchanged sync, got %+v", resUnchanged)
	}
	afterUnchangedChunks, _ := svc.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).Get(ctx)
	if len(afterUnchangedChunks) != len(initialChunks) || afterUnchangedChunks[0].ID != initialChunkID {
		t.Fatalf("expected chunk ID %d unchanged on identical hash, got %+v", initialChunkID, afterUnchangedChunks)
	}

	// Change content and make due again -> re-chunk and re-index!
	currentMD = "# Release Notes\n\nVersion 2.0 adds scheduled sync and tags."
	if _, err := svc.Kit.DB().Use[model.Document]().Where("ID", doc.ID).Update(ctx, oro.Map{"LastSyncedAt": &past}); err != nil {
		t.Fatal(err)
	}
	resUpdated, err := svc.SyncDueURLDocuments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if resUpdated.Checked != 1 || resUpdated.Updated != 1 || resUpdated.Unchanged != 0 {
		t.Fatalf("expected updated sync, got %+v", resUpdated)
	}
	updatedDoc, _ := svc.Kit.DB().Use[model.Document]().Where("ID", doc.ID).First(ctx)
	if updatedDoc.ContentHash != SHA256Hex([]byte(currentMD)) {
		t.Fatalf("expected updated content hash, got %q", updatedDoc.ContentHash)
	}
	searchRes, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "scheduled sync"})
	if err != nil {
		t.Fatal(err)
	}
	if len(searchRes.Items) != 1 || searchRes.Items[0].DocumentID != doc.ID {
		t.Fatalf("expected updated URL content in Bleve, got %+v", searchRes.Items)
	}
}

func TestBatchDocumentsEnableDisableMoveDelete(t *testing.T) {
	ctx := context.Background()
	svc, base1, base2 := newFeatureTestService(t)

	d1, err := svc.IngestTextWithOptions(ctx, base1, "Batch Alpha", "Alpha deployment runbook for kubernetes.", "", IngestOptions{Tags: []string{"ops"}})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := svc.IngestTextWithOptions(ctx, base1, "Batch Beta", "Beta deployment runbook for kubernetes.", "", IngestOptions{Tags: []string{"ops"}})
	if err != nil {
		t.Fatal(err)
	}
	ids := []uint64{d1.Document.ID, d2.Document.ID}

	// Disable -> removed from Bleve.
	n, err := svc.BatchDocuments(ctx, "disable", ids, 0)
	if err != nil || n != 2 {
		t.Fatalf("batch disable: n=%d err=%v", n, err)
	}
	s1, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base1.ID, Query: "kubernetes"})
	if err != nil || len(s1.Items) != 0 {
		t.Fatalf("expected 0 hits after disable, got %d err=%v", len(s1.Items), err)
	}

	// Enable -> back in Bleve.
	n, err = svc.BatchDocuments(ctx, "enable", ids, 0)
	if err != nil || n != 2 {
		t.Fatalf("batch enable: n=%d err=%v", n, err)
	}
	s2, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base1.ID, Query: "kubernetes", Tags: []string{"ops"}})
	if err != nil || len(s2.Items) != 2 {
		t.Fatalf("expected 2 hits after enable, got %d err=%v", len(s2.Items), err)
	}

	// Move -> moved to base2 in SQL and Bleve.
	n, err = svc.BatchDocuments(ctx, "move", ids, base2.ID)
	if err != nil || n != 2 {
		t.Fatalf("batch move: n=%d err=%v", n, err)
	}
	sBase1, _ := svc.Search(ctx, SearchInput{KnowledgeBaseID: base1.ID, Query: "kubernetes"})
	if len(sBase1.Items) != 0 {
		t.Fatalf("expected 0 hits in base1 after move, got %d", len(sBase1.Items))
	}
	sBase2, _ := svc.Search(ctx, SearchInput{KnowledgeBaseID: base2.ID, Query: "kubernetes", Tags: []string{"ops"}})
	if len(sBase2.Items) != 2 {
		t.Fatalf("expected 2 hits in base2 after move, got %d", len(sBase2.Items))
	}

	// Delete -> gone from SQL and Bleve.
	n, err = svc.BatchDocuments(ctx, "delete", ids, 0)
	if err != nil || n != 2 {
		t.Fatalf("batch delete: n=%d err=%v", n, err)
	}
	sAfterDel, _ := svc.Search(ctx, SearchInput{KnowledgeBaseID: base2.ID, Query: "kubernetes"})
	if len(sAfterDel.Items) != 0 {
		t.Fatalf("expected 0 hits after delete, got %d", len(sAfterDel.Items))
	}
	rem, _ := svc.Kit.DB().Use[model.Document]().Where("KnowledgeBaseID", base2.ID).Count(ctx)
	if rem != 0 {
		t.Fatalf("expected 0 docs remaining in SQL, got %d", rem)
	}
}

func TestSearchANDFirstWithORFallback(t *testing.T) {
	ctx := context.Background()
	svc, base, _ := newFeatureTestService(t)

	if _, err := svc.IngestText(ctx, base, "Health Report", "Company: AlphaGroup\nName: Alice Beta", "", nil); err != nil {
		t.Fatalf("ingest doc1: %v", err)
	}
	if _, err := svc.IngestText(ctx, base, "Other Doc", "Company: AlphaGroup\nName: Charlie Delta", "", nil); err != nil {
		t.Fatalf("ingest doc2: %v", err)
	}
	if _, err := svc.IngestText(ctx, base, "Personnel", "姓名: 曲鹏\n单位: 陕鼓集团", "", nil); err != nil {
		t.Fatalf("ingest doc3: %v", err)
	}
	if _, err := svc.IngestText(ctx, base, "Personnel 2", "姓名: 张鹏\n单位: 陕鼓集团", "", nil); err != nil {
		t.Fatalf("ingest doc4: %v", err)
	}
	if _, err := svc.IngestText(ctx, base, "Personnel 3", "姓名: 曲伟\n单位: 陕鼓集团", "", nil); err != nil {
		t.Fatalf("ingest doc5: %v", err)
	}

	// 1. Two-term query: strict AND returns only the chunk containing both terms.
	bothRes, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "AlphaGroup Beta", Limit: 10})
	if err != nil {
		t.Fatalf("search both: %v", err)
	}
	if len(bothRes.Items) != 1 || !strings.Contains(bothRes.Items[0].Content, "Alice Beta") {
		t.Fatalf("expected only Alice Beta hit for AND query, got %+v", bothRes.Items)
	}

	// 2. Cross-field AND: one term in title, one term in content.
	crossRes, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "Health Beta", Limit: 10})
	if err != nil {
		t.Fatalf("search cross-field: %v", err)
	}
	if len(crossRes.Items) != 1 || crossRes.Items[0].DocumentTitle != "Health Report" {
		t.Fatalf("expected Health Report cross-field AND hit, got %+v", crossRes.Items)
	}

	// 3. Unmatched second term: strict AND returns 0, automatically falls back to OR.
	fallbackRes, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "AlphaGroup nonexistenttokenxyz", Limit: 10})
	if err != nil {
		t.Fatalf("search fallback: %v", err)
	}
	if len(fallbackRes.Items) != 2 {
		t.Fatalf("expected 2 OR-fallback hits for AlphaGroup, got %d", len(fallbackRes.Items))
	}

	// 4. Multi-char Chinese name: strict AND returns only 曲鹏, not 张鹏 or 曲伟.
	cnRes, err := svc.Search(ctx, SearchInput{KnowledgeBaseID: base.ID, Query: "曲鹏", Limit: 10})
	if err != nil {
		t.Fatalf("search cn name: %v", err)
	}
	if len(cnRes.Items) != 1 || !strings.Contains(cnRes.Items[0].Content, "曲鹏") {
		t.Fatalf("expected only 曲鹏 hit, got %+v", cnRes.Items)
	}
}
