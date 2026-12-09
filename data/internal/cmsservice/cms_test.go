package cmsservice

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/duxweb/aula"
	datacontract "github.com/duxweb/aula-modules/data/contract"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/route"
)

func contentActor(id uint64, perms ...string) context.Context {
	return auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": id, "department_id": id + 10, "permissions": perms}})
}
func contentService(t *testing.T) *Service {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	ctx := context.Background()
	db, e := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "data.sqlite")})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db)
	k := app.Kit()
	k.Admin().Get("/departments/{id}", func(r *route.Context) error {
		if r.Param[uint64]("id") != 7 {
			return r.Error(404, "Department not found")
		}
		return r.JSON(map[string]any{"id": 7, "label": "Engineering"})
	}).Name("system.department.show")
	if e = k.Models(model.Collection{}, model.Entry{}, model.EntryIndex{}); e != nil {
		t.Fatal(e)
	}
	if e = k.DeclareDataScope("data.entry", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); e != nil {
		t.Fatal(e)
	}
	if e = k.SetDataScopeResolver(func(ctx context.Context, _ string) (aula.DataScopeGrant, error) {
		a, e := k.ReportActor(ctx)
		return aula.DataScopeGrant{ActorID: a.ID, DepartmentID: a.ID + 10, Read: aula.ScopeSelf, Write: aula.ScopeSelf}, e
	}); e != nil {
		t.Fatal(e)
	}
	if e = k.AddQueueWorker(aula.WorkerDefinition{Name: "data", Label: "Data worker", Concurrency: 2}); e != nil {
		t.Fatal(e)
	}
	if e = k.AddQueue(aula.QueueDefinition{Name: "data", Label: "Data jobs", Workers: []string{"data"}, Retry: 3, TimeoutSec: 300}); e != nil {
		t.Fatal(e)
	}
	s := New(k)
	if e = s.RegisterJobs(); e != nil {
		t.Fatal(e)
	}
	if e = app.Sync(ctx); e != nil {
		t.Fatal(e)
	}
	if e = app.Freeze(ctx); e != nil {
		t.Fatal(e)
	}
	return s
}
func requireField(t *testing.T, e error, key string) {
	t.Helper()
	var v *aula.FieldError
	if !errors.As(e, &v) || v.Fields[key] == "" {
		t.Fatalf("expected field %s, got %v", key, e)
	}
}
func TestUniqueIndexesScopedQueriesAndRebuild(t *testing.T) {
	s := contentService(t)
	first := contentActor(1, "*")
	other := contentActor(2, "*")
	d := model.CollectionInput{Name: "Leads", Slug: "leads", Access: model.AccessConfig{DataScopeEnabled: true}, Fields: model.Fields{{Key: "name", Label: "Name", Type: "text", Required: true}, {Key: "phone", Label: "Phone", Type: "text", Unique: true, Validation: model.Validation{Format: "phone"}}, {Key: "amount", Label: "Amount", Type: "money", Indexed: true}, {Key: "source", Label: "Source", Type: "text"}}}
	col, e := s.SaveCollection(first, 0, d)
	if e != nil {
		t.Fatal(e)
	}
	entry := func(ctx context.Context, name, phone string, n float64) *model.Entry {
		t.Helper()
		r, e := s.SaveEntry(ctx, d.Slug, 0, EntryInput{Data: map[string]any{"name": name, "phone": phone, "amount": n, "source": "expo"}})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	a := entry(first, "Alpha", "101001", 3)
	b := entry(first, "Beta", "101002", 7.5)
	third := entry(other, "Hidden", "101003", 100)
	if a.DepartmentID != 11 || a.OwnerID != 1 {
		t.Fatal(a)
	}
	_, e = s.SaveEntry(first, d.Slug, b.ID, EntryInput{Data: map[string]any{"phone": "101001", "name": "Changed"}})
	requireField(t, e, "phone")
	row, e := s.Entry(first, d.Slug, b.ID)
	if e != nil || row.Title != "Beta" {
		t.Fatalf("rolled back write: %+v %v", row, e)
	}
	list, e := s.Entries(first, d.Slug, EntryQuery{Sort: "-amount", Filters: map[string]any{"amount[gte]": "3"}})
	if e != nil || list.Total != 2 || len(list.Items) != 2 || list.Items[0].ID != b.ID {
		t.Fatalf("scoped indexed sort: %#v %v", list, e)
	}
	if _, e = s.SaveEntry(first, d.Slug, third.ID, EntryInput{}); e == nil {
		t.Fatal("updated another owner's record")
	}
	if e = s.DeleteEntry(first, d.Slug, third.ID); e == nil {
		t.Fatal("deleted another owner's record")
	}
	if _, e = s.SaveEntry(contentActor(1, "data.entry.list"), d.Slug, 0, EntryInput{}); e == nil {
		t.Fatal("created entry without permission")
	}
	d.Fields[3].Indexed = true
	d.ListConfig.SearchFields = []string{"source"}
	c, e := s.SaveCollection(first, col.ID, d)
	if e != nil {
		t.Fatal(e)
	}
	if !c.IndexPending {
		t.Fatal("missing reindex flag")
	}
	if _, e = s.Entries(first, d.Slug, EntryQuery{Filters: map[string]any{"source": "expo"}}); e == nil {
		t.Fatal("partially built results available")
	}
	if e = s.Reindex(context.Background(), c.ID); e != nil {
		t.Fatal(e)
	}
	list, e = s.Entries(first, d.Slug, EntryQuery{Keyword: "expo", Filters: map[string]any{"source": "expo"}})
	if e != nil || list.Total != 2 {
		t.Fatalf("historical projection: %+v %v", list, e)
	}
	d.Fields[3].Unique = true
	_, e = s.SaveCollection(first, col.ID, d)
	requireField(t, e, "source")
	c, e = s.Collection(first, col.ID)
	if e != nil || c.Fields[3].Unique {
		t.Fatal("failed uniqueness change committed")
	}
	if e = s.DeleteEntry(first, d.Slug, a.ID); e != nil {
		t.Fatal(e)
	}
	entry(first, "Reused", "101001", 4)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := s.SaveEntry(first, d.Slug, 0, EntryInput{Data: map[string]any{"phone": "222222", "name": fmt.Sprint(i)}})
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	winners := 0
	for e := range errs {
		if e == nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("concurrent writers committed %d copies", winners)
	}
}
func TestPublicFieldValidationAndSingleton(t *testing.T) {
	s := contentService(t)
	ctx := contentActor(2, "*")
	bg := context.Background()
	d := model.CollectionInput{Name: "RSVP", Slug: "rsvp", Kind: "form", Access: model.AccessConfig{PublicSubmit: true}, Fields: model.Fields{{Key: "email", Type: "text", Label: "Email", Required: true, Validation: model.Validation{Format: "email"}, Public: true}, {Key: "private", Type: "text", Label: "Note"}, {Key: "people", Type: "repeater", Label: "Attendees", Public: true, Subfields: []model.FieldSchema{{Key: "name", Type: "text", Label: "Name", Public: true, Required: true}, {Key: "memo", Type: "text", Label: "Internal"}}}, {Key: "mode", Label: "Mode", Type: "select", Public: true, Options: []model.Option{{Label: "Yes", Value: "yes"}, {Label: "No", Value: "no"}}}, {Key: "phone", Type: "text", Label: "Phone", Public: true, Required: true, VisibleWhen: &model.Condition{Field: "mode", Op: "eq", Value: "yes"}}}}
	if _, e := s.SaveCollection(ctx, 0, d); e != nil {
		t.Fatal(e)
	}
	s.Kit.Events().On(datacontract.CMSValidateEventPrefix+"rsvp", func(_ context.Context, e *event.EventOf[*datacontract.CMSValidation]) error {
		if e.Payload.Title == "blocked@example.org" {
			e.Payload.Errors = append(e.Payload.Errors, datacontract.CMSFieldError{Path: "email", Message: "blocked"})
		}
		return nil
	}, event.Isolate(false))
	_, e := s.Submit(bg, d.Slug, "127.0.0.1", map[string]any{"email": "not-mail", "mode": "yes"})
	requireField(t, e, "email")
	requireField(t, e, "phone")
	_, e = s.Submit(bg, d.Slug, "127.0.0.1", map[string]any{"email": "blocked@example.org"})
	requireField(t, e, "email")
	row, e := s.Submit(bg, d.Slug, "127.0.0.1", map[string]any{"email": "ok@example.org", "private": "secret", "mode": "no", "phone": "hidden", "people": []any{map[string]any{"name": "Guest", "memo": "secret"}}})
	if e != nil {
		t.Fatal(e)
	}
	if row.Status != "pending" || row.OwnerID != 0 || row.Data["private"] != nil || row.Data["phone"] != nil || row.SubmittedIP != "" {
		t.Fatal(row)
	}
	stored, e := s.Entry(ctx, d.Slug, row.ID)
	if e != nil || stored.SubmittedIP != "127.0.0.1" || stored.Data["people"].([]any)[0].(map[string]any)["memo"] != nil {
		t.Fatal(stored, e)
	}
	if _, e = s.PublicEntry(bg, d.Slug, row.ID); e == nil {
		t.Fatal("read closed form")
	}
	single := model.CollectionInput{Name: "Page", Slug: "page", Kind: "singleton", Fields: model.Fields{{Key: "heading", Label: "Heading", Type: "text", Public: true}, {Key: "internal", Label: "Private title", Type: "text"}}, TitleField: "internal", Access: model.AccessConfig{PublicRead: true}}
	if _, e = s.SaveCollection(ctx, 0, single); e != nil {
		t.Fatal(e)
	}
	a, e := s.SaveSingleton(ctx, "page", EntryInput{Data: map[string]any{"heading": "visible", "internal": "secret"}})
	if e != nil {
		t.Fatal(e)
	}
	b, e := s.SaveSingleton(ctx, "page", EntryInput{Data: map[string]any{"heading": "updated"}})
	if e != nil || a.ID != b.ID {
		t.Fatal(b, e)
	}
	listed, e := s.PublicEntries(bg, "page", EntryQuery{})
	if e != nil || listed.Total != 1 || listed.Items[0].Title != "" || listed.Items[0].Data["internal"] != nil {
		t.Fatal(listed, e)
	}
	for _, criteria := range []EntryQuery{{Filters: map[string]any{"title": "secret"}}, {Keyword: "secret"}} {
		l, e := s.PublicEntries(bg, "page", criteria)
		if e == nil && l.Total != 0 {
			t.Fatal("public filter inferred private title", l)
		}
	}
	col, e := s.CollectionBySlug(ctx, "page", "data.entry.list")
	if e != nil {
		t.Fatal(e)
	}
	single.TitleField = "heading"
	col, e = s.SaveCollection(ctx, col.ID, single)
	if e != nil || !col.IndexPending {
		t.Fatal(col, e)
	}
	for _, q := range []EntryQuery{{Keyword: "secret"}, {Filters: map[string]any{"title": "secret"}}, {Sort: "title"}} {
		_, e := s.PublicEntries(bg, "page", q)
		var status *aula.HTTPError
		if !errors.As(e, &status) || status.Status != 409 {
			t.Fatalf("stale indexed title returned: %+v %v", q, e)
		}
	}
	if e = s.Reindex(ctx, col.ID); e != nil {
		t.Fatal(e)
	}
	res, e := s.PublicEntries(bg, "page", EntryQuery{Keyword: "updated"})
	if e != nil || res.Total != 1 {
		t.Fatal(res, e)
	}
	if _, e = s.SaveEntry(ctx, "page", 0, EntryInput{}); e == nil {
		t.Fatal("created a second singleton")
	}
}
func TestSchemaValidationRejectsUnsafeConditions(t *testing.T) {
	base := model.CollectionInput{Name: "Page", Slug: "page", Fields: model.Fields{{Key: "name", Type: "text", Label: "Name"}, {Key: "show", Type: "boolean", Label: "Show"}}}
	for _, slug := range []string{"Bad Key", "collections", "specs"} {
		d := base
		d.Slug = slug
		requireField(t, ValidateCollection(&d), "slug")
	}
	d := base
	d.Fields = slices.Clone(d.Fields)
	d.Fields[0].VisibleWhen = &model.Condition{Field: "show", Op: "truthy"}
	d.Fields[1].VisibleWhen = &model.Condition{Field: "name", Op: "truthy"}
	requireField(t, ValidateCollection(&d), "fields.visible_when")
}

func TestDictionaryAndResourceRelation(t *testing.T) {
	s := contentService(t)
	admin := contentActor(1, "*")
	if err := s.Kit.Dictionaries().Register(aula.DictionaryDefinition{Code: "leads.channel", Entries: []aula.DictionaryEntry{{Value: "referral"}, {Value: "legacy", Disabled: true}}}); err != nil {
		t.Fatal(err)
	}
	col := model.CollectionInput{Slug: "contacts", Name: "Contacts", Fields: model.Fields{
		{Key: "dept", Label: "Department", Type: "relation", Relation: &model.Relation{Resource: "departments"}},
		{Key: "channel", Label: "Channel", Type: "select", Dictionary: "leads.channel"},
	}}
	if _, err := s.SaveCollection(admin, 0, col); err != nil {
		t.Fatal(err)
	}
	input := EntryInput{Data: map[string]any{"dept": 7, "channel": "referral"}}
	row, e := s.SaveEntry(admin, col.Slug, 0, input)
	if e != nil || fmt.Sprint(row.Data["dept"]) != "7" {
		t.Fatal(row, e)
	}
	_, e = s.SaveEntry(contentActor(9, "data.entry.create"), col.Slug, 0, input)
	requireField(t, e, "dept")
	input.Data["dept"] = 8
	input.Data["channel"] = "legacy"
	_, e = s.SaveEntry(admin, col.Slug, 0, input)
	requireField(t, e, "dept")
	requireField(t, e, "channel")
}

func TestEditingRecordAfterSchemaChange(t *testing.T) {
	s := contentService(t)
	ctx := contentActor(1, "*")
	d := model.CollectionInput{Name: "Leads", Slug: "leads-evolution", TitleField: "name", Fields: model.Fields{{Key: "name", Label: "Name", Type: "text"}, {Key: "obsolete", Label: "Removed", Type: "text"}, {Key: "weight", Label: "Weight", Type: "text"}}}
	c, e := s.SaveCollection(ctx, 0, d)
	if e != nil {
		t.Fatal(e)
	}
	old := map[string]any{"name": "Before", "obsolete": "old value", "weight": "unknown"}
	row, e := s.SaveEntry(ctx, c.Slug, 0, EntryInput{Data: old})
	if e != nil {
		t.Fatal(e)
	}
	d.Fields = model.Fields{d.Fields[0], {Key: "weight", Label: "Weight", Type: "number"}}
	if _, e = s.SaveCollection(ctx, c.ID, d); e != nil {
		t.Fatal(e)
	}
	shown, e := s.Entry(ctx, c.Slug, row.ID)
	if e != nil || len(shown.Data) != 1 || shown.Data["name"] != "Before" {
		t.Fatal(shown, e)
	}
	old["name"] = "After"
	saved, e := s.SaveEntry(ctx, c.Slug, row.ID, EntryInput{Data: old})
	if e != nil || len(saved.Data) != 1 || saved.Title != "After" {
		t.Fatal(saved, e)
	}
}
