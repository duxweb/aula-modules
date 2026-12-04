package reportservice

import (
	"context"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
)

func TestJoinedReportScopes(t *testing.T) {
	ctx := adminContext(7, 2, "*")
	app := aula.New()
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	kit := app.Kit()
	if err := kit.DeclareDataScope("test.people", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.SetDataScopeResolver(func(ctx context.Context, _ string) (aula.DataScopeGrant, error) {
		a, e := kit.ReportActor(ctx)
		return aula.DataScopeGrant{ActorID: a.ID, DepartmentID: 3, Read: aula.ScopeDepartment, Write: aula.ScopeNone}, e
	}); err != nil {
		t.Fatal(err)
	}
	none := func(context.Context, aula.ReportQuery) (*aula.ReportResult, error) { return &aula.ReportResult{}, nil }
	people := aula.ReportDataset{Key: "test.people", DataScopeResource: "test.people", Fields: []aula.ReportField{
		aula.ReportDimension("id", "", "ID", "number"), aula.ReportDimension("team", "", "Team", "string"),
	}}
	tasks := aula.ReportDataset{Key: "test.tasks", Fields: []aula.ReportField{aula.ReportDimension("owner", "", "Owner", "number")},
		Relations: []aula.ReportRelation{{Key: "owner", Field: "owner", Target: "test.people"}}}
	for _, ds := range []aula.ReportDataset{people, tasks} {
		if err := kit.AddReportDataset(ds, none); err != nil {
			t.Fatal(err)
		}
	}
	svc := New(kit)
	plain, err := svc.ScopeKey(ctx, "test.tasks")
	if err != nil {
		t.Fatal(err)
	}
	joined, err := svc.ScopeKey(ctx, "test.tasks", "owner")
	if err != nil {
		t.Fatal(err)
	}
	// The joined target is department-scoped, so its snapshots must not be shared.
	if plain != "all" || joined == plain {
		t.Fatalf("scope keys plain=%q joined=%q", plain, joined)
	}
	d := &model.Report{Definition: model.Definition{Name: "Tasks", Slug: "tasks", DatasetKey: "test.tasks", Joins: model.Names{"owner"},
		Columns: model.Columns{{Key: "owner__team", Field: "owner__team"}}}}
	normalize(&d.Definition)
	ds, err := svc.dataset(ctx, d.DatasetKey, d.Joins)
	if err != nil {
		t.Fatal(err)
	}
	p, err := compileDefinition(d, ds)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Query.Joins) != 1 || p.Query.Fields[0] != "owner__team" {
		t.Fatalf("compiled query %+v", p.Query)
	}
	d.Joins = nil
	if _, err := svc.dataset(ctx, d.DatasetKey, d.Joins); err != nil {
		t.Fatal(err)
	}
	if _, err := compileDefinition(d, tasks); err == nil {
		t.Fatal("joined columns must require the relation")
	}
}
