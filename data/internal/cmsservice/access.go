package cmsservice

import (
	"context"
	"fmt"
	"slices"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/spec"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

// Access is what the current administrator may do with one model's entries.
// The route permissions data.entry.* still apply first; a model's role matrix
// can only narrow them.
type Access struct {
	all        bool
	role       uint64
	actions    map[string]bool
	scope      string
	fields     map[string]string
	title      string
	actor      uint64
	department uint64
}

// Can reports whether the model grants an entry action.
func (a Access) Can(action string) bool { return a.all || a.actions[action] }

// Field returns readonly, hidden or "" (editable) for a field.
func (a Access) Field(key string) string { return a.fields[key] }

// Viewer describes the access for spec compilation.
func (a Access) Viewer() spec.Viewer {
	v := spec.Viewer{Fields: a.fields}
	if !a.all {
		v.Actions = a.actions
		if v.Actions == nil {
			v.Actions = map[string]bool{}
		}
	}
	return v
}

// key separates cached report results of viewers who see different rows or fields.
func (a Access) key(c *model.Collection) string {
	if !restricted(c) {
		return ""
	}
	if a.all && len(a.fields) == 0 {
		return "all"
	}
	switch a.scope {
	case model.ScopeSelf:
		return fmt.Sprintf("role:%d:owner:%d", a.role, a.actor)
	case model.ScopeDepartment:
		return fmt.Sprintf("role:%d:department:%d", a.role, a.department)
	}
	return fmt.Sprintf("role:%d", a.role)
}

func restricted(c *model.Collection) bool {
	if len(c.Access.Roles) > 0 {
		return true
	}
	return slices.ContainsFunc(c.Fields, func(f model.FieldSchema) bool { return len(f.Roles) > 0 })
}

func denied(action string) error { return aula.ReportPermissionDenied("data.entry." + action) }

func (s *Service) access(ctx context.Context, c *model.Collection) Access {
	a := Access{all: true, fields: map[string]string{}, title: c.TitleField}
	info := auth.InfoFromContext(ctx)
	if info == nil {
		return a
	}
	a.actor = core.Cast[uint64](info.Data["id"])
	a.department = core.Cast[uint64](info.Data["department_id"])
	a.role = core.Cast[uint64](info.Data["role_id"])
	if super, _ := info.Data["superuser"].(bool); super {
		return a
	}
	for _, f := range c.Fields {
		for _, r := range f.Roles {
			if r.RoleID == a.role {
				a.fields[f.Key] = r.Mode
			}
		}
	}
	if len(c.Access.Roles) == 0 {
		return a
	}
	a.all = false
	a.actions = map[string]bool{}
	for _, r := range c.Access.Roles {
		if r.RoleID != a.role || a.role == 0 {
			continue
		}
		for _, action := range r.Actions {
			a.actions[action] = true
		}
		a.scope = r.Scope
	}
	return a
}

// restrictScope applies a role's per-model data scope. ok is false when the
// role keeps the data scope of its own role settings.
func (a Access) restrictScope(q *oro.ModelQuery[model.Entry], write bool) (*oro.ModelQuery[model.Entry], bool) {
	none := func() *oro.ModelQuery[model.Entry] { return q.Where("ID", uint64(0)) }
	switch a.scope {
	case model.ScopeAll:
		return q, true
	case model.ScopeDepartment:
		if a.department == 0 {
			return none(), true
		}
		return q.Where("DepartmentID", a.department), true
	case model.ScopeSelf:
		if a.actor == 0 {
			return none(), true
		}
		return q.Where("OwnerID", a.actor), true
	case model.ScopePublished:
		if write {
			return none(), true
		}
		return q.Where("Status", "published"), true
	}
	return q, false
}

// hidden reports whether the role may not see a field.
func (a Access) hidden(key string) bool { return a.fields[key] == model.FieldHidden }

// titleHidden reports whether the entry title, derived from the title field, is hidden.
func (a Access) titleHidden() bool { return a.title != "" && a.hidden(a.title) }

// view removes the fields a role may not see, including the title derived from one.
func (a Access) view(row *model.Entry) *model.Entry {
	if row == nil || len(a.fields) == 0 {
		return row
	}
	copy := *row
	copy.Data = model.Document{}
	for k, v := range row.Data {
		if !a.hidden(k) {
			copy.Data[k] = v
		}
	}
	if a.titleHidden() {
		copy.Title = ""
	}
	return &copy
}

// input drops the values of fields the role may not change, so the stored
// values remain. A new entry leaves them empty.
func (a Access) input(data map[string]any) map[string]any {
	if len(a.fields) == 0 {
		return data
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		if a.fields[k] == "" {
			out[k] = v
		}
	}
	return out
}

// required lets a role save entries whose restricted fields it cannot fill.
func (a Access) required(fields []model.FieldSchema) []model.FieldSchema {
	if len(a.fields) == 0 {
		return fields
	}
	out := slices.Clone(fields)
	for i := range out {
		if a.fields[out[i].Key] != "" {
			out[i].Required = false
		}
	}
	return out
}

// SpecViewer narrows the compiled pages of a model to the current administrator.
func (s *Service) SpecViewer(ctx context.Context, c *model.Collection, text func(key, fallback string) string) spec.Viewer {
	v := s.access(ctx, c).Viewer()
	v.Text = text
	return v
}

// CopyEntry saves an unpublished copy of an entry the administrator can read.
// Unique values cannot repeat, and fields the role may not see or change stay
// empty as on any entry it creates.
func (s *Service) CopyEntry(ctx context.Context, slug string, id uint64) (*model.Entry, error) {
	row, err := s.Entry(ctx, slug, id)
	if err != nil {
		return nil, err
	}
	c, err := enabledCollection(ctx, s.Kit.DB(), slug, false)
	if err != nil {
		return nil, err
	}
	data := map[string]any{}
	for _, f := range c.Fields {
		if v, ok := row.Data[f.Key]; ok && !f.Unique {
			data[f.Key] = v
		}
	}
	status := "draft"
	if c.Kind == "form" {
		status = "pending"
	}
	return s.SaveEntry(ctx, slug, 0, EntryInput{Status: status, Data: data})
}

// BatchInput is the list state a bulk action posts: the pressed action and
// the selected entry IDs.
type BatchInput struct {
	Action   string `json:"action"`
	Selected []any  `json:"selected"`
}

// BatchEntries deletes the selected entries or sets their status, one entry
// at a time under the same checks as a single change. Every entry is checked
// before the first change, so a refused selection changes nothing. A later
// failure, such as a concurrent edit, stops the batch and reports how many
// entries were changed before it.
func (s *Service) BatchEntries(ctx context.Context, slug string, in BatchInput) (int, error) {
	if len(in.Selected) == 0 || len(in.Selected) > 200 {
		return 0, invalid("selected", "Select between 1 and 200 entries")
	}
	c, err := enabledCollection(ctx, s.Kit.DB(), slug, false)
	if err != nil {
		return 0, err
	}
	if in.Action != model.ActionDelete && !validStatus(c, in.Action) || !slices.Contains(c.ListConfig.BulkActions, in.Action) {
		return 0, invalid("action", "Unknown bulk action")
	}
	ids := make([]uint64, 0, len(in.Selected))
	for _, v := range in.Selected {
		id := core.Cast[uint64](v)
		if id == 0 {
			return 0, invalid("selected", "Invalid entry ID")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if err := s.checkBatch(ctx, c, ids, in.Action); err != nil {
		return 0, err
	}
	for i, id := range ids {
		if in.Action == model.ActionDelete {
			err = s.DeleteEntry(ctx, slug, id)
		} else {
			_, err = s.SaveEntry(ctx, slug, id, EntryInput{Status: in.Action})
		}
		if err != nil {
			return i, err
		}
	}
	return len(ids), nil
}

// checkBatch applies the checks of the single changes to all selected entries
// at once: the grant, the write scope and, for a status, the publish grant.
func (s *Service) checkBatch(ctx context.Context, c *model.Collection, ids []uint64, action string) error {
	need := model.ActionEdit
	if action == model.ActionDelete {
		need = model.ActionDelete
	}
	ctx, err := s.authorize(ctx, "data.entry."+need)
	if err != nil {
		return err
	}
	acc := s.access(ctx, c)
	if !acc.Can(need) {
		return denied(need)
	}
	keys := make([]any, len(ids))
	for i, id := range ids {
		keys[i] = id
	}
	q, err := s.scope(ctx, c, s.Kit.DB().Use[model.Entry]().Where("CollectionID", c.ID).Where(oro.Field("ID").In(keys...)), true)
	if err != nil {
		return err
	}
	rows, err := q.Get(ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return missing()
	}
	if action == model.ActionDelete || c.Kind == "form" || acc.Can(model.ActionPublish) {
		return nil
	}
	for _, row := range rows {
		if (row.Status == "published") != (action == "published") {
			return denied(model.ActionPublish)
		}
	}
	return nil
}
