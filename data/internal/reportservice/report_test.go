package reportservice

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func adminContext(id, role uint64, permissions ...string) context.Context {
	return auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": id, "role_id": role, "permissions": permissions}})
}

func TestLifecycleAndSnapshotIsolation(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := adminContext(7, 2, "*")
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "report.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err = db.Register(model.Report{}, model.ReportSnapshot{}, model.ReportExport{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db)
	if err = app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	kit := app.Kit()
	if err = kit.DeclareDataScope("test.usage", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		t.Fatal(err)
	}
	department := uint64(1)
	if err = kit.SetDataScopeResolver(func(ctx context.Context, _ string) (aula.DataScopeGrant, error) {
		a, e := kit.ReportActor(ctx)
		return aula.DataScopeGrant{ActorID: a.ID, DepartmentID: department, Read: aula.ScopeDepartment, Write: aula.ScopeNone}, e
	}); err != nil {
		t.Fatal(err)
	}
	readerEligible := true
	if err = aula.Handle(kit, aula.ReportAdminIdentity, func(_ context.Context, id uint64) (*aula.ReportAdministrator, error) {
		if id != 9 || !readerEligible {
			return nil, nil
		}
		return &aula.ReportAdministrator{ID: id, RoleID: 2, Permissions: []string{"test.usage.list"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	ds := aula.ReportDataset{Key: "test.usage", Label: "Usage", Permission: "test.usage.list", DataScopeResource: "test.usage", Fields: []aula.ReportField{{Name: "cost", Label: "Cost", Role: "both", Type: "number", DefaultVisible: true, Aggregations: []string{"sum"}, Filterable: true, Operators: []string{"eq"}}}}
	if err = kit.AddReportDataset(ds, func(ctx context.Context, q aula.ReportQuery) (*aula.ReportResult, error) {
		calls++
		actor, e := kit.ReportActor(ctx)
		if e != nil {
			return nil, e
		}
		return &aula.ReportResult{Rows: []map[string]any{{"cost": float64(actor.ID - 3)}}, Totals: map[string]any{"cost": float64(8)}, Total: 1}, nil
	}); err != nil {
		t.Fatal(err)
	}
	svc := New(kit)
	d := model.Definition{Name: "Usage cost", Slug: "usage-cost", DatasetKey: ds.Key, Publish: model.ReportPublishConfig{Enabled: true}, Visibility: "roles", RoleIDs: model.IDs{2}, Columns: model.Columns{{Key: "cost", Field: "cost", SummaryOp: "sum"}, {Key: "double", Kind: "formula", Formula: "cost*2", SummaryOp: "formula", SummaryFormula: "cost*2"}}, RuntimeFilters: model.Names{"cost"}, Refresh: model.RefreshConfig{Mode: "cached", CacheTTLSec: 45}}
	row, err := svc.Save(ctx, 0, d)
	if err != nil {
		t.Fatal(err)
	}
	input := QueryInput{ReportID: row.ID}
	live, err := svc.Query(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || live.Data.Rows[0]["double"] != float64(8) || live.Data.Totals["double"] != float64(16) {
		t.Fatalf("%+v, %v", live.Data, calls)
	}
	cached, err := svc.Query(ctx, input)
	if err != nil || cached.Meta.Source != "cache" || calls != 1 {
		t.Fatalf("%+v, %v, %v", cached.Meta, err, calls)
	}
	input.Force = true
	if _, err = svc.Query(ctx, input); err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
	input.Force = false
	got, err := svc.PublishedPages(ctx)
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	for _, outsider := range []context.Context{adminContext(9, 3, "test.usage.list"), adminContext(9, 2, "other.permission")} {
		pages, e := svc.PublishedPages(outsider)
		if e != nil || len(pages) != 0 {
			t.Fatal(pages, e)
		}
		if _, e = svc.Query(outsider, input); e == nil {
			t.Fatal("unauthorized report query")
		}
	}
	d.Refresh.Mode = "scheduled"
	row, err = svc.Save(ctx, row.ID, d)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := svc.Snapshot(ctx, row.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if snap.RowCount != 1 || snap.Status != "succeeded" {
		t.Fatal(snap)
	}
	old := input
	old.SnapshotID = snap.ID
	result, err := svc.Query(ctx, old)
	if err != nil || result.Meta.Source != "snapshot" {
		t.Fatal(result.Meta, err)
	}
	temp := input
	temp.Filters = []aula.ReportFilter{{Field: "cost", Operator: "eq", Value: 4}}
	result, err = svc.Query(ctx, temp)
	if err != nil || !result.Meta.Temporary || result.Meta.Source != "realtime" {
		t.Fatal(result.Meta, err)
	}
	reader := adminContext(9, 2, ds.Permission)
	firstRead, e := svc.Query(reader, input)
	if e != nil || firstRead.Meta.Source != "snapshot" || firstRead.Meta.SnapshotID == snap.ID || firstRead.Data.Rows[0]["cost"] != float64(6) {
		t.Fatal("reader baseline", firstRead, e)
	}
	before := calls
	if _, err = svc.Snapshot(ctx, row.ID, "cron"); err != nil || calls != before+2 {
		t.Fatal("cron failed to refresh reader partition", err, calls-before)
	}
	history, e := svc.Snapshots(reader, row.ID)
	if e != nil || len(history) != 2 {
		t.Fatal(history, e)
	}
	refreshed, e := svc.Query(reader, input)
	if e != nil || refreshed.Meta.SnapshotID == firstRead.Meta.SnapshotID || refreshed.Data.Rows[0]["cost"] != float64(6) {
		t.Fatal("reader refreshed with wrong identity", refreshed, e)
	}
	before = calls
	readerEligible = false
	if _, err = svc.Snapshot(ctx, row.ID, "cron"); err != nil || calls != before+1 {
		t.Fatal("revoked reader was refreshed", err, calls-before)
	}
	department = 2
	if _, err = svc.Query(ctx, old); err == nil {
		t.Fatal("old grant snapshot disclosed")
	}
	department = 1
	d.Name = "Changed"
	if _, err = svc.Save(ctx, row.ID, d); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Query(ctx, old); err == nil {
		t.Fatal("old definition snapshot disclosed")
	}
	if _, err = svc.Duplicate(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if err = svc.Delete(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if count, e := db.Use[model.ReportSnapshot]().Where("ReportID", row.ID).Count(ctx); e != nil || count != 0 {
		t.Fatal(fmt.Sprint(count, e))
	}
}

func TestDatasetRevisionDistinguishesReusedKeys(t *testing.T) {
	// New collections can reuse a deleted slug and expose the same fields.
	// Cache hits, historical snapshots and export downloads all use revision().
	plan := &PreparedQuery{
		Definition: &model.Report{Definition: model.Definition{Slug: "daily-leads", DatasetKey: "cms.leads"}},
		dataset:    aula.ReportDataset{Key: "cms.leads", Revision: "collection-1"},
	}
	previous, err := plan.revision()
	if err != nil {
		t.Fatal(err)
	}
	plan.dataset.Revision = "collection-2"
	current, err := plan.revision()
	if err != nil || current == previous {
		t.Fatalf("dataset identity did not invalidate stored results: %s, %s, %v", previous, current, err)
	}
}
