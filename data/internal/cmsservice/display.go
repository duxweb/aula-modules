package cmsservice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
)

// AdminList retains the editable values and adds cell labels to the current page.
func (s *Service) AdminList(ctx context.Context, slug string, in EntryQuery) ([]map[string]any, int64, error) {
	ctx, err := s.authorize(ctx, "data.entry.list")
	if err != nil {
		return nil, 0, err
	}
	col, err := enabledCollection(ctx, s.Kit.DB(), slug, false)
	if err != nil {
		return nil, 0, err
	}
	result, err := s.listEntries(ctx, col, in, false)
	if err != nil {
		return nil, 0, err
	}
	rows := make([]map[string]any, 0, len(result.Items))
	for _, entry := range result.Items {
		rows = append(rows, s.AdminEntry(ctx, entry))
	}
	if len(rows) == 0 {
		return rows, result.Total, nil
	}
	fields := fieldMap(col.Fields)
	for _, column := range col.ListColumns() {
		if column.Visible != nil && !*column.Visible {
			continue
		}
		f := fields[column.Key]
		switch f.Type {
		case "relation":
			if err := s.relationLabels(ctx, rows, f); err != nil {
				return nil, 0, err
			}
		case "file", "image":
			for i, row := range rows {
				label, image := attachmentDisplay(row[f.Key])
				row[f.ListLabelKey()] = label
				if f.Type == "image" {
					row[f.ListImageKey()] = s.listImage(ctx, image, result.Items[i], f.Key)
				}
			}
		case "repeater":
			for _, row := range rows {
				values, _ := sliceValue(row[f.Key])
				row[f.ListLabelKey()] = len(values)
			}
		}
	}
	return rows, result.Total, nil
}

func attachmentDisplay(value any) (string, string) {
	files, ok := sliceValue(value)
	if !ok {
		files = []any{value}
	}
	names := make([]string, 0, len(files))
	firstImage := ""
	for _, file := range files {
		var name, src string
		switch v := file.(type) {
		case string:
			src = v
		case map[string]any:
			name, _ = v["name"].(string)
			src, _ = v["thumbnail"].(string)
			if src == "" {
				src, _ = v["url"].(string)
			}
			if src == "" {
				src, _ = v["path"].(string)
			}
			if name == "" && src == "" && v["id"] != nil {
				name = fmt.Sprint(v["id"])
			}
		}
		if src != "" && name == "" {
			if u, e := url.Parse(src); e == nil && u.Path != "" {
				name = path.Base(u.Path)
			}
		}
		if name != "" {
			names = append(names, name)
		}
		if firstImage == "" {
			firstImage = src
		}
	}
	return strings.Join(names, ", "), firstImage
}

// Batch content references under the target collection's own read scope. A missing
// or inaccessible target keeps its stored id, which already belongs to the source row.
func (s *Service) relationLabels(ctx context.Context, rows []map[string]any, field model.FieldSchema) error {
	rel := field.Relation
	if rel == nil {
		return nil
	}
	ids := map[uint64]bool{}
	for _, row := range rows {
		id, e := strconv.ParseUint(fmt.Sprint(row[field.Key]), 10, 64)
		if e == nil && id != 0 {
			ids[id] = true
		}
	}
	if len(ids) == 0 {
		return nil
	}
	labels := map[uint64]string{}
	slug := rel.Collection
	if resource := strings.Split(rel.Resource, "/"); len(resource) == 3 && resource[0] == "data" && resource[2] == "entries" {
		slug = resource[1]
	}
	if slug != "" {
		db := s.Kit.DB()
		target, e := db.Use[model.Collection]().Where("Slug", slug).Where("Enabled", true).First(ctx)
		if e != nil {
			return e
		}
		if target == nil {
			return nil
		}
		q, e := s.ScopedEntries(ctx, target, false)
		if e != nil {
			return e
		}
		keys := make([]any, 0, len(ids))
		for id := range ids {
			keys = append(keys, id)
		}
		entries, e := q.Where(oro.Field("ID").In(keys...)).Get(ctx)
		if e != nil {
			return e
		}
		acc := s.access(ctx, target)
		for _, entry := range entries {
			doc := acc.view(entryView(target, entry, false))
			value := any(doc.Title)
			if rel.LabelField != "" && rel.LabelField != "title" {
				value = doc.Data[rel.LabelField]
			}
			if strScalar(value) {
				labels[entry.ID] = fmt.Sprint(value)
			}
		}
	} else if rel.Resource != "" {
		info, e := s.Kit.Tools().Get("admin.api.get")
		if e != nil {
			return e
		}
		for id := range ids {
			// A resource may have independent detail ACLs. Use its authenticated show route.
			request, _ := json.Marshal(aula.AdminAPIGetInput{Path: "/api/admin/" + rel.Resource + "/" + strconv.FormatUint(id, 10)})
			response, e := info.Invoke(ctx, request)
			var result aula.AdminAPIResponse
			if e != nil || json.Unmarshal(response, &result) != nil || !result.OK {
				continue
			}
			record, _ := result.Body.(map[string]any)
			if inner, ok := record["data"].(map[string]any); ok {
				record = inner
			}
			fields := []string{rel.LabelField}
			if rel.LabelField == "" {
				fields = []string{"title", "name", "label"}
			}
			for _, key := range fields {
				if v := record[key]; strScalar(v) {
					labels[id] = fmt.Sprint(v)
					break
				}
			}
		}
	}
	for _, row := range rows {
		id, e := strconv.ParseUint(fmt.Sprint(row[field.Key]), 10, 64)
		if label := labels[id]; e == nil && label != "" {
			row[field.ListLabelKey()] = label
		}
	}
	return nil
}
