package spec

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/duxweb/aula-modules/data/internal/model"
)

func exampleCollection() model.Collection {
	return model.Collection{CollectionInput: model.CollectionInput{Slug: "leads", Name: "Leads", Kind: "form", TitleField: "name", Fields: model.Fields{
		{Key: "name", Label: "Name", Type: "text", Width: "half", Group: "Contact", Required: true, Public: true},
		{Key: "source", Label: "Source", Type: "select", Width: "half", Group: "Contact", Dictionary: "sales.sources", Public: true, Filterable: true, Options: []model.Option{{Value: "web", Label: "Web", Tone: "info"}}},
		{Key: "note", Label: "Note", Type: "textarea", VisibleWhen: &model.Condition{Field: "source", Op: "eq", Value: "web"}, Public: true},
		{Key: "city", Label: "City", Type: "text", VisibleWhen: &model.Condition{Field: "note", Op: "truthy"}, Public: true},
		{Key: "internal", Label: "Internal", Type: "text", Default: "private-data"},
		{Key: "people", Label: "People", Type: "repeater", Public: true, Subfields: []model.FieldSchema{{Key: "person", Label: "Person", Type: "text", Public: true}, {Key: "secret", Label: "Secret", Type: "number"}}},
	}, ListConfig: model.ListConfig{DefaultSort: "-created_at", PageSize: 25, ShowExport: true}}}
}
func encode(t *testing.T, v any) string {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func TestFormCompiler(t *testing.T) {
	c := exampleCollection()
	for _, tc := range []struct {
		opt      FormSpecOptions
		resource string
		id       any
	}{{FormSpecOptions{Mode: "admin_create"}, "data/leads/entries", nil}, {FormSpecOptions{Mode: "admin_edit", ID: 7}, "data/leads/entries", uint64(7)}, {FormSpecOptions{Mode: "admin_edit", Route: true}, "data/leads/entries", state("/route/params/id")}, {FormSpecOptions{Mode: "admin_edit"}, "data/leads/entries", state("/drawer/id")}, {FormSpecOptions{Mode: "public_form"}, "leads/submit", nil}, {FormSpecOptions{Mode: "singleton"}, "data/leads", "singleton"}} {
		s := CompileFormSpec(c, tc.opt)
		root := s.Elements[s.Root]
		p := root["props"].(object)
		if root["type"] != "FormPage" || p["resource"] != tc.resource || !reflect.DeepEqual(p["id"], tc.id) {
			t.Errorf("%s: %+v", tc.opt.Mode, p)
		}
		if p["id"] != nil && p["initialValues"] != nil {
			t.Error("explicit defaults hide the loaded record")
		}
	}
	private := encode(t, CompileFormSpec(c, FormSpecOptions{Mode: "preview"}))
	for _, frag := range []string{`"source":{"dictionary":"sales.sources"}`, `"type":"RepeaterRow"`, `"columns":2`, `"$and"`, `"$bindItem":"person"`, `"type":"required"`} {
		if !strings.Contains(private, frag) {
			t.Errorf("missing %s", frag)
		}
	}
	c.Fields = append(c.Fields,
		model.FieldSchema{Type: "relation", Key: "customer", Label: "Customer", Public: true, PublicOptionsResource: "customers", PublicOptionsLabel: "name", Relation: &model.Relation{Resource: "private/resource"}},
		model.FieldSchema{Type: "relation", Key: "assignee", Label: "Assignee", Public: true, Required: true, Relation: &model.Relation{Resource: "administrators"}},
	)
	public := encode(t, CompileFormSpec(c, FormSpecOptions{Mode: "public_form"}))
	for _, frag := range []string{"private-data", "sales.sources", "private/resource", "secret", "internal", "/api/admin", `"assignee"`, "administrators"} {
		if strings.Contains(public, frag) {
			t.Errorf("disclosed %s", frag)
		}
	}
	if !strings.Contains(public, `"resource":"customers"`) || !strings.Contains(public, `"value":"web"`) {
		t.Error("public relation or inline dictionary missing")
	}
}
func TestListCompiler(t *testing.T) {
	c := exampleCollection()
	c.ListConfig.Columns = []model.ListColumn{{Key: "name"}, {Key: "source", Label: "Channel"}, {Key: "internal", Visible: new(false)}}
	s := CompileListSpec(c)
	p := s.Elements[s.Root]["props"].(object)
	cols := p["columns"].([]object)
	if p["statePath"] != "/list" || p["resource"] != "data/leads/entries" || cols[0]["kind"] != "entity" || cols[1]["label"] != "Channel" || cols[1]["dictionary"] != "sales.sources" || len(cols) != 5 {
		t.Fatalf("invalid list: %+v", p)
	}
	raw := encode(t, s)
	for _, frag := range []string{"openDrawer", "Popconfirm", "data.entry.edit", "exportList", "/list/row/id", "form.json?mode=admin_edit", "pending", "/list/row", "created_at"} {
		if !strings.Contains(raw, frag) {
			t.Errorf("missing %s", frag)
		}
	}
	rows := MockRows(c)
	if len(rows) != 4 || rows[0]["source"] != "web" || rows[3]["status"] != "pending" {
		t.Fatalf("incorrect mock rows %v", rows)
	}
}

func TestComplexListColumnsAndSamples(t *testing.T) {
	c := model.Collection{}
	c.Fields = model.Fields{
		{Key: "picture", Type: "image"}, {Key: "documents", Type: "file"},
		{Key: "lines", Type: "repeater"}, {Key: "area", Type: "relation"},
	}
	for _, f := range c.Fields {
		c.ListConfig.Columns = append(c.ListConfig.Columns, model.ListColumn{Key: f.Key})
	}
	s := CompileListSpec(c)
	columns := s.Elements[s.Root]["props"].(object)["columns"].([]object)
	row := MockRows(c)[0]
	for i, f := range c.Fields {
		column := columns[i]
		if column["kind"] != "entity" || column["labelField"] != f.ListLabelKey() || row[f.ListLabelKey()] == nil || row[f.Key] == nil {
			t.Fatalf("%s: invalid display or sample: %v %v", f.Key, column, row)
		}
	}
	if columns[0]["imageField"] != c.Fields[0].ListImageKey() || row[c.Fields[0].ListImageKey()] != previewImage {
		t.Fatal("sample has no native thumbnail")
	}
}
