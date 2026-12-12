package event

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestCollectionReportRelations(t *testing.T) {
	root := t.TempDir()
	ctx := auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": 1, "permissions": []string{"data.entry.list"}}})
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "rel.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db)
	kit := app.Kit()
	if err := kit.Models(model.Collection{}, model.Entry{}, model.EntryIndex{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := registerCollections(kit, cmsservice.New(kit)); err != nil {
		t.Fatal(err)
	}
	authors, err := db.Use[model.Collection]().Create(ctx, &model.Collection{CollectionInput: model.CollectionInput{Slug: "authors", Name: "Authors", Kind: "collection", Enabled: new(true), ReportEnabled: new(true), Fields: model.Fields{
		{Key: "name", Label: "Name", Type: "text"},
		{Key: "team", Label: "Team", Type: "select", Filterable: true, Options: []model.Option{{Label: "Red", Value: "red"}, {Label: "Blue", Value: "blue"}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	posts, err := db.Use[model.Collection]().Create(ctx, &model.Collection{CollectionInput: model.CollectionInput{Slug: "posts", Name: "Posts", Kind: "collection", Enabled: new(true), ReportEnabled: new(true), Fields: model.Fields{
		{Key: "views", Label: "Views", Type: "number"},
		{Key: "author", Label: "Author", Type: "relation", Relation: &model.Relation{Collection: "authors"}},
		{Key: "editors", Label: "Editors", Type: "relation", Multiple: true, Relation: &model.Relation{Collection: "authors"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	var people []uint64
	for _, a := range []model.Document{{"name": "Ann", "team": "red"}, {"name": "Bo", "team": "blue"}} {
		row, err := db.Use[model.Entry]().Create(ctx, &model.Entry{CollectionID: authors.ID, CollectionSlug: authors.Slug, Status: "published", Title: a["name"].(string), Data: a})
		if err != nil {
			t.Fatal(err)
		}
		people = append(people, row.ID)
	}
	for _, p := range []model.Document{{"views": 10, "author": people[0]}, {"views": 5, "author": people[0]}, {"views": 7, "author": people[1]}, {"views": 1}} {
		if _, err := db.Use[model.Entry]().Create(ctx, &model.Entry{CollectionID: posts.ID, CollectionSlug: posts.Slug, Status: "published", Data: p}); err != nil {
			t.Fatal(err)
		}
	}
	items, err := kit.CollectReportDatasets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var postSet aula.ReportDataset
	for _, ds := range items {
		if ds.Key == "data.posts" {
			postSet = ds
		}
	}
	// Multiple relations would multiply rows, so only the single one is declared.
	if len(postSet.Relations) != 1 || postSet.Relations[0].Key != "author" || postSet.Relations[0].Target != "data.authors" {
		t.Fatalf("relations %+v", postSet.Relations)
	}
	res, err := kit.QueryReportDataset(ctx, aula.ReportQuery{DatasetKey: "data.posts", Mode: "summary", Joins: []string{"author"},
		GroupBy: []string{"author__team"}, Metrics: []aula.ReportMetricSpec{{Alias: "views", Field: "views", Op: "sum"}, {Alias: "n", Field: "*", Op: "count"}}, Sort: []string{"-views"}})
	if err != nil {
		t.Fatal(err)
	}
	// The post without an author keeps its row under a NULL team.
	got := map[any]int64{}
	for _, row := range res.Rows {
		got[row["author__team"]] = row["n"].(int64)
	}
	if res.Total != 3 || got["red"] != 2 || got["blue"] != 1 || got[nil] != 1 || res.Rows[0]["author__team"] != "red" {
		t.Fatalf("grouped by joined team: %+v", res.Rows)
	}
}
