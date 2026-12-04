package reportservice

import (
	"context"
	"encoding/json"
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
