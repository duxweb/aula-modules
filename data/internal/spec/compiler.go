// Package spec compiles collection definitions into native Lumi json-render documents.
package spec

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/duxweb/aula-modules/data/internal/model"
)

type object = map[string]any
type Spec struct {
	Root     string            `json:"root"`
	Elements map[string]object `json:"elements"`
	State    object            `json:"state,omitempty"`
}
type FormSpecOptions struct {
	Mode   string
	Route  bool
	ID     uint64
	Viewer Viewer
}

// Viewer narrows a spec to what one administrator may do with a model. The
// zero value allows every action and edit of every field.
type Viewer struct {
	// Actions are the granted entry actions; nil grants all.
	Actions map[string]bool
	// Fields maps a field key to readonly or hidden.
	Fields map[string]string
	// Text translates the few strings Lumi takes without a $t reference.
	Text func(key, fallback string) string
}

func (v Viewer) Can(action string) bool { return v.Actions == nil || v.Actions[action] }
func (v Viewer) text(key, fallback string) string {
	if v.Text == nil {
		return fallback
	}
	return v.Text("cms."+key, fallback)
}

func document(root string) Spec {
	return Spec{Root: root, Elements: map[string]object{}, State: object{}}
}
func (s Spec) node(id, kind string, props object, children ...string) object {
	if children == nil {
		children = []string{}
	}
	el := object{"type": kind, "props": props, "children": children}
	s.Elements[id] = el
	return el
}
func tr(key string) object                { return object{"$t": "cms." + key} }
func bind(path string) object             { return object{"$bindState": path} }
func state(path string) object            { return object{"$state": path} }
func action(name string, p object) object { return object{"action": name, "params": p} }
func put(p object, k, v string) {
	if v != "" {
		p[k] = v
	}
}
func statuses(kind string) []string {
	if kind == "form" {
		return []string{"pending", "processed", "ignored"}
	}
	return []string{"published", "draft", "archived"}
}
func coalesce(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
func optionList(f model.FieldSchema) []object {
	out := []object{}
	for _, o := range f.Options {
		out = append(out, object{"value": o.Value, "label": o.Label})
	}
	return out
}
func source(f model.FieldSchema) object {
	if f.Dictionary != "" {
		return object{"dictionary": f.Dictionary}
	}
	if r := f.Relation; r != nil {
		resource := r.Resource
		if r.Collection != "" {
			resource = "data/" + r.Collection + "/entries"
		}
		if resource != "" {
			return object{"resource": resource, "labelField": coalesce(r.LabelField, "title"), "valueField": coalesce(r.ValueField, "id")}
		}
	}
	return nil
}
func visibleWhen(c *model.Condition) any {
	path := "/values/" + c.Field
	switch c.Op {
	case "ne", "neq":
		return object{"$state": path, "neq": c.Value}
	case "gt", "gte", "lt", "lte":
		return object{"$state": path, c.Op: c.Value}
	case "truthy":
		return state(path)
	case "falsy":
		return object{"$state": path, "not": true}
	case "in", "not_in":
		values, _ := c.Value.([]any)
		terms := []object{}
		op := "eq"
		join := "$or"
		if c.Op == "not_in" {
			op = "neq"
			join = "$and"
		}
		for _, v := range values {
			terms = append(terms, object{"$state": path, op: v})
		}
		return object{join: terms}
	default:
		return object{"$state": path, "eq": c.Value}
	}
}
func checks(f model.FieldSchema) []object {
	out := []object{}
	add := func(kind string, args object) {
		v := object{"type": kind, "message": tr("validation." + kind)}
		if args != nil {
			v["args"] = args
		}

		out = append(out, v)
	}
	if f.Required {
		add("required", nil)
	}
	for _, lim := range []struct {
		name string
		val  *float64
	}{{"min", f.Validation.Min}, {"max", f.Validation.Max}} {
		if lim.val == nil {
			continue
		}
		kind := lim.name
		if f.Type != "number" && f.Type != "money" {
			kind += "Length"
		}
		add(kind, object{lim.name: *lim.val})
	}
	switch f.Validation.Format {
	case "email":
		add("email", nil)
	case "phone":
		add("pattern", object{"pattern": "^[+]?[0-9][0-9 ()-]{4,22}[0-9]$"})
	case "url":
		add("pattern", object{"pattern": "^https?://[^ ]+$"})
	}
	if f.Validation.Pattern != "" {
		add("pattern", object{"pattern": f.Validation.Pattern})
	}
	return out
}

var widgets = map[string]string{"text": "Input", "textarea": "Textarea", "richtext": "RichText", "number": "NumberInput", "money": "NumberInput", "boolean": "Switch", "select": "Select", "multiselect": "MultiSelect", "date": "DatePicker", "datetime": "DateTimePicker", "relation": "Select", "file": "Upload", "image": "Upload"}

func controlProps(f model.FieldSchema, binding object, public bool) object {
	p := object{"value": binding}
	if f.Type != "boolean" {
		put(p, "placeholder", f.Placeholder)
	}
	switch f.Type {
	case "textarea", "richtext":
		if f.Rows > 0 {
			p["rows"] = f.Rows
		} else {
			p["rows"] = 4
		}
	case "number", "money":
		if f.Validation.Min != nil {
			p["min"] = *f.Validation.Min
		}
		if f.Validation.Max != nil {
			p["max"] = *f.Validation.Max
		}
		if f.Precision > 0 {
			p["precision"] = f.Precision
		}
		put(p, "prefix", f.Prefix)
		put(p, "suffix", f.Suffix)
	case "select", "multiselect", "relation":
		if public && f.PublicOptionsResource != "" {
			p["source"] = object{"resource": f.PublicOptionsResource, "searchField": "keyword", "labelField": coalesce(f.PublicOptionsLabel, "title"), "valueField": "id"}
		} else if s := source(f); !public && s != nil {
			if f.Relation != nil && f.Relation.Collection != "" {
				s["searchField"] = "keyword"
			}
			p["source"] = s
		} else {
			p["options"] = optionList(f)
		}
	case "datetime":
		p["valueFormat"] = "iso"
	}
	if v := checks(f); len(v) > 0 {
		if f.Required {
			p["checks"] = v
		} else {
			ref := object{}
			if path, ok := binding["$bindState"]; ok {
				ref["$state"] = path
			} else {
				ref["$item"] = binding["$bindItem"]
			}
			var cond any = ref
			if f.Type == "number" || f.Type == "money" {
				notNil := object{"neq": nil}
				notEmpty := object{"neq": ""}
				for k, val := range ref {
					notNil[k] = val
					notEmpty[k] = val
				}
				cond = object{"$and": []object{notNil, notEmpty}}
			}
			p["checks"] = object{"$cond": cond, "$then": v, "$else": []object{}}
		}
	}
	return p
}

// Unpublished drafts can contain incomplete or circular dependencies while the designer is editing.
func fieldVisibility(f model.FieldSchema, fields map[string]model.FieldSchema) any {
	seen := map[string]bool{f.Key: true}
	conditions := []any{}
	for c := f.VisibleWhen; c != nil; c = f.VisibleWhen {
		if seen[c.Field] {
			return false
		}
		seen[c.Field] = true
		parent, ok := fields[c.Field]
		if !ok {
			return false
		}
		conditions = append(conditions, visibleWhen(c))
		f = parent
	}
	if len(conditions) == 1 {
		return conditions[0]
	}
	return object{"$and": conditions}
}
func fieldNode(s Spec, id string, f model.FieldSchema, fields map[string]model.FieldSchema, public bool, slug string, readonly bool) {
	binding := bind("/values/" + f.Key)
	p := object{"name": f.Key, "label": f.Label, "required": f.Required && !readonly, "value": binding}
	if readonly {
		p["readonly"] = true
		p["disabled"] = true
	}
	put(p, "help", f.Help)
	el := s.node(id, "FormField", p)
	if f.VisibleWhen != nil {
		el["visible"] = fieldVisibility(f, fields)
	}
	if f.Type == "repeater" {
		cols := []object{}
		defaults := object{}
		cells := []string{}
		for i, sub := range f.Subfields {
			if public && !sub.Public {
				continue
			}
			cols = append(cols, object{"key": sub.Key, "label": sub.Label, "required": sub.Required})
			if sub.Default != nil {
				defaults[sub.Key] = sub.Default
			}
			cell := fmt.Sprintf("%s-sub-%d", id, i)
			cells = append(cells, cell)
			props := controlProps(sub, object{"$bindItem": sub.Key}, public)
			props["ariaLabel"] = sub.Label
			if readonly {
				props["disabled"] = true
			}
			s.node(cell, coalesce(widgets[sub.Type], "Input"), props)
		}
		row := id + "-row"
		s.node(row, "RepeaterRow", object{}, cells...)
		rep := s.node(id+"-items", "Repeater", object{"name": f.Key, "value": binding, "columns": cols, "newRow": defaults, "sortable": true, "layout": "card"}, row)
		rep["repeat"] = object{"statePath": "/values/" + f.Key}
		if readonly {
			rep["props"].(object)["disabled"] = true
		}
		el["children"] = []string{id + "-items"}
	} else {
		widget := coalesce(widgets[f.Type], "Input")
		props := controlProps(f, binding, public)
		// Select sources, upload services and ISO date values are native control props.
		if f.Type == "file" || f.Type == "image" {
			widget = "Upload"
			if f.Type == "image" {
				widget = "ImageGrid"
			}
			props["multiple"] = f.Multiple
			if f.Type == "image" {
				delete(props, "multiple")
				props["accept"] = coalesce(f.Accept, "image/*")
			} else {
				put(props, "accept", f.Accept)
			}
			limit := "max"
			if f.Type == "file" {
				limit = "maxFiles"
				if ck, ok := props["checks"]; ok {
					p["checks"] = ck
					delete(props, "checks")
				}
			}
			if f.Max > 0 {
				props[limit] = f.Max
			} else if !f.Multiple {
				props[limit] = 1
			}
			url := "files"
			if public {
				url = slug + "/uploads/" + f.Key
			}
			props["upload"] = object{"url": url, "fieldName": "file"}
		}
		if _, special := props["source"]; special || f.Type == "richtext" || f.Type == "date" || f.Type == "datetime" || f.Type == "file" || f.Type == "image" {
			delete(props, "placeholder") // some native controls have no placeholder; retain it for choices and dates below.
			if f.Type != "file" && f.Type != "image" {
				put(props, "placeholder", f.Placeholder)
			}
			props["ariaLabel"] = f.Label
			if readonly {
				props["disabled"] = true
			}
			s.node(id+"-control", widget, props)
			el["children"] = []string{id + "-control"}
		} else {
			for k, v := range props {
				p[k] = v
			}
			p["widget"] = widget
		}
	}
}
func CompileFormSpec(col model.Collection, opts FormSpecOptions) Spec {
	s := document("form")
	public := opts.Mode == "public_form"
	defs := object{}
	fields := []model.FieldSchema{}
	byKey := map[string]model.FieldSchema{}
	exposed := map[string]bool{}
	for _, f := range col.Fields {
		exposed[f.Key] = !public || (f.Public && (f.Type != "relation" || f.PublicOptionsResource != ""))
		if exposed[f.Key] {
			byKey[f.Key] = f
		}
	}
	for _, f := range col.Fields {
		if !exposed[f.Key] || public && f.VisibleWhen != nil && !exposed[f.VisibleWhen.Field] || opts.Viewer.Fields[f.Key] == "hidden" {
			continue
		}
		fields = append(fields, f)
		if f.Default != nil {
			defs[f.Key] = f.Default
		}
	}
	var groups []string
	byGroup := map[string][]model.FieldSchema{}
	for _, f := range fields {
		if _, ok := byGroup[f.Group]; !ok {
			groups = append(groups, f.Group)
		}
		byGroup[f.Group] = append(byGroup[f.Group], f)
	}
	children := []string{}
	for gi, g := range groups {
		ids := []string{}
		fs := byGroup[g]
		for i := 0; i < len(fs); {
			f := fs[i]
			id := fmt.Sprintf("field-%d-%d", gi, i)
			fieldNode(s, id, f, byKey, public, col.Slug, opts.Viewer.Fields[f.Key] == "readonly")
			i++
			if f.Width == "half" && f.Type != "richtext" {
				row := []string{id}
				if i < len(fs) && fs[i].Width == "half" && fs[i].Type != "richtext" {
					next := fmt.Sprintf("field-%d-%d", gi, i)
					fieldNode(s, next, fs[i], byKey, public, col.Slug, opts.Viewer.Fields[fs[i].Key] == "readonly")
					row = append(row, next)
					i++
				}
				grid := id + "-grid"
				s.node(grid, "Grid", object{"columns": 2, "gap": "md"}, row...)
				ids = append(ids, grid)
			} else {
				ids = append(ids, id)
			}
		}
		group := fmt.Sprintf("group-%d", gi)
		if g != "" {
			s.node(group, "DashboardCard", object{"title": g}, group+"-stack")
			s.node(group+"-stack", "Stack", object{"gap": "md"}, ids...)
		} else {
			s.node(group, "Stack", object{"gap": "md"}, ids...)
		}
		children = append(children, group)
	}
	resource := "data/" + col.Slug + "/entries"
	p := object{"resource": resource, "title": col.Name, "valuesPath": "/values"}
	put(p, "description", col.Description)
	switch opts.Mode {
	case "admin_edit":
		p["id"] = state("/drawer/id")
		if opts.Route {
			p["id"] = state("/route/params/id")
		}
		if opts.ID > 0 {
			p["id"] = opts.ID
		}
	case "singleton":
		p["resource"] = "data/" + col.Slug
		p["id"] = "singleton"
	case "public_form":
		p["resource"] = col.Slug + "/submit"
		p["saveLabel"] = tr("submit")
		if col.Access.SubmitSuccessMessage != "" {
			p["savedToast"] = col.Access.SubmitSuccessMessage
		}
	case "preview":
		p["saveLabel"] = tr("validate")
		p["savedToast"] = tr("valid")
	}
	if !public && col.Kind != "singleton" && opts.Mode != "preview" {
		// Without the publish grant a published entry keeps its status and a new one starts as a draft.
		publish := col.Kind == "form" || opts.Viewer.Can("publish")
		choices := []object{}
		for _, v := range statuses(col.Kind) {
			choices = append(choices, object{"label": tr("status." + v), "value": v, "disabled": !publish && v == "published"})
		}
		status := object{"name": "status", "label": tr("status"), "widget": "Select", "options": choices, "value": bind("/values/status")}
		statusNode := s.node("status", "FormField", status)
		children = append(children, "status")
		defs["status"] = statuses(col.Kind)[0]
		if !publish {
			defs["status"] = "draft"
			if opts.Mode == "admin_edit" {
				statusNode["visible"] = object{"$state": "/values/status", "neq": "published"}
			}
		}
	}
	if _, loading := p["id"]; !loading {
		p["initialValues"] = defs
	}
	form := s.node("form", "FormPage", p, children...)
	if !opts.Route && (opts.Mode == "admin_create" || opts.Mode == "admin_edit") {
		form["on"] = object{"saved": action("closeDrawer", object{})}
	}
	return s
}

// RowActions returns the configured row actions, edit and delete by default.
func RowActions(col model.Collection) []string {
	if col.ListConfig.RowActions == nil {
		return []string{"edit", "delete"}
	}
	return col.ListConfig.RowActions
}

func CompileListSpec(col model.Collection, viewers ...Viewer) Spec {
	var viewer Viewer
	if len(viewers) > 0 {
		viewer = viewers[0]
	}
	s := document("list")
	resource := "data/" + col.Slug + "/entries"
	src := "/api/admin/data/specs/" + col.Slug + "/form.json"
	row := state("/list/row/id")
	fields := map[string]model.FieldSchema{}
	for _, f := range col.Fields {
		fields[f.Key] = f
	}
	columns := []object{}
	exports := []object{}
	title := col.TitleField
	if title == "" {
		for _, f := range col.Fields {
			if f.Type == "text" {
				title = f.Key
				break
			}
		}
	}
	for _, cfg := range col.ListColumns() {
		f, ok := fields[cfg.Key]
		if !ok || cfg.Visible != nil && !*cfg.Visible || viewer.Fields[f.Key] == "hidden" {
			continue
		}
		p := object{"field": f.Key, "label": coalesce(cfg.Label, f.Label), "sortable": cfg.Sortable && (f.Indexed || f.Unique)}
		put(p, "align", cfg.Align)
		put(p, "fixed", cfg.Fixed)
		if cfg.Width > 0 {
			p["width"] = strconv.Itoa(cfg.Width) + "px"
		}
		kind := map[string]string{"select": "badge", "multiselect": "tags", "money": "currency", "boolean": "switch", "date": "date", "datetime": "datetime"}[f.Type]
		// A switch column saves on toggle, so it needs the right to edit the field.
		if kind == "switch" && (!viewer.Can("edit") || viewer.Fields[f.Key] != "") {
			kind = "text"
		}
		if f.Key == title {
			kind = "entity"
		}
		switch f.Type {
		case "file", "image", "repeater", "relation":
			kind = "entity"
			p["labelField"] = f.ListLabelKey()
			if f.Type == "image" {
				p["imageField"] = f.ListImageKey()
			}
		}
		put(p, "kind", kind)
		put(p, "dictionary", f.Dictionary)
		if f.Type == "textarea" || f.Type == "richtext" {
			p["truncate"] = true
		}
		if len(f.Options) > 0 {
			labels, tones := object{}, object{}
			for _, o := range f.Options {
				k := fmt.Sprint(o.Value)
				labels[k] = o.Label
				put(tones, k, o.Tone)
			}
			p["valueMap"] = labels
			p["toneMap"] = tones
		}
		columns = append(columns, p)
		exports = append(exports, object{"field": f.Key, "label": p["label"]})
	}
	views := []object{}
	statusLabels, statusTones := object{}, object{}
	for _, v := range statuses(col.Kind) {
		views = append(views, object{"name": v, "label": tr("status." + v), "filters": []object{{"field": "status", "operator": "eq", "value": v}}})
		statusLabels[v] = tr("status." + v)
		statusTones[v] = map[string]string{"pending": "warning", "processed": "success", "ignored": "neutral", "draft": "warning", "published": "success", "archived": "neutral"}[v]
	}
	// The viewer may not filter or sort by a field hidden from it.
	concealed := func(key string) bool {
		return viewer.Fields[key] == "hidden" || key == "title" && col.TitleField != "" && viewer.Fields[col.TitleField] == "hidden"
	}
	for _, v := range col.ListConfig.Views {
		var keys []string
		for k := range v.Filters {
			keys = append(keys, k)
		}
		if slices.ContainsFunc(keys, concealed) {
			continue
		}
		sort.Strings(keys)
		filters := []object{}
		for _, k := range keys {
			filters = append(filters, object{"field": k, "operator": "eq", "value": v.Filters[k]})
		}
		views = append(views, object{"name": v.Key, "label": v.Label, "filters": filters})
	}
	columns = append(columns, object{"field": "status", "kind": "badge", "label": tr("status"), "valueMap": statusLabels, "toneMap": statusTones}, object{"field": "created_at", "kind": "datetime", "label": tr("created"), "sortable": true}, object{"field": "actions", "kind": "actions", "label": tr("actions")})
	filters := []object{}
	keys := col.ListConfig.FilterFields
	if keys == nil {
		for _, f := range col.Fields {
			if f.Filterable {
				keys = append(keys, f.Key)
			}
		}
	}
	for _, k := range keys {
		f, ok := fields[k]
		if !ok || viewer.Fields[k] == "hidden" {
			continue
		}
		widget := map[string]string{"boolean": "select", "relation": "select", "select": "select", "multiselect": "tags", "number": "numberRange", "money": "numberRange", "date": "dateRange", "datetime": "dateRange"}[f.Type]
		p := object{"field": k, "label": f.Label, "widget": coalesce(widget, "search")}
		if so := source(f); so != nil {
			p["source"] = so
		} else if len(f.Options) > 0 {
			p["options"] = optionList(f)
		} else if f.Type == "boolean" {
			p["options"] = []object{{"value": true, "label": tr("yes")}, {"value": false, "label": tr("no")}}
		}
		filters = append(filters, p)
	}
	lp := object{"title": col.Name, "resource": resource, "statePath": "/list", "columns": columns, "views": views, "filterFields": filters, "activeRow": bind("/list/row"), "search": true}
	put(lp, "description", col.Description)
	if col.ListConfig.PageSize > 0 {
		lp["pageSize"] = col.ListConfig.PageSize
	}
	el := s.node("list", "ListPage", lp)
	actions := []string{}
	for _, mode := range []string{"create", "edit"} {
		b := s.node(mode, "Button", object{"label": tr("action." + mode)})
		b["visible"] = object{"$can": "data.entry." + mode}
		params := object{"src": src, "mode": "drawer", "size": "lg"}
		if mode == "edit" {
			params["src"] = src + "?mode=admin_edit"
			params["id"] = row
		}
		b["on"] = object{"press": action("openDrawer", params)}
	}
	if viewer.Can("create") {
		actions = append(actions, "create")
	}
	if col.ListConfig.ShowExport && viewer.Can("export") {
		ex := s.node("export", "Button", object{"label": tr("export"), "appearance": "outline"})
		ex["on"] = object{"press": action("exportList", object{"resource": resource, "columns": exports, "format": "csv", "filename": col.Slug + ".csv"})}
		actions = append(actions, "export")
	}
	rowActions := []string{}
	for _, name := range RowActions(col) {
		switch name {
		case "edit":
			if viewer.Can("edit") {
				rowActions = append(rowActions, "edit")
			}
		case "copy":
			if viewer.Can("create") {
				b := s.node("copy", "Button", object{"label": tr("action.copy")})
				b["visible"] = object{"$can": "data.entry.create"}
				copyRow := action("request", object{"url": "data/" + col.Slug + "/entries/copy", "method": "POST", "payload": object{"id": row}})
				copyRow["onSuccess"] = action("invalidate", object{"resource": resource})
				b["on"] = object{"press": copyRow}
				rowActions = append(rowActions, "copy")
			}
		case "delete":
			if viewer.Can("delete") {
				s.node("delete", "Button", object{"label": tr("action.delete")})
				confirm := s.node("confirm", "Popconfirm", object{"title": tr("confirmDelete")}, "delete")
				confirm["visible"] = object{"$can": "data.entry.delete"}
				confirm["on"] = object{"confirm": action("delete", object{"resource": resource, "id": row})}
				rowActions = append(rowActions, "confirm")
			}
		}
	}
	bulk := []object{}
	for _, name := range col.ListConfig.BulkActions {
		if name == "delete" {
			if viewer.Can("delete") {
				bulk = append(bulk, object{"value": name, "label": viewer.text("bulk.delete", "Delete"), "tone": "danger"})
			}
			continue
		}
		if viewer.Can("edit") && (col.Kind == "form" || name != "published" || viewer.Can("publish")) {
			bulk = append(bulk, object{"value": name, "label": viewer.text("bulk.status."+name, name)})
		}
	}
	if len(bulk) > 0 {
		lp["selectable"] = true
		lp["bulkActions"] = bulk
		lp["selectedKeys"] = bind("/list/selected")
		lp["activeAction"] = bind("/list/action")
		// A pressed action opens a themed confirmation; the action-level confirm
		// of the spec renderer is an unthemed browser-default dialog.
		closeBulk := action("setState", object{"statePath": "/bulk/open", "value": false})
		el["on"] = object{"bulkAction": action("setState", object{"statePath": "/bulk/open", "value": true})}
		send := action("request", object{"url": "data/" + col.Slug + "/entries/batch", "method": "POST", "payload": object{"action": state("/list/action"), "selected": state("/list/selected")}})
		send["onSuccess"] = action("invalidate", object{"resource": resource})
		dialog := s.node("bulk-dialog", "Dialog", object{"open": bind("/bulk/open"), "title": tr("bulk.confirm"), "description": tr("bulk.confirmMessage"), "tone": "danger", "confirmText": tr("bulk.apply"), "cancelText": tr("cancel")})
		dialog["on"] = object{"confirm": []object{closeBulk, send}, "cancel": closeBulk}
		actions = append(actions, "bulk-dialog")
	}
	el["slots"] = object{"actions": actions, "rowActions": rowActions}
	if sort := col.ListConfig.DefaultSort; sort != "" && !concealed(strings.TrimPrefix(sort, "-")) {
		order := "asc"
		if strings.HasPrefix(sort, "-") {
			order = "desc"
		}
		s.State["list"] = object{"sorters": []object{{"field": strings.TrimPrefix(sort, "-"), "order": order}}}
	}
	return s
}

// A small self-contained thumbnail keeps the builder preview independent of uploads.
const previewImage = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAABAAAAAQCAMAAAAoLQ9TAAAACVBMVEXD3u/0wmtslXLmV6ggAAAAMElEQVR4nGNgIAUwovMZGdH5mCJYzWBiQhNmYkIRYgILwIVALCYmuBCEZkID1BAAAD48AOi2FNJaAAAAAElFTkSuQmCC"

func MockRows(col model.Collection) []map[string]any {
	rows := []object{}
	for i := 1; i <= 4; i++ {
		row := object{"id": i, "created_at": fmt.Sprintf("2025-05-%02dT09:00:00Z", i), "status": statuses(col.Kind)[(i-1)%3]}
		for _, f := range col.Fields {
			var v any
			switch f.Type {
			case "number", "money":
				v = i * 125
			case "boolean":
				v = i%2 == 1
			case "date":
				v = fmt.Sprintf("2025-05-%02d", i)
			case "datetime":
				v = row["created_at"]
			case "select", "multiselect":
				if len(f.Options) > 0 {
					v = f.Options[(i-1)%len(f.Options)].Value
				}
				if f.Type == "multiselect" {
					if v == nil {
						v = []any{}
					} else {
						v = []any{v}
					}
				}
			case "file", "image":
				suffix := ".pdf"
				if f.Type == "image" {
					suffix = ".png"
				}
				name := fmt.Sprintf("%s-%d%s", f.Key, i, suffix)
				file := object{"name": name}
				if f.Type == "image" {
					file["url"] = previewImage
					row[f.ListImageKey()] = previewImage
				}
				v = []object{file}
				row[f.ListLabelKey()] = name
			case "repeater":
				items := make([]object, i)
				for index := range items {
					items[index] = object{}
				}
				v = items
				row[f.ListLabelKey()] = i
			case "relation":
				v = i
				row[f.ListLabelKey()] = fmt.Sprintf("%s %d", f.Label, i)
			default:
				v = fmt.Sprintf("%s %d", f.Label, i)
			}
			row[f.Key] = v
		}
		rows = append(rows, row)
	}
	return rows
}
