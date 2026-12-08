package cmsservice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"sort"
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
	resourceCache := map[string]map[uint64]map[string]any{}
	for _, column := range col.ListColumns() {
		if column.Visible != nil && !*column.Visible {
			continue
		}
		f := fields[column.Key]
		switch f.Type {
		case "relation":
			if err := s.relationLabels(ctx, rows, f, resourceCache); err != nil {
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
func (s *Service) relationLabels(ctx context.Context, rows []map[string]any, field model.FieldSchema, resourceCache map[string]map[uint64]map[string]any) error {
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
		cached := resourceCache[rel.Resource]
		if cached == nil {
			cached = make(map[uint64]map[string]any, len(ids))
			resourceCache[rel.Resource] = cached
		}
		missing := make([]uint64, 0, len(ids))
		for id := range ids {
			if _, ok := cached[id]; !ok {
				missing = append(missing, id)
			}
		}
		sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })

		// Batch-fetch via list endpoint with ?ids= when resolving multiple missing IDs.
		if len(missing) > 1 {
			idParts := make([]string, len(missing))
			for i, id := range missing {
				idParts[i] = strconv.FormatUint(id, 10)
			}
			batchReq, _ := json.Marshal(aula.AdminAPIGetInput{
				Path: "/api/admin/" + rel.Resource,
				Query: map[string]string{
					"ids":      strings.Join(idParts, ","),
					"pageSize": strconv.Itoa(len(missing)),
				},
			})
			if response, err := info.Invoke(ctx, batchReq); err == nil {
				var result aula.AdminAPIResponse
				if json.Unmarshal(response, &result) == nil && result.OK {
					for _, rec := range extractRelationRecords(result.Body) {
						if recID, ok := extractRelationRecordID(rec); ok && ids[recID] {
							cached[recID] = rec
						}
					}
				}
			}
		}

		// Fall back to authenticated show route only for IDs not satisfied by batch/cache.
		for _, id := range missing {
			if _, ok := cached[id]; ok {
				continue
			}
			request, _ := json.Marshal(aula.AdminAPIGetInput{Path: "/api/admin/" + rel.Resource + "/" + strconv.FormatUint(id, 10)})
			response, err := info.Invoke(ctx, request)
			var result aula.AdminAPIResponse
			if err != nil || json.Unmarshal(response, &result) != nil || !result.OK {
				cached[id] = nil
				continue
			}
			record, _ := result.Body.(map[string]any)
			if inner, ok := record["data"].(map[string]any); ok {
				record = inner
			}
			cached[id] = record
		}

		fields := []string{rel.LabelField}
		if rel.LabelField == "" {
			fields = []string{"title", "name", "label"}
		}
		for id := range ids {
			record := cached[id]
			if record == nil {
				continue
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

func extractRelationRecords(body any) []map[string]any {
	var rawList []any
	switch v := body.(type) {
	case []any:
		rawList = v
	case map[string]any:
		switch d := v["data"].(type) {
		case []any:
			rawList = d
		case map[string]any:
			if items, ok := d["items"].([]any); ok {
				rawList = items
			} else if rows, ok := d["rows"].([]any); ok {
				rawList = rows
			}
		}
	}
	if len(rawList) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(rawList))
	for _, item := range rawList {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func extractRelationRecordID(record map[string]any) (uint64, bool) {
	raw, ok := record["id"]
	if !ok || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case float64:
		if v > 0 {
			return uint64(v), true
		}
	case int64:
		if v > 0 {
			return uint64(v), true
		}
	case uint64:
		if v > 0 {
			return v, true
		}
	case string:
		if id, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil && id > 0 {
			return id, true
		}
	}
	return 0, false
}
