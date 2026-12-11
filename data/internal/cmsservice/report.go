package cmsservice

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/event"
)

func registerReportDatasets(kit *aula.Kit) error {
	kit.Events().On(aula.ReportDatasetsEvent, func(ctx context.Context, e *event.EventOf[*aula.ReportDatasets]) error {
		cols, err := ecosystemCollections(ctx, kit)
		if err != nil {
			return err
		}
		s := New(kit)
		for _, col := range cols {
			if !col.ReportsEnabled() {
				continue
			}
			if ds, ok := s.viewerDataset(ctx, col); ok {
				e.Payload.Items = append(e.Payload.Items, ds)
			}
		}
		return nil
	}, event.ListenerName("data.report.datasets"))
	s := New(kit)
	if err := aula.Handle(kit, aula.ReportQueryNamespace("data"), s.queryCollectionReport, event.ListenerName("data.report.query"), event.Isolate(false)); err != nil {
		return err
	}
	return aula.Handle(kit, aula.ReportSourceNamespace("data"), s.collectionReportSource, event.ListenerName("data.report.source"), event.Isolate(false))
}

// viewerDataset is a collection's dataset as the current administrator sees
// it: without hidden fields, and absent when the role may not list entries.
func (s *Service) viewerDataset(ctx context.Context, col *model.Collection) (aula.ReportDataset, bool) {
	acc := s.access(ctx, col)
	if !acc.Can(model.ActionList) {
		return aula.ReportDataset{}, false
	}
	ds := collectionDataset(col)
	ds.ViewerKey = acc.key(col)
	ds.Fields = slices.DeleteFunc(ds.Fields, func(f aula.ReportField) bool {
		return acc.hidden(f.Name) || f.Column == "title" && acc.titleHidden()
	})
	ds.Relations = slices.DeleteFunc(ds.Relations, func(r aula.ReportRelation) bool { return acc.hidden(r.Field) })
	sorted := strings.TrimPrefix(ds.DefaultSort, "-")
	if !slices.ContainsFunc(ds.Fields, func(f aula.ReportField) bool { return f.Name == sorted }) {
		ds.DefaultSort = "-created_at"
	}
	return ds, true
}

func collectionDataset(col *model.Collection) aula.ReportDataset {
	// Cache, snapshot and export identities must change even if another collection
	// reuses the slug or the database rounds schema update timestamps.
	schema, _ := json.Marshal(col.CollectionInput)
	ds := aula.ReportDataset{Key: "data." + col.Slug, Module: "data", Group: "data", Label: col.Name, Description: col.Description, Permission: entryListPermission, Revision: fmt.Sprintf("%d-%x", col.ID, sha256.Sum256(schema)), DefaultSort: "-created_at"}
	if col.Access.DataScopeEnabled {
		ds.DataScopeResource = "data.entry"
	}
	ds.Fields = []aula.ReportField{
		aula.ReportDimension("id", "id", "ID", "number"),
		aula.ReportDimension("status", "status", "Status", "enum"),
		aula.ReportDimension("created_at", "created_at", "Created at", "datetime"),
		aula.ReportDimension("updated_at", "updated_at", "Updated at", "datetime"),
	}
	ds.Fields[1].LabelKey = "cms.status"
	ds.Fields[2].LabelKey = "cms.created"
	for _, status := range []string{"draft", "published", "archived", "pending", "processed", "ignored"} {
		if validStatus(col, status) {
			ds.Fields[1].Options = append(ds.Fields[1].Options, aula.ReportOption{Value: status, Label: status, LabelKey: "cms.status." + status})
		}
	}
	sortField := aula.ReportDimension("sort", "sort", "Sort order", "number")
	sortField.DefaultVisible = false
	publishedAt := aula.ReportDimension("published_at", "published_at", "Published at", "datetime")
	publishedAt.DefaultVisible = false
	ds.Fields = append(ds.Fields, sortField, publishedAt)
	if _, custom := fieldMap(col.Fields)["title"]; !custom {
		ds.Fields = append(ds.Fields, aula.ReportDimension("title", "title", "Title", "string"))
	}
	for _, field := range col.Fields {
		var f aula.ReportField
		switch field.Type {
		case "number", "money":
			f = aula.ReportMeasure(field.Key, "", field.Label, field.Type, "sum", "avg", "min", "max", "count", "count_distinct")
			f.Role = "both"
		case "boolean":
			f = aula.ReportDimension(field.Key, "", field.Label, "bool")
		case "select":
			f = aula.ReportDimension(field.Key, "", field.Label, "enum")
			f.Dictionary = field.Dictionary
			for _, opt := range field.Options {
				f.Options = append(f.Options, aula.ReportOption{Value: opt.Value, Label: opt.Label, Tone: opt.Tone})
			}
		case "date", "datetime":
			f = aula.ReportDimension(field.Key, "", field.Label, field.Type)
		case "relation":
			// Expose the stored foreign key; the target's contents are only
			// reachable through a declared relation that checks its permission.
			f = aula.ReportDimension(field.Key, "", field.Label, "number")
			if r := field.Relation; r != nil && r.Collection != "" && r.Collection != col.Slug && !field.Multiple && (r.ValueField == "" || r.ValueField == "id") && !strings.Contains(field.Key, "__") {
				ds.Relations = append(ds.Relations, aula.ReportRelation{Key: field.Key, Label: field.Label, Field: field.Key, Target: "data." + r.Collection})
			}
		default:
			f = aula.ReportDimension(field.Key, "", field.Label, "string")
		}
		f.Description = field.Help
		f.DefaultVisible = field.ListVisible || field.Key == col.TitleField
		f.Filterable = field.Filterable || field.Indexed || field.Unique
		f.Sortable = scalar(field.Type)
		if !f.Filterable {
			f.Operators = nil
		}
		ds.Fields = append(ds.Fields, f)
	}
	for _, f := range ds.Fields {
		if f.Sortable && f.Name == strings.TrimPrefix(col.ListConfig.DefaultSort, "-") {
			ds.DefaultSort = col.ListConfig.DefaultSort
			break
		}
	}
	return ds
}

// Project the validated scalar types from the document. Bound JSON paths keep
// extraction independent of identifier quoting and support fields added after
// earlier entries were written, including during an index rebuild.
func documentProjection(dialect oro.Dialect, key, typ string) (oro.RawExpr, error) {
	data := dialect.QuoteIdent("data")
	var expr, guard string
	arg := "$." + key
	switch oro.NormalizeDialectName(dialect.Name()) {
	case oro.DialectSQLite:
		expr = "json_extract(" + data + ", ?)"
		t := "json_type(" + data + ", ?)"
		switch typ {
		case "date", "datetime":
			expr = "strftime('%Y-%m-%d %H:%M:%f', " + expr + ")"
		case "number", "money", "relation":
			guard = t + " IN ('integer', 'real')"
		case "boolean":
			guard = t + " IN ('true','false')"
		}
	case oro.DialectPgSQL:
		arg = key
		doc := "CAST(" + data + " AS jsonb)"
		expr = "(" + doc + " ->> CAST(? AS text))"
		t := "jsonb_typeof(" + doc + " -> CAST(? AS text))"
		switch typ {
		case "number", "money", "relation":
			guard = t + " = 'number'"
			expr = "CAST(" + expr + " AS NUMERIC)"
		case "boolean":
			guard = t + " = 'boolean'"
			expr = "CAST(" + expr + " AS BOOLEAN)"
		case "date", "datetime":
			// The silent SQL/JSON datetime conversion maps old incompatible
			// string values to NULL. PostgreSQL timestamps store microseconds.
			expr = "to_jsonb(regexp_replace(" + expr + ", '(\\.[0-9]{6})[0-9]+', '\\1'))"
			expr = "(jsonb_path_query_first(" + expr + ", '$.datetime()', '{}', true) #>> '{}')"
			if typ == "date" {
				expr = "CAST(" + expr + " AS DATE)"
			} else {
				expr = "CAST(" + expr + " AS TIMESTAMPTZ)"
			}
		}
	case oro.DialectMySQL:
		v := "JSON_EXTRACT(" + data + ", ?)"
		expr = "JSON_UNQUOTE(" + v + ")"
		switch typ {
		case "number", "money", "relation":
			guard = "JSON_TYPE(" + v + ") IN ('INTEGER','DOUBLE','DECIMAL','UNSIGNED INTEGER')"
			expr = "CAST(" + expr + " AS DECIMAL(65,15))"
		case "date":
			expr = "CAST(" + expr + " AS DATE)"
		case "datetime":
			expr = "CAST(REPLACE(TRIM(TRAILING 'Z' FROM " + expr + "), 'T', ' ') AS DATETIME(6))"
		case "boolean":
			guard = "JSON_TYPE(" + v + ") = 'BOOLEAN'"
			expr = "CASE " + expr + " WHEN 'true' THEN 1 WHEN 'false' THEN 0 END"
		}
	default:
		return oro.RawExpr{}, fmt.Errorf("unsupported CMS report dialect %q", dialect.Name())
	}
	args := []any{arg}
	if guard != "" {
		expr = "CASE WHEN " + guard + " THEN " + expr + " END"
		args = append(args, arg)
	}
	return oro.Raw(expr+" AS "+dialect.QuoteIdent(key), args...), nil
}

// collectionProjection returns the scoped document projection of an enabled,
// report-enabled collection, exposing each requested field under its name.
// When strict is true, unknown field names return 422; when false (report queries),
// names are treated as the required column set and merged with dataset defaults.
func (s *Service) collectionProjection(ctx context.Context, key string, names []string, strict bool) (*oro.DB, *oro.TableQuery, aula.ReportDataset, error) {
	slug, ok := strings.CutPrefix(key, "data.")
	missing := &aula.HTTPError{Status: 404, Code: "dataset_not_found", Message: "Report dataset not found"}
	if !ok || !slugPattern.MatchString(slug) {
		return nil, nil, aula.ReportDataset{}, missing
	}
	ctx, err := s.Kit.ReportContext(ctx)
	if err != nil {
		return nil, nil, aula.ReportDataset{}, err
	}
	if !s.Kit.ReportAllowed(ctx, entryListPermission) {
		return nil, nil, aula.ReportDataset{}, aula.ReportPermissionDenied(entryListPermission)
	}
	db := s.Kit.DB()
	if db == nil {
		return nil, nil, aula.ReportDataset{}, missing
	}
	col, err := db.Use[model.Collection]().Where("Slug", slug).Where("Enabled", true).Where("ReportEnabled", true).First(ctx)
	if err != nil {
		return nil, nil, aula.ReportDataset{}, err
	}
	if col == nil {
		return nil, nil, aula.ReportDataset{}, missing
	}
	source, err := s.ScopedEntries(ctx, col, false)
	if err != nil {
		return nil, nil, aula.ReportDataset{}, err
	}
	ds, visible := s.viewerDataset(ctx, col)
	if !visible {
		return nil, nil, aula.ReportDataset{}, denied(model.ActionList)
	}
	d, err := db.Dialect()
	if err != nil {
		return nil, nil, aula.ReportDataset{}, err
	}
	types := fieldMap(col.Fields)
	fields := ds.Fields
	if names != nil {
		fields = make([]aula.ReportField, 0, len(names)+2)
		seen := make(map[string]bool, len(names)+2)
		addByName := func(name string) error {
			if name == "" || seen[name] {
				return nil
			}
			i := slices.IndexFunc(ds.Fields, func(f aula.ReportField) bool { return f.Name == name })
			if i < 0 {
				if strict {
					return &aula.HTTPError{Status: 422, Code: "invalid_report_query", Message: "Unknown field " + name}
				}
				return nil
			}
			seen[name] = true
			fields = append(fields, ds.Fields[i])
			return nil
		}
		for _, name := range names {
			if err := addByName(name); err != nil {
				return nil, nil, aula.ReportDataset{}, err
			}
		}
		if !strict {
			_ = addByName("id")
			if defSort := strings.TrimPrefix(ds.DefaultSort, "-"); defSort != "" {
				_ = addByName(defSort)
			}
		}
	}
	selects := make([]any, 0, len(fields))
	for _, f := range fields {
		if f.Column != "" {
			selects = append(selects, oro.Raw(d.QuoteIdent(f.Column)+" AS "+d.QuoteIdent(f.Name)))
			continue
		}
		expr, err := documentProjection(d, f.Name, types[f.Name].Type)
		if err != nil {
			return nil, nil, aula.ReportDataset{}, err
		}
		selects = append(selects, expr)
	}
	return db, db.From(oro.Query(source.Select(selects...)).As("cms_report_entries")), ds, nil
}

func requiredCollectionFields(q aula.ReportQuery) []string {
	// Detail queries without explicit fields fall back to dataset DefaultVisible columns.
	if q.Mode != "summary" && len(q.Fields) == 0 {
		return nil
	}
	names := make([]string, 0, len(q.Fields)+len(q.GroupBy)+len(q.Metrics)+len(q.Filters)+len(q.AndFilters)+len(q.Sort)+len(q.Joins)+1)
	names = append(names, "id")
	names = append(names, q.Fields...)
	names = append(names, q.GroupBy...)
	for _, m := range q.Metrics {
		if m.Field != "" && m.Field != "*" {
			names = append(names, m.Field)
		}
	}
	for _, f := range q.Filters {
		names = append(names, f.Field)
	}
	for _, f := range q.AndFilters {
		names = append(names, f.Field)
	}
	for _, s := range q.Sort {
		names = append(names, strings.TrimPrefix(s, "-"))
	}
	for _, j := range q.Joins {
		names = append(names, j)
	}
	return names
}

func (s *Service) collectionReportSource(ctx context.Context, in aula.ReportSourceInput) (*aula.ReportSource, error) {
	if len(in.Fields) == 0 {
		return nil, &aula.HTTPError{Status: 422, Code: "invalid_report_query", Message: "Fields are required"}
	}
	_, query, _, err := s.collectionProjection(ctx, in.DatasetKey, in.Fields, true)
	if err != nil {
		return nil, err
	}
	return &aula.ReportSource{Query: query}, nil
}

func (s *Service) queryCollectionReport(ctx context.Context, q aula.ReportQuery) (*aula.ReportResult, error) {
	db, projection, ds, err := s.collectionProjection(ctx, q.DatasetKey, requiredCollectionFields(q), false)
	if err != nil {
		return nil, err
	}
	projection, ds, err = s.Kit.JoinReportRelations(ctx, db, "", projection, ds, q.Joins)
	if err != nil {
		return nil, err
	}
	return aula.QueryReportSource(ctx, db, projection, ds, q, "id")
}
