package event

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestCollectionEcosystem(t *testing.T) {
	root := t.TempDir()
	ctx := auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": 1, "permissions": []string{"data.entry.list", "data.entry.edit"}}})
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "eco.sqlite")})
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
	if err := kit.Menus().Add(menu.Dir("example", "Example")); err != nil {
		t.Fatal(err)
	}
	if err := kit.DeclareDataScope("data.entry", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.SetDataScopeResolver(func(context.Context, string) (aula.DataScopeGrant, error) {
		return aula.DataScopeGrant{ActorID: 1, DepartmentID: 5, Read: aula.ScopeDepartment, Write: aula.ScopeNone}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := registerCollections(kit, cmsservice.New(kit)); err != nil {
		t.Fatal(err)
	}
	def := model.CollectionInput{Slug: "lead-form", Name: "Leads", Kind: "collection", Enabled: new(true), ReportEnabled: new(true), MentionEnabled: new(true), Publish: model.PublishConfig{Enabled: true, MenuParent: "example"}, Access: model.AccessConfig{DataScopeEnabled: true}, Fields: model.Fields{
		{Key: "amount", Label: "Amount", Type: "money", Filterable: true},
		{Key: "channel", Label: "Channel", Type: "select", Dictionary: "channels", Filterable: true},
		{Key: "company", Label: "Company", Type: "relation", Filterable: true},
		{Key: "active", Label: "Active", Type: "boolean", Filterable: true},
		{Key: "when", Label: "When", Type: "datetime", Filterable: true},
	}}
	col, err := db.Use[model.Collection]().Create(ctx, &model.Collection{CollectionInput: def})
	if err != nil {
		t.Fatal(err)
	}
	catalog := func(context context.Context) []aula.ReportDataset {
		t.Helper()
		items, err := kit.CollectReportDatasets(context)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	datasets := catalog(ctx)
	if len(datasets) != 1 || datasets[0].Key != "data.lead-form" || datasets[0].DataScopeResource != "data.entry" || datasets[0].Revision == "" {
		t.Fatalf("metadata: %+v", datasets)
	}
	datasetsBefore := datasets[0].Revision
	when := core.Now().UTC().Format(time.RFC3339Nano)
	var records []*model.Entry
	for i := range 235 {
		department := uint64(5)
		if i >= 230 {
			department = 6
		}
		status := "published"
		if i >= 225 {
			status = "draft"
		}
		channel := "web"
		if i%2 == 0 {
			channel = "referral"
		}
		records = append(records, &model.Entry{CollectionID: col.ID, CollectionSlug: col.Slug, DepartmentID: department, Title: fmt.Sprint(i), Status: status, Data: model.Document{"amount": 2.5, "channel": channel, "company": 55, "active": true, "when": when}})
	}
	if _, err := db.Use[model.Entry]().CreateMany(ctx, records); err != nil {
		t.Fatal(err)
	}
	otherDef := def
	otherDef.Slug = "hidden"
	otherDef.Kind = "form"
	otherDef.ReportEnabled = new(false)
	otherDef.MentionEnabled = new(false)
	otherDef.Publish.Enabled = false
	other, err := db.Use[model.Collection]().Create(ctx, &model.Collection{CollectionInput: otherDef})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.Entry]().Create(ctx, &model.Entry{CollectionID: other.ID, CollectionSlug: other.Slug, DepartmentID: 5, Status: "published", Data: model.Document{"amount": 999, "channel": "foreign", "company": 55, "active": true, "when": when}}); err != nil {
		t.Fatal(err)
	}
	q := aula.ReportQuery{DatasetKey: "data.lead-form", Mode: "summary", TimeBucket: "day", GroupBy: []string{"when", "channel"}, Filters: []aula.ReportFilter{{Field: "channel", Operator: "eq", Value: "referral"}, {Field: "channel", Operator: "eq", Value: "web"}}, FilterMode: "or", AndFilters: []aula.ReportFilter{{Field: "status", Operator: "eq", Value: "published"}, {Field: "when", Operator: "relative_date", Value: "today"}, {Field: "company", Operator: "eq", Value: 55}, {Field: "active", Operator: "eq", Value: true}}, Metrics: []aula.ReportMetricSpec{{Alias: "count", Field: "*", Op: "count"}, {Alias: "amount", Field: "amount", Op: "sum"}}, WithTotals: true, PageSize: 1, Sort: []string{"-count"}}
	got, err := aula.Request(ctx, kit, aula.RequestOf[aula.ReportQuery, *aula.ReportResult](aula.ReportQueryEventPrefix+q.DatasetKey), q)
	if err != nil || got.Total != 2 || len(got.Rows) != 1 || fmt.Sprint(got.Totals["count"]) != "225" || fmt.Sprint(got.Totals["amount"]) != "562.5" || got.Rows[0]["channel"] != "referral" {
		t.Fatalf("full scoped aggregation: %+v, %v", got, err)
	}
	detail, err := kit.QueryReportDataset(ctx, aula.ReportQuery{DatasetKey: q.DatasetKey, Fields: []string{"company", "active"}, PageSize: 5, Page: 46})
	if err != nil || detail.Total != 230 || len(detail.Rows) != 5 || detail.Rows[0]["active"] != true || fmt.Sprint(detail.Rows[0]["company"]) != "55" {
		t.Fatalf("detail: %+v, %v", detail, err)
	}
	// A field converted from text to money/date/boolean may have old,
	// incompatible values until that entry is edited.
	legacy, err := db.Use[model.Entry]().Create(ctx, &model.Entry{CollectionID: col.ID, CollectionSlug: col.Slug, DepartmentID: 5, Status: "draft", Title: "legacy", Data: model.Document{"amount": "unavailable", "active": "unknown", "when": "not a date", "company": "not an ID"}})
	if err != nil {
		t.Fatal(err)
	}
	old, err := kit.QueryReportDataset(ctx, aula.ReportQuery{DatasetKey: q.DatasetKey, Fields: []string{"amount", "when", "company", "active"}, Filters: []aula.ReportFilter{{Field: "id", Operator: "eq", Value: legacy.ID}}})
	if err != nil || len(old.Rows) != 1 {
		t.Fatalf("old data: %+v, %v", old, err)
	}
	for k, v := range old.Rows[0] {
		if v != nil {
			t.Fatalf("invalid old value for %s: %v", k, v)
		}
	}
	mentions, err := kit.CollectAssistantMentions(ctx, func(p string) bool { return p == "data.entry.list" })
	if err != nil || len(mentions) != 1 || mentions[0].Source.Resource != "data/lead-form/entries" || mentions[0].Source.SearchField != "keyword" {
		t.Fatalf("mentions: %+v, %v", mentions, err)
	}
	manifest, err := kit.ManifestContext(ctx, aula.FrontendConfig{}, nil, func(p string) bool { return kit.ReportAllowed(ctx, p) })
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(manifest)
	for _, want := range []string{"/api/admin/data/specs/lead-form/list.json", "/data/entries/hidden", "data.published.lead-form.edit", "Example"} {
		if !bytes.Contains(raw, []byte(want)) {
			t.Fatalf("manifest lacks %s: %s", want, raw)
		}
	}
	if bytes.Contains(raw, []byte("/data/v/hidden")) {
		t.Fatal("unpublished form visible as published page")
	}
	if bytes.Contains(raw, []byte("cms.published.lead-form.create")) {
		t.Fatal("create route exposed without permission")
	}
	denied := auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": 2}})
	if len(catalog(denied)) != 0 {
		t.Fatal("dataset disclosed to another role")
	}
	if _, err := kit.QueryReportDataset(denied, q); err == nil {
		t.Fatal("unauthorized report query")
	}
	if _, err := db.Use[model.Collection]().Where("ID", col.ID).Update(ctx, map[string]any{"Slug": "renamed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := kit.QueryReportDataset(ctx, q); err == nil {
		t.Fatal("old dataset name still resolves")
	}
	if ds := catalog(ctx); len(ds) != 1 || ds[0].Key != "data.renamed" || ds[0].Revision == datasetsBefore {
		t.Fatal(ds)
	}
	if _, err := db.Use[model.Collection]().Where("ID", col.ID).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.Collection]().Create(ctx, &model.Collection{CollectionInput: def}); err != nil {
		t.Fatal(err)
	}
	if ds := catalog(ctx); len(ds) != 1 || ds[0].Revision == datasetsBefore {
		t.Fatalf("re-created dataset reused original revision: %+v", ds)
	}
}
