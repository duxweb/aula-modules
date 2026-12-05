package reportservice

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/queue"
)

func TestRecoverInterruptedExport(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	ctx := adminContext(8, 2, "*")
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "exports.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db)
	kit := app.Kit()
	if err := kit.Models(model.Report{}, model.ReportSnapshot{}, model.ReportExport{}); err != nil {
		t.Fatal(err)
	}
	if err := aula.Handle(kit, aula.ReportAdminIdentity, func(_ context.Context, id uint64) (*aula.ReportAdministrator, error) {
		return &aula.ReportAdministrator{ID: id, RoleID: 2, Permissions: []string{"*"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	ds := aula.ReportDataset{Key: "test.sequence", Label: "Sequence", Fields: []aula.ReportField{aula.ReportDimension("n", "N", "Sequence", "number")}}
	if err := kit.AddReportDataset(ds, func(_ context.Context, _ aula.ReportQuery) (*aula.ReportResult, error) {
		return &aula.ReportResult{Total: 1, Rows: []map[string]any{{"n": 17}}, Columns: ds.Fields}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := kit.AddQueueWorker(aula.WorkerDefinition{Name: "data", Label: "Data worker", Concurrency: 2}); err != nil {
		t.Fatal(err)
	}
	if err := kit.AddQueue(aula.QueueDefinition{Name: "data", Label: "Data jobs", Workers: []string{"data"}, Retry: 2, TimeoutSec: 300}); err != nil {
		t.Fatal(err)
	}
	s := New(kit)
	if err := s.RegisterJobs(); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	input := QueryInput{Query: &aula.ReportQuery{DatasetKey: ds.Key, Fields: []string{"n"}}}
	prepared, err := s.Prepare(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := prepared.revision()
	if err != nil {
		t.Fatal(err)
	}
	request, err := json.Marshal(exportRequest{input, prepared.Query, revision})
	if err != nil {
		t.Fatal(err)
	}
	row, err := db.Use[model.ReportExport]().Create(ctx, &model.ReportExport{OwnerID: 8, Format: "json", Status: "running", QuerySnapshot: string(request), ScopeKey: prepared.ScopeKey, DatasetKey: ds.Key, ReportName: ds.Label, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err = db.Use[model.ReportExport]().Where("ID", row.ID).Update(ctx, oro.Map{"UpdatedAt": now.Add(-20 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err = s.recoverExports(ctx, now); err != nil {
		t.Fatal(err)
	}
	claimed, err := db.Use[model.ReportExport]().Where("ID", row.ID).First(ctx)
	if err != nil || claimed == nil || claimed.QueueJobID == "" || claimed.Status != "pending" {
		t.Fatalf("unclaimed interrupted job: %+v, %v", claimed, err)
	}
	if err = s.recoverExports(ctx, now); err != nil {
		t.Fatal(err)
	}
	concurrent, err := db.Use[model.ReportExport]().Where("ID", row.ID).First(ctx)
	if err != nil || concurrent == nil || concurrent.QueueJobID != claimed.QueueJobID {
		t.Fatalf("duplicate handoff: %+v, %v", concurrent, err)
	}
	worker := queue.NewUnit(kit.Queues(), "data")
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = worker.Stop(ctx) })
	for deadline := time.Now().Add(5 * time.Second); ; {
		row, err = db.Use[model.ReportExport]().Where("ID", row.ID).First(ctx)
		if err != nil || row == nil {
			t.Fatal(row, err)
		}
		if row.Status == "succeeded" {
			break
		}
		if row.Status == "failed" || time.Now().After(deadline) {
			t.Fatal(row.Status, row.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	file, err := s.Download(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Reader.Close()
	var records []struct{ N int }
	if err := json.NewDecoder(file.Reader).Decode(&records); err != nil || len(records) != 1 || records[0].N != 17 {
		t.Fatal(records, err)
	}
}

type keysetTestRow struct {
	oro.Model
	Label string
	Score int
}

func (keysetTestRow) Define(s *oro.SchemaBuilder) {
	s.Table("test_keyset_export_rows")
	s.Field("Label").String().Size(64)
	s.Field("Score").Int()
}

func TestKeysetExportParityAndSnapshotLRUCache(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	ctx := adminContext(1, 1, "*")
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "keyset.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db)
	kit := app.Kit()
	if err := kit.Models(model.Report{}, model.ReportSnapshot{}, model.ReportExport{}, keysetTestRow{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	const totalRows = 455 // spans 3 batches (200 + 200 + 55)
	batchRows := make([]*keysetTestRow, 0, totalRows)
	for i := range totalRows {
		batchRows = append(batchRows, &keysetTestRow{Label: fmt.Sprintf("row-%03d", i+1), Score: (i + 1) * 3})
	}
	if _, err := db.Use[keysetTestRow]().CreateMany(ctx, batchRows); err != nil {
		t.Fatal(err)
	}

	var queryCount int
	var maxPageSeen int
	ds := aula.ReportDataset{
		Key:         "test.keyset",
		Label:       "Keyset Rows",
		DefaultSort: "id",
		Fields: []aula.ReportField{
			aula.ReportDimension("id", "id", "ID", "number"),
			aula.ReportDimension("label", "label", "Label", "string"),
			aula.ReportDimension("score", "score", "Score", "number"),
		},
	}
	if err := kit.AddReportDataset(ds, func(callCtx context.Context, q aula.ReportQuery) (*aula.ReportResult, error) {
		queryCount++
		if q.Page > maxPageSeen {
			maxPageSeen = q.Page
		}
		return aula.QueryReportSource(callCtx, db, db.Table("test_keyset_export_rows"), ds, q, "id")
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	s := New(kit)

	// Export ASC with hidden ID (only label & score requested) -> must use keyset pagination (Page always 1).
	in := ExportInput{
		QueryInput: QueryInput{
			Query: &aula.ReportQuery{
				DatasetKey: ds.Key,
				Mode:       "detail",
				Fields:     []string{"label", "score"},
				Sort:       []string{"id"},
			},
		},
		Format: "json",
	}
	_, file, err := s.Export(ctx, in)
	if err != nil {
		t.Fatalf("keyset ASC export: %v", err)
	}
	rawKeyset, err := io.ReadAll(file.Reader)
	_ = file.Reader.Close()
	if err != nil {
		t.Fatal(err)
	}
	if maxPageSeen != 1 {
		t.Fatalf("expected keyset pagination to stay on page 1 (OFFSET 0), saw page %d", maxPageSeen)
	}
	if queryCount != 3 {
		t.Fatalf("expected 3 keyset batches for %d rows, got %d", totalRows, queryCount)
	}
	var gotKeyset []map[string]any
	if err := json.Unmarshal(rawKeyset, &gotKeyset); err != nil {
		t.Fatal(err)
	}
	if len(gotKeyset) != totalRows {
		t.Fatalf("keyset ASC exported %d rows, want %d", len(gotKeyset), totalRows)
	}
	// Compare byte-for-byte / row-for-row against offset pagination via executePage.
	prep, err := s.Prepare(ctx, in.QueryInput)
	if err != nil {
		t.Fatal(err)
	}
	var gotOffset []map[string]any
	for page := 1; ; page++ {
		res, err := s.executePage(ctx, prep, page, 200, false)
		if err != nil {
			t.Fatal(err)
		}
		gotOffset = append(gotOffset, res.Rows...)
		if len(res.Rows) == 0 || len(gotOffset) >= int(res.Total) {
			break
		}
	}
	if len(gotOffset) != len(gotKeyset) {
		t.Fatalf("parity length mismatch: offset=%d keyset=%d", len(gotOffset), len(gotKeyset))
	}
	for i := range gotKeyset {
		if gotKeyset[i]["label"] != gotOffset[i]["label"] || fmt.Sprint(gotKeyset[i]["score"]) != fmt.Sprint(gotOffset[i]["score"]) {
			t.Fatalf("row %d mismatch: keyset=%v offset=%v", i, gotKeyset[i], gotOffset[i])
		}
		if _, leaked := gotKeyset[i]["id"]; leaked {
			t.Fatalf("hidden id column should not leak into output row %d", i)
		}
	}

	// Verify DESC keyset export parity as well.
	queryCount, maxPageSeen = 0, 0
	inDesc := ExportInput{
		QueryInput: QueryInput{
			Query: &aula.ReportQuery{
				DatasetKey: ds.Key,
				Mode:       "detail",
				Fields:     []string{"id", "label"},
				Sort:       []string{"-id"},
			},
		},
		Format: "json",
	}
	_, descFile, err := s.Export(ctx, inDesc)
	if err != nil {
		t.Fatalf("keyset DESC export: %v", err)
	}
	rawDesc, err := io.ReadAll(descFile.Reader)
	_ = descFile.Reader.Close()
	if err != nil {
		t.Fatal(err)
	}
	if maxPageSeen != 1 {
		t.Fatalf("expected DESC keyset pagination to stay on page 1, saw page %d", maxPageSeen)
	}
	var gotDesc []map[string]any
	if err := json.Unmarshal(rawDesc, &gotDesc); err != nil {
		t.Fatal(err)
	}
	if len(gotDesc) != totalRows || gotDesc[0]["label"] != fmt.Sprintf("row-%03d", totalRows) || gotDesc[totalRows-1]["label"] != "row-001" {
		t.Fatalf("unexpected DESC keyset output: len=%d first=%v last=%v", len(gotDesc), gotDesc[0], gotDesc[len(gotDesc)-1])
	}

	// Verify snapshot LRU cache bounds at maxSnapshotCacheEntries (16).
	cache := newSnapshotLRUCache(16)
	for i := uint64(1); i <= 20; i++ {
		cache.put(snapshotCacheKey{id: i, updatedAt: int64(i)}, &aula.ReportResult{Total: int64(i)})
	}
	if len(cache.items) != 16 {
		t.Fatalf("expected LRU cache size capped at 16, got %d", len(cache.items))
	}
	if _, ok := cache.get(snapshotCacheKey{id: 1, updatedAt: 1}); ok {
		t.Fatal("expected oldest entry (id=1) to be evicted")
	}
	if v, ok := cache.get(snapshotCacheKey{id: 20, updatedAt: 20}); !ok || v.Total != 20 {
		t.Fatalf("expected newest entry (id=20) to hit, got ok=%v v=%+v", ok, v)
	}
}
