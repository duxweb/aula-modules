package cmsservice

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
)

var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,95}$`)
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
var resourcePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*(/[a-z][a-z0-9_-]*)*$`)
var types = []string{"text", "textarea", "richtext", "number", "money", "boolean", "select", "multiselect", "date", "datetime", "file", "image", "relation", "repeater"}
var builtins = map[string]string{"id": "ID", "title": "Title", "status": "Status", "sort": "Sort", "created_at": "CreatedAt", "updated_at": "UpdatedAt", "published_at": "PublishedAt"}

func invalid(path, msg string) error {
	return aula.FieldErrors("Invalid CMS input", map[string]string{path: msg})
}
func fieldMap(fs []model.FieldSchema) map[string]model.FieldSchema {
	m := make(map[string]model.FieldSchema, len(fs))
	for _, f := range fs {
		m[f.Key] = f
	}
	return m
}
func scalar(typ string) bool {
	return slices.Contains([]string{"text", "select", "relation", "number", "money", "boolean", "date", "datetime"}, typ)
}
func strScalar(v any) bool {
	switch n := v.(type) {
	case string, bool, int, int64, uint64:
		return true
	case float64:
		return !math.IsInf(n, 0) && !math.IsNaN(n)
	}
	return false
}
func validURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}

// ValidateCollection normalizes a draft using the same schema rules as SaveCollection.
func ValidateCollection(d *model.CollectionInput) error {
	d.Name = strings.TrimSpace(d.Name)
	d.Slug = strings.TrimSpace(d.Slug)
	if !slugPattern.MatchString(d.Slug) || d.Slug == "collections" || d.Slug == "specs" || d.Slug == "reports" || d.Slug == "exports" {
		return invalid("slug", "Use a lowercase slug of up to 96 characters")
	}
	if d.Name == "" || utf8.RuneCountInString(d.Name) > 128 {
		return invalid("name", "A name of up to 128 characters is required")
	}
	if d.Kind == "" {
		d.Kind = "collection"
	}
	if !slices.Contains([]string{"collection", "singleton", "form"}, d.Kind) {
		return invalid("kind", "Unknown collection kind")
	}
	if d.Icon == "" {
		d.Icon = "database"
	}
	if utf8.RuneCountInString(d.Icon) > 64 || utf8.RuneCountInString(d.Description) > 255 {
		return invalid("description", "Icon or description exceeds the allowed length")
	}
	if d.Enabled == nil {
		d.Enabled = new(true)
	}
	if d.ReportEnabled == nil {
		d.ReportEnabled = new(true)
	}
	if d.MentionEnabled == nil {
		d.MentionEnabled = new(false)
	}
	if d.Access.PublicSubmit && d.Kind != "form" {
		return invalid("access.public_submit", "Only forms accept public submissions")
	}
	if d.Access.RateLimitPerMin < 0 {
		return invalid("access.rate_limit_per_min", "Use a nonnegative limit")
	}
	if d.Hooks.WebhookURL != "" && !validURL(d.Hooks.WebhookURL) {
		return invalid("hooks.webhook_url", "Use an HTTP or HTTPS URL")
	}
	if len(d.Fields) == 0 || len(d.Fields) > 150 {
		return invalid("fields", "Define between 1 and 150 fields")
	}
	for i := range d.Fields {
		if d.Fields[i].Type == "relation" && d.Fields[i].Relation != nil && d.Fields[i].Relation.Resource != "" {
			d.Fields[i].Public = false
		}
	}
	if err := validateFields(d.Fields, "fields", false); err != nil {
		return err
	}
	if d.TitleField == "" {
		for _, f := range d.Fields {
			if f.Type == "text" {
				d.TitleField = f.Key
				break
			}
		}
	}
	fields := fieldMap(d.Fields)
	if d.TitleField != "" && !scalar(fields[d.TitleField].Type) {
		return invalid("title_field", "Select a scalar title field")
	}
	needIndex := map[string]bool{}
	for _, key := range d.ListConfig.FilterFields {
		if _, ok := fields[key]; !ok && builtins[key] == "" {
			return invalid("list_config.filter_fields", "Unknown filter: "+key)
		}
		needIndex[key] = true
	}
	for _, key := range d.ListConfig.SearchFields {
		if key == d.TitleField || key == "title" {
			continue
		}
		if !slices.Contains([]string{"text", "select"}, fields[key].Type) {
			return invalid("list_config.search_fields", "Search fields must contain text")
		}
		needIndex[key] = true
	}
	for _, column := range d.ListConfig.Columns {
		f, exists := fields[column.Key]
		if !exists && builtins[column.Key] == "" {
			return invalid("list_config.columns", "Unknown column: "+column.Key)
		}
		if !slices.Contains([]string{"", "left", "center", "right"}, column.Align) {
			return invalid("list_config.columns", "Invalid column alignment")
		}
		if !slices.Contains([]string{"", "left", "right"}, column.Fixed) {
			return invalid("list_config.columns", "Invalid column pin position")
		}
		if column.Width < 0 || column.Width > 1200 {
			return invalid("list_config.columns", "Column width must be between 0 and 1200")
		}
		if column.Sortable && exists {
			if !scalar(f.Type) {
				return invalid("list_config.columns", "Cannot sort this column")
			}
			needIndex[f.Key] = true
		}
	}
	if key := strings.TrimPrefix(d.ListConfig.DefaultSort, "-"); key != "" && builtins[key] == "" {
		if !scalar(fields[key].Type) {
			return invalid("list_config.default_sort", "Unknown or unsortable field")
		}
		needIndex[key] = true
	}
	if d.ListConfig.PageSize < 0 || d.ListConfig.PageSize > 200 {
		return invalid("list_config.page_size", "Page size must be between 1 and 200")
	}
	viewKeys := map[string]bool{}
	for _, view := range d.ListConfig.Views {
		if !keyPattern.MatchString(view.Key) || view.Label == "" || viewKeys[view.Key] {
			return invalid("list_config.views", "Give every view a unique key and a label")
		}
		viewKeys[view.Key] = true
		for key := range view.Filters {
			if builtins[key] != "" {
				continue
			}
			if _, ok := fields[key]; !ok {
				return invalid("list_config.views", "Unknown filter: "+key)
			}
			needIndex[key] = true
		}
	}
	if err := validateActions(d); err != nil {
		return err
	}
	for i := range d.Fields {
		f := &d.Fields[i]
		if f.Filterable || needIndex[f.Key] {
			if !scalar(f.Type) && f.Type != "multiselect" {
				return invalid("fields."+f.Key, "This type cannot be indexed")
			}
			f.Indexed = true
		}
	}
	return nil
}
func validateFields(fs []model.FieldSchema, path string, nested bool) error {
	seen := map[string]bool{}
	fields := fieldMap(fs)
	for i, f := range fs {
		p := fmt.Sprintf("%s.%d", path, i)
		if !keyPattern.MatchString(f.Key) || seen[f.Key] || (!nested && f.Key != "title" && (builtins[f.Key] != "" || slices.Contains([]string{"owner_id", "collection_id", "collection_slug", "data", "department_id", "submitted_ip", "singleton_key"}, f.Key))) {
			return invalid(p+".key", "Invalid, reserved or repeated field key")
		}
		seen[f.Key] = true
		if strings.TrimSpace(f.Label) == "" || !slices.Contains(types, f.Type) {
			return invalid(p, "A label and supported field type are required")
		}
		if f.Width != "" && f.Width != "half" && f.Width != "full" {
			return invalid(p+".width", "Unknown field width")
		}
		if nested && (!slices.Contains([]string{"text", "number", "select", "boolean", "date"}, f.Type) || f.Indexed || f.Unique) {
			return invalid(p, "Unsupported repeater field")
		}
		if (f.Indexed || f.Unique) && !scalar(f.Type) && f.Type != "multiselect" {
			return invalid(p, "This field type cannot be indexed")
		}
		if f.Validation.Min != nil && f.Validation.Max != nil && *f.Validation.Min > *f.Validation.Max {
			return invalid(p+".validation", "Minimum exceeds maximum")
		}
		roles := map[uint64]bool{}
		for _, r := range f.Roles {
			if nested || r.RoleID == 0 || roles[r.RoleID] || (r.Mode != model.FieldReadonly && r.Mode != model.FieldHidden) {
				return invalid(p+".roles", "Give each role once a readonly or hidden mode")
			}
			roles[r.RoleID] = true
		}
		if f.Precision < 0 || f.Precision > 15 || f.Max < 0 {
			return invalid(p, "Invalid precision or maximum")
		}
		if f.Validation.Pattern != "" {
			if _, err := regexp.Compile(f.Validation.Pattern); err != nil {
				return invalid(p+".validation.pattern", "Invalid regular expression")
			}
		}
		if !slices.Contains([]string{"", "email", "phone", "url", "regex"}, f.Validation.Format) {
			return invalid(p+".validation.format", "Unknown format")
		}
		if f.Dictionary != "" && !aula.ValidDictionaryCode(f.Dictionary) {
			return invalid(p+".dictionary", "Invalid dictionary code")
		}
		if f.Type == "select" || f.Type == "multiselect" {
			if f.Dictionary == "" && len(f.Options) == 0 {
				return invalid(p+".options", "Select a dictionary or provide options")
			}
			opts := map[string]bool{}
			for _, o := range f.Options {
				k := fmt.Sprint(o.Value)
				if !strScalar(o.Value) || k == "" || o.Label == "" || opts[k] {
					return invalid(p+".options", "Each option needs a label and unique scalar value")
				}
				if !slices.Contains([]string{"", "danger", "neutral", "primary", "success", "warning", "info", "brand"}, o.Tone) {
					return invalid(p+".options", "Unknown option tone")
				}
				opts[k] = true
			}
		}
		if f.Type == "relation" {
			r := f.Relation
			if r == nil || (r.Collection == "") == (r.Resource == "") || (r.Collection != "" && !slugPattern.MatchString(r.Collection)) || (r.Resource != "" && !resourcePattern.MatchString(r.Resource)) {
				return invalid(p+".relation", "Provide one target collection or system resource")
			}
			if r.ValueField != "" && r.ValueField != "id" {
				return invalid(p+".relation.value_field", "Relations reference record IDs")
			}
		}
		if f.Type == "repeater" {
			if len(f.Subfields) == 0 || len(f.Subfields) > 50 {
				return invalid(p+".subfields", "Define between 1 and 50 subfields")
			}
			if err := validateFields(f.Subfields, p+".subfields", true); err != nil {
				return err
			}
		} else if len(f.Subfields) > 0 {
			return invalid(p+".subfields", "Only repeaters can contain fields")
		}
		if c := f.VisibleWhen; c != nil {
			dep, ok := fields[c.Field]
			if !ok || dep.Key == f.Key || !slices.Contains([]string{"eq", "ne", "neq", "in", "not_in", "gt", "gte", "lt", "lte", "truthy", "falsy"}, c.Op) {
				return invalid(p+".visible_when", "Invalid visibility condition")
			}
			if slices.Contains([]string{"gt", "gte", "lt", "lte"}, c.Op) {
				if _, ok := c.Value.(float64); !ok {
					if _, ok := c.Value.(int); !ok {
						return invalid(p+".visible_when.value", "Compare against a number")
					}
				}
				if _, err := numeric(c.Value); err != nil {
					return invalid(p+".visible_when.value", "Compare against a finite number")
				}
			}
			if c.Op == "in" || c.Op == "not_in" {
				if _, ok := sliceValue(c.Value); !ok {
					return invalid(p+".visible_when.value", "Expected a list of values")
				}
			}
			if f.Public && !dep.Public {
				return invalid(p+".visible_when", "Public fields need a public condition source")
			}
		}
	}
	for _, f := range fs {
		chain := map[string]bool{}
		for f.VisibleWhen != nil {
			if chain[f.Key] {
				return invalid(path+".visible_when", "Circular visibility dependency")
			}
			chain[f.Key] = true
			f = fields[f.VisibleWhen.Field]
		}
	}
	return nil
}

// validateActions checks the role matrix and the list's row and bulk actions.
func validateActions(d *model.CollectionInput) error {
	roles := map[uint64]bool{}
	for i, r := range d.Access.Roles {
		if r.RoleID == 0 || roles[r.RoleID] {
			return invalid("access.roles", "List each role once")
		}
		roles[r.RoleID] = true
		if !slices.Contains([]string{"", model.ScopeAll, model.ScopeDepartment, model.ScopeSelf, model.ScopePublished}, r.Scope) {
			return invalid("access.roles", "Unknown data scope")
		}
		seen := map[string]bool{}
		for _, a := range r.Actions {
			if !slices.Contains(model.EntryActions, a) || seen[a] {
				return invalid("access.roles", "Unknown or repeated action")
			}
			seen[a] = true
		}
		// Any other action works on rows the role can see.
		if len(r.Actions) > 0 && !seen[model.ActionList] {
			d.Access.Roles[i].Actions = append([]string{model.ActionList}, r.Actions...)
		}
	}
	for i, a := range d.ListConfig.RowActions {
		if !slices.Contains([]string{model.ActionEdit, "copy", model.ActionDelete}, a) || slices.Contains(d.ListConfig.RowActions[:i], a) {
			return invalid("list_config.row_actions", "Unknown or repeated row action")
		}
	}
	for i, a := range d.ListConfig.BulkActions {
		if a != model.ActionDelete && !slices.Contains(model.EntryStatuses(d.Kind), a) || slices.Contains(d.ListConfig.BulkActions[:i], a) {
			return invalid("list_config.bulk_actions", "Unknown or repeated bulk action")
		}
	}
	return nil
}
