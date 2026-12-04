package reportservice

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/formula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestReportRegressions(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := adminContext(7, 2, "*")
	super := auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": uint64(99), "role_id": uint64(1), "superuser": true, "permissions": []string{"*"}}})
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "report_reg.sqlite")})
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
	if err = kit.DeclareDataScope("test.orders", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		t.Fatal(err)
	}
	if err = kit.SetDataScopeResolver(func(ctx context.Context, _ string) (aula.DataScopeGrant, error) {
		a, e := kit.ReportActor(ctx)
		return aula.DataScopeGrant{ActorID: a.ID, DepartmentID: 1, Read: aula.ScopeDepartment, Write: aula.ScopeNone}, e
	}); err != nil {
		t.Fatal(err)
	}
	if err = aula.Handle(kit, aula.ReportAdminIdentity, func(_ context.Context, id uint64) (*aula.ReportAdministrator, error) {
		if id == 9 {
			return &aula.ReportAdministrator{ID: 9, RoleID: 2, Permissions: []string{"test.orders.list"}}, nil
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	ds := aula.ReportDataset{
		Key:               "test.orders",
		Label:             "Orders",
		Permission:        "test.orders.list",
		DataScopeResource: "test.orders",
		Fields: []aula.ReportField{
			{Name: "id", Label: "ID", Role: "dimension", Type: "number", DefaultVisible: false, Filterable: true},
			{Name: "region", Label: "Region", Role: "dimension", Type: "string", DefaultVisible: true, Filterable: true},
			{Name: "amount", Label: "Amount", Role: "metric", Type: "number", DefaultVisible: true, Aggregations: []string{"sum"}},
		},
	}
	if err = kit.AddReportDataset(ds, func(ctx context.Context, q aula.ReportQuery) (*aula.ReportResult, error) {
		calls++
		return &aula.ReportResult{
			Rows:  []map[string]any{{"id": 42, "region": "east", "amount": 100}},
			Total: 1,
		}, nil
	}); err != nil {
		t.Fatal(err)
	}
	svc := New(kit)

	// 1. Superuser can see private and non-matching roles reports.
	visFalse := false
	priv, err := svc.Save(ctx, 0, model.Definition{
		Name: "Private orders", Slug: "private-orders", DatasetKey: ds.Key, Mode: "detail", Visibility: "private",
		Columns: []model.ColumnConfig{
			{Kind: "field", Field: "id", Key: "id", Visible: &visFalse},
			{Kind: "field", Field: "region", Key: "region", DrillLink: "/orders/{id}"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Get(super, priv.ID, ""); err != nil {
		t.Fatalf("superuser should access private report: %v", err)
	}

	// 2. Hidden drill-down placeholder {id} is preserved in row data without appearing in output columns.
	qOut, err := svc.Query(ctx, QueryInput{ReportID: priv.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(qOut.Data.Columns) != 1 || qOut.Data.Columns[0].Name != "region" {
		t.Fatalf("unexpected visible columns: %+v", qOut.Data.Columns)
	}
	if qOut.Data.Rows[0]["id"] != 42 {
		t.Fatalf("expected hidden drill-down id=42 in row, got %+v", qOut.Data.Rows[0])
	}

	// 3. ValidateFormula: blank column key, self-cycle, mutual cycle, summary-layer GroupBy rejection.
	draft := &model.Definition{
		DatasetKey: ds.Key, Mode: "detail",
		Columns: []model.ColumnConfig{
			{Kind: "field", Field: "amount", Key: "amount"},
			{Kind: "formula", Key: "", Formula: ""},
		},
	}
	if out, err := svc.ValidateFormula(ctx, FormulaInput{Draft: draft, Expression: "amount * 2", Layer: "row"}); err != nil || !out.Valid {
		t.Fatalf("blank column key broke validation: %+v %v", out, err)
	}
	draftSelf := &model.Definition{
		DatasetKey: ds.Key, Mode: "detail",
		Columns: []model.ColumnConfig{
			{Kind: "field", Field: "amount", Key: "amount"},
			{Kind: "formula", Key: "a", Formula: "a + 1"},
		},
	}
	if out, err := svc.ValidateFormula(ctx, FormulaInput{Draft: draftSelf, Key: "a", Expression: "a + 1", Layer: "row"}); err != nil || out.Valid {
		t.Fatalf("expected self-cycle to fail validation: %+v %v", out, err)
	}
	draftCycle := &model.Definition{
		DatasetKey: ds.Key, Mode: "detail",
		Columns: []model.ColumnConfig{
			{Kind: "field", Field: "amount", Key: "amount"},
			{Kind: "formula", Key: "a", Formula: "b + 1"},
			{Kind: "formula", Key: "b", Formula: "a + 1"},
		},
	}
	if out, err := svc.ValidateFormula(ctx, FormulaInput{Draft: draftCycle, Key: "a", Expression: "b + 1", Layer: "row"}); err != nil || out.Valid {
		t.Fatalf("expected mutual cycle to fail validation: %+v %v", out, err)
	}
	draftSummary := &model.Definition{
		DatasetKey: ds.Key, Mode: "summary",
		Summary: model.SummaryConfig{
			GroupBy: []string{"region"},
			Metrics: []aula.ReportMetricSpec{{Alias: "total_amount", Field: "amount", Op: "sum"}},
		},
	}
	if out, err := svc.ValidateFormula(ctx, FormulaInput{Draft: draftSummary, Key: "s", Expression: "region", Layer: "summary"}); err != nil || out.Valid {
		t.Fatalf("summary layer should not allow GroupBy variable: %+v %v", out, err)
	}

	// 4. Editing Refresh sets LastScheduledAt baseline to now (no immediate dispatchDue).
	schedDef := priv.Definition
	schedDef.Visibility = "all"
	schedDef.Refresh = model.RefreshConfig{Mode: "scheduled", CronExpr: "0 3 * * *"}
	updated, err := svc.Save(ctx, priv.ID, schedDef)
	if err != nil {
		t.Fatal(err)
	}
	if updated.LastScheduledAt == nil {
		t.Fatal("expected LastScheduledAt baseline when switching to scheduled mode")
	}

	// 5. Manual Snapshot refreshes previously materialized reader partitions too.
	reader := adminContext(9, 2, ds.Permission)
	if _, err = svc.Query(reader, QueryInput{ReportID: updated.ID}); err != nil {
		t.Fatal(err)
	}
	before := calls
	if _, err = svc.Snapshot(ctx, updated.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	if calls != before+2 {
		t.Fatalf("expected manual snapshot to refresh owner + reader partitions (2 calls), got %d", calls-before)
	}

	// 6. Formula time.Time comparison.
	ts := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	prog, err := formula.Compile([]formula.Spec{{Key: "same", Expression: "t1 == t2"}, {Key: "later", Expression: "t3 > t1"}}, []string{"t1", "t2", "t3"})
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]any{"t1": ts, "t2": ts, "t3": ts.Add(time.Hour)}
	if err = prog.Eval(env); err != nil {
		t.Fatal(err)
	}
	if env["same"] != true || env["later"] != true {
		t.Fatalf("unexpected time comparison results: %+v", env)
	}
}
