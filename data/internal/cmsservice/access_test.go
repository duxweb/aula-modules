package cmsservice

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/spec"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func roleActor(id, role uint64, super bool) context.Context {
	return auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": id, "role_id": role, "department_id": uint64(10), "superuser": super, "permissions": []string{"*"}}})
}

func TestModelRoleMatrix(t *testing.T) {
	s := contentService(t)
	admin := roleActor(1, 0, true)
	author := roleActor(5, 2, false)
	guest := roleActor(6, 3, false)
	reader := roleActor(7, 4, false)
	col, err := s.SaveCollection(admin, 0, model.CollectionInput{Name: "Posts", Slug: "posts",
		Fields: model.Fields{
			{Key: "title", Label: "Title", Type: "text", Required: true},
			{Key: "rank", Label: "Rank", Type: "number", Required: true, Roles: []model.FieldRole{{RoleID: 2, Mode: model.FieldReadonly}}},
			{Key: "secret", Label: "Secret", Type: "text", Roles: []model.FieldRole{{RoleID: 2, Mode: model.FieldHidden}}},
		},
		ListConfig: model.ListConfig{ShowExport: true, RowActions: []string{"edit", "copy", "delete"}, BulkActions: []string{"delete", "archived"}},
		Access: model.AccessConfig{Roles: []model.RoleAccess{
			{RoleID: 2, Actions: []string{"create", "edit"}, Scope: model.ScopeSelf},
			{RoleID: 4, Actions: []string{"list"}, Scope: model.ScopePublished},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Validation lists the role that may act on rows.
	if !slices.Contains(col.Access.Roles[0].Actions, "list") {
		t.Fatalf("list is implied: %+v", col.Access.Roles[0])
	}
	adminRow, err := s.SaveEntry(admin, "posts", 0, EntryInput{Status: "published", Data: map[string]any{"title": "By admin", "rank": 9, "secret": "x"}})
	if err != nil {
		t.Fatal(err)
	}

	// The author creates a draft; the restricted fields it posts are ignored.
	own, err := s.SaveEntry(author, "posts", 0, EntryInput{Data: map[string]any{"title": "Mine", "rank": 3, "secret": "leak"}})
	if err != nil {
		t.Fatal(err)
	}
	if own.Status != "draft" || own.Data["rank"] != nil || own.Data["secret"] != nil {
		t.Fatalf("author entry %+v", own)
	}
	list, err := s.Entries(author, "posts", EntryQuery{})
	if err != nil || list.Total != 1 || list.Items[0].ID != own.ID {
		t.Fatalf("author sees only own rows: %+v %v", list, err)
	}
	if _, err := s.Entry(author, "posts", adminRow.ID); err == nil {
		t.Fatal("another owner's entry must be out of scope")
	}
	if _, err := s.SaveEntry(author, "posts", own.ID, EntryInput{Status: "published"}); err == nil {
		t.Fatal("publishing needs the publish grant")
	}
	if err := s.DeleteEntry(author, "posts", own.ID); err == nil {
		t.Fatal("deleting needs the delete grant")
	}

	// The admin fills the readonly field; the author's later edit keeps it.
	if _, err := s.SaveEntry(admin, "posts", own.ID, EntryInput{Data: map[string]any{"rank": 4, "secret": "s"}}); err != nil {
		t.Fatal(err)
	}
	edited, err := s.SaveEntry(author, "posts", own.ID, EntryInput{Data: map[string]any{"title": "Mine 2", "rank": 99}})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Data["title"] != "Mine 2" || edited.Data["secret"] != nil {
		t.Fatalf("author view %+v", edited.Data)
	}
	stored, _ := s.Entry(admin, "posts", own.ID)
	if stored.Data["rank"] != float64(4) || stored.Data["secret"] != "s" {
		t.Fatalf("restricted values must stay: %+v", stored.Data)
	}

	// A role outside the matrix has no access; a published-only role reads published rows.
	if _, err := s.Entries(guest, "posts", EntryQuery{}); err == nil {
		t.Fatal("unlisted role must be refused")
	}
	if list, err := s.Entries(reader, "posts", EntryQuery{}); err != nil || list.Total != 1 || list.Items[0].ID != adminRow.ID {
		t.Fatalf("reader %+v %v", list, err)
	}

	// Specs follow the same grants: an editor may archive in bulk but not delete.
	viewer := s.SpecViewer(author, col, nil)
	listSpec, _ := json.Marshal(spec.CompileListSpec(*col, viewer))
	text := string(listSpec)
	if !strings.Contains(text, `"rowActions":["edit","copy"]`) || strings.Contains(text, `"export"`) || strings.Contains(text, `"field":"secret"`) || !strings.Contains(text, `"bulkActions":[{"label":"archived","value":"archived"}]`) {
		t.Fatalf("author list spec %s", text)
	}
	adminSpec, _ := json.Marshal(spec.CompileListSpec(*col, s.SpecViewer(admin, col, nil)))
	if !strings.Contains(string(adminSpec), `"bulkActions"`) || !strings.Contains(string(adminSpec), "entries/batch") {
		t.Fatalf("admin list spec %s", adminSpec)
	}
	form, _ := json.Marshal(spec.CompileFormSpec(*col, spec.FormSpecOptions{Mode: "admin_create", Viewer: viewer}))
	if strings.Contains(string(form), `"name":"secret"`) || !strings.Contains(string(form), `"readonly":true`) {
		t.Fatalf("author form %s", form)
	}
	if !strings.Contains(text, "entries/copy") {
		t.Fatalf("copy row action %s", text)
	}

	// A copy is a new draft; the author's restricted fields stay empty in it.
	copied, err := s.CopyEntry(admin, "posts", adminRow.ID)
	if err != nil || copied.ID == adminRow.ID || copied.Status != "draft" || copied.Data["title"] != "By admin" || copied.Data["secret"] != "x" {
		t.Fatalf("admin copy %+v %v", copied, err)
	}
	authorCopy, err := s.CopyEntry(author, "posts", own.ID)
	if err != nil || authorCopy.Status != "draft" || authorCopy.Data["title"] != "Mine 2" || authorCopy.Data["rank"] != nil || authorCopy.Data["secret"] != nil {
		t.Fatalf("author copy %+v %v", authorCopy, err)
	}
	if _, err := s.CopyEntry(author, "posts", adminRow.ID); err == nil {
		t.Fatal("an entry outside the scope cannot be copied")
	}

	// Bulk actions run each entry through its own checks.
	if _, err := s.BatchEntries(author, "posts", BatchInput{Action: "delete", Selected: []any{own.ID}}); err == nil {
		t.Fatal("bulk delete needs the delete grant")
	}
	if _, err := s.BatchEntries(admin, "posts", BatchInput{Action: "published", Selected: []any{own.ID}}); err == nil {
		t.Fatal("only configured bulk actions run")
	}
	// One entry outside the author's scope refuses the selection before any change.
	if _, err := s.BatchEntries(author, "posts", BatchInput{Action: "archived", Selected: []any{own.ID, adminRow.ID}}); err == nil {
		t.Fatal("an entry outside the scope must refuse the batch")
	}
	if row, _ := s.Entry(admin, "posts", own.ID); row.Status != "draft" {
		t.Fatalf("a refused batch changed %+v", row)
	}
	n, err := s.BatchEntries(admin, "posts", BatchInput{Action: "archived", Selected: []any{float64(own.ID), adminRow.ID}})
	if err != nil || n != 2 {
		t.Fatalf("bulk archive %d %v", n, err)
	}
	if n, err = s.BatchEntries(admin, "posts", BatchInput{Action: "delete", Selected: []any{own.ID, float64(own.ID)}}); err != nil || n != 1 {
		t.Fatalf("bulk delete of a repeated ID %d %v", n, err)
	}

	// Reports drop hidden fields and separate cached results per role, and per
	// owner when the role only sees its own rows.
	ds, ok := s.viewerDataset(author, col)
	if !ok || ds.ViewerKey != "role:2:owner:5" || slices.ContainsFunc(ds.Fields, func(f aula.ReportField) bool { return f.Name == "secret" }) {
		t.Fatalf("author dataset %+v", ds)
	}
	if other, _ := s.viewerDataset(roleActor(8, 2, false), col); other.ViewerKey == ds.ViewerKey {
		t.Fatalf("owners of one role must not share cached rows: %q", other.ViewerKey)
	}
	if ds, _ := s.viewerDataset(reader, col); ds.ViewerKey != "role:4" {
		t.Fatalf("published-only rows are the same for the role: %q", ds.ViewerKey)
	}
	if _, ok := s.viewerDataset(guest, col); ok {
		t.Fatal("unlisted role must not see the dataset")
	}
}

func TestModelHiddenFieldsStayHidden(t *testing.T) {
	s := contentService(t)
	admin := roleActor(1, 0, true)
	clerk := roleActor(5, 2, false)
	hidden := []model.FieldRole{{RoleID: 2, Mode: model.FieldHidden}}
	_, err := s.SaveCollection(admin, 0, model.CollectionInput{Name: "Staff", Slug: "staff", TitleField: "name",
		Fields: model.Fields{
			{Key: "name", Label: "Name", Type: "text", Indexed: true, Roles: hidden},
			{Key: "salary", Label: "Salary", Type: "number", Indexed: true, Roles: hidden},
			{Key: "team", Label: "Team", Type: "text", Indexed: true},
		},
		ListConfig: model.ListConfig{SearchFields: []string{"name", "team"}, DefaultSort: "-salary",
			Views: []model.View{{Key: "rich", Label: "Rich", Filters: map[string]any{"salary": 5000}}, {Key: "ops", Label: "Ops", Filters: map[string]any{"team": "ops"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []map[string]any{{"name": "Alice", "salary": 100, "team": "ops"}, {"name": "Bob", "salary": 5000, "team": "dev"}} {
		if _, err := s.SaveEntry(admin, "staff", 0, EntryInput{Status: "published", Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := s.Entries(admin, "staff", EntryQuery{Filters: map[string]any{"salary[gte]": 1000}}); err != nil || list.Total != 1 {
		t.Fatalf("admin filter %+v %v", list, err)
	}

	// The title is derived from the hidden name, so it is hidden too.
	list, err := s.Entries(clerk, "staff", EntryQuery{})
	if err != nil || list.Total != 2 {
		t.Fatalf("clerk list %+v %v", list, err)
	}
	for _, row := range list.Items {
		if row.Title != "" || row.Data["name"] != nil || row.Data["salary"] != nil {
			t.Fatalf("clerk row %+v", row)
		}
	}
	rows, _, err := s.AdminList(clerk, "staff", EntryQuery{})
	if err != nil || rows[0]["title"] != "" {
		t.Fatalf("clerk admin rows %+v %v", rows, err)
	}

	// Hidden values cannot be probed through filters, sorts or the keyword.
	for name, q := range map[string]EntryQuery{
		"filter": {Filters: map[string]any{"salary[gte]": 1000}},
		"title":  {Filters: map[string]any{"title": "Bob"}},
		"sort":   {Sort: "-salary"},
	} {
		if _, err := s.Entries(clerk, "staff", q); err == nil {
			t.Fatalf("%s on a hidden field must be refused", name)
		}
	}
	if list, err := s.Entries(clerk, "staff", EntryQuery{Keyword: "Alice"}); err != nil || list.Total != 0 {
		t.Fatalf("keyword matched a hidden field %+v %v", list, err)
	}
	if list, err := s.Entries(clerk, "staff", EntryQuery{Keyword: "dev"}); err != nil || list.Total != 1 {
		t.Fatalf("keyword on a visible field %+v %v", list, err)
	}

	// The model's default sort and views over hidden fields are dropped for the
	// clerk instead of breaking its list.
	col, _ := enabledCollection(admin, s.Kit.DB(), "staff", false)
	listSpec, _ := json.Marshal(spec.CompileListSpec(*col, s.SpecViewer(clerk, col, nil)))
	if text := string(listSpec); strings.Contains(text, `"rich"`) || !strings.Contains(text, `"ops"`) || strings.Contains(text, `"sorters"`) {
		t.Fatalf("clerk list spec %s", text)
	}
	ds, _ := s.viewerDataset(clerk, col)
	if slices.ContainsFunc(ds.Fields, func(f aula.ReportField) bool { return f.Name == "title" || f.Name == "salary" }) {
		t.Fatalf("clerk dataset %+v", ds.Fields)
	}
}

func TestModelRoleValidation(t *testing.T) {
	base := func() model.CollectionInput {
		return model.CollectionInput{Name: "X", Slug: "x", Fields: model.Fields{{Key: "title", Label: "Title", Type: "text"}}}
	}
	for name, change := range map[string]func(*model.CollectionInput){
		"repeated role": func(d *model.CollectionInput) { d.Access.Roles = []model.RoleAccess{{RoleID: 1}, {RoleID: 1}} },
		"unknown action": func(d *model.CollectionInput) {
			d.Access.Roles = []model.RoleAccess{{RoleID: 1, Actions: []string{"fly"}}}
		},
		"unknown scope": func(d *model.CollectionInput) { d.Access.Roles = []model.RoleAccess{{RoleID: 1, Scope: "planet"}} },
		"field mode":    func(d *model.CollectionInput) { d.Fields[0].Roles = []model.FieldRole{{RoleID: 1, Mode: "maybe"}} },
		"row action":    func(d *model.CollectionInput) { d.ListConfig.RowActions = []string{"print"} },
		"bulk status":   func(d *model.CollectionInput) { d.ListConfig.BulkActions = []string{"pending"} },
	} {
		d := base()
		change(&d)
		if err := ValidateCollection(&d); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}
