package reportservice

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula/setup"
)

func BenchmarkSnapshotPageRead(b *testing.B) {
	ctx := adminContext(1, 1, "*")
	root := b.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "bench_snapshot.sqlite"),
	})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(model.Report{}, model.ReportSnapshot{}, model.ReportExport{}); err != nil {
		b.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		b.Fatal(err)
	}
	app := aula.New().Database(db)
	if err := app.Freeze(ctx); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	kit := app.Kit()

	ds := aula.ReportDataset{
		Key:        "bench.orders",
		Label:      "Orders",
		Permission: "bench.orders.list",
		Fields: []aula.ReportField{
			aula.ReportDimension("id", "id", "ID", "number"),
			aula.ReportDimension("region", "region", "Region", "string"),
			aula.ReportMeasure("amount", "amount", "Amount", "number", "sum"),
		},
	}
	if err := kit.AddReportDataset(ds, func(context.Context, aula.ReportQuery) (*aula.ReportResult, error) {
		return &aula.ReportResult{}, nil
	}); err != nil {
		b.Fatal(err)
	}
	svc := New(kit)
	report, err := svc.Save(ctx, 0, model.Definition{
		Name:       "Large Snapshot",
		Slug:       "large-snapshot",
		DatasetKey: ds.Key,
		Mode:       "detail",
		Refresh:    model.RefreshConfig{Mode: "scheduled", CronExpr: "0 0 * * *", RetainSnapshots: 7},
		Columns: []model.ColumnConfig{
			{Kind: "field", Field: "id", Key: "id"},
			{Kind: "field", Field: "region", Key: "region"},
			{Kind: "field", Field: "amount", Key: "amount"},
		},
	})
	if err != nil {
		b.Fatal(err)
	}
	prep, err := svc.Prepare(ctx, QueryInput{ReportID: report.ID})
	if err != nil {
		b.Fatal(err)
	}
	rev, err := prep.revision()
	if err != nil {
		b.Fatal(err)
	}

	const totalRows = 5000
	rows := make([]map[string]any, totalRows)
	for i := range totalRows {
		rows[i] = map[string]any{
			"id":     i + 1,
			"region": fmt.Sprintf("region-%d", i%10),
			"amount": (i + 1) * 10,
		}
	}
	payload, err := json.Marshal(&aula.ReportResult{
		Columns: prep.output,
		Rows:    rows,
		Total:   totalRows,
	})
	if err != nil {
		b.Fatal(err)
	}
	if _, err := db.Use[model.ReportSnapshot]().Create(ctx, &model.ReportSnapshot{
		ActorID:     1,
		ReportID:    report.ID,
		ScopeKey:    prep.ScopeKey,
		Revision:    rev,
		Trigger:     "manual",
		Status:      "succeeded",
		RowCount:    totalRows,
		Payload:     json.RawMessage(payload),
		GeneratedAt: time.Now().UTC(),
	}); err != nil {
		b.Fatal(err)
	}

	// Prime once so steady-state page turns hit the decoded-snapshot LRU cache.
	if out, err := svc.Query(ctx, QueryInput{ReportID: report.ID, Page: 1, PageSize: 50}); err != nil || len(out.Data.Rows) != 50 {
		b.Fatalf("prime query failed: err=%v rows=%d", err, len(out.Data.Rows))
	}

	b.ReportAllocs()
	b.ResetTimer()
	page := 1
	for b.Loop() {
		out, err := svc.Query(ctx, QueryInput{ReportID: report.ID, Page: page, PageSize: 50})
		if err != nil {
			b.Fatal(err)
		}
		if len(out.Data.Rows) != 50 {
			b.Fatalf("expected 50 rows, got %d", len(out.Data.Rows))
		}
		page++
		if page > 100 {
			page = 1
		}
	}
}
