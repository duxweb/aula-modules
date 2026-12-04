package cmsservice

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"strconv"
	"strings"

	"github.com/duxweb/aula-modules/data/internal/model"
)

// ParseEntryQuery reads Lumi's page/pageSize, sort and field[operator] query convention.
func ParseEntryQuery(v url.Values) EntryQuery {
	page, _ := strconv.Atoi(v.Get("page"))
	size, _ := strconv.Atoi(v.Get("pageSize"))
	if size == 0 {
		size, _ = strconv.Atoi(v.Get("page_size"))
	}
	q := EntryQuery{Page: page, PageSize: size, Status: v.Get("status"), Keyword: v.Get("keyword"), Sort: v.Get("sort"), Filters: map[string]any{}}
	for name, a := range v {
		name = strings.TrimSuffix(name, "[]")
		switch name {
		case "page", "pageSize", "page_size", "status", "keyword", "sort":
			continue
		case "keyword[like]":
			if len(a) > 0 {
				q.Keyword = a[0]
			}
			continue
		case "ids":
			// Lumi getMany resolves the selected values of a remote picker by id.
			q.Filters["id[in]"] = a
			if size == 0 {
				q.PageSize = len(a)
			}
			continue
		}
		if len(a) == 1 {
			if a[0] != "" {
				q.Filters[name] = a[0]
			}
		} else if len(a) > 1 {
			q.Filters[name] = a
		}
	}
	return q
}

// ReadEntryInput accepts the native FormPage's flat values as well as a headless client's data envelope.
func ReadEntryInput(body map[string]any) (EntryInput, error) {
	var in EntryInput
	data := maps.Clone(body)
	if value, ok := body["data"]; ok {
		inner, ok := value.(map[string]any)
		if !ok {
			return in, errors.New("data must be an object")
		}
		data = inner
	} else {
		for _, key := range []string{"id", "status", "sort", "created_at", "updated_at", "published_at", "collection_id", "collection_slug", "department_id", "owner_id", "submitted_ip"} {
			delete(data, key)
		}
	}
	cleanEntryFileLinks(data)
	in.Data = data
	if v, ok := body["status"]; ok {
		status, ok := v.(string)
		if !ok {
			return in, errors.New("invalid status")
		}
		in.Status = status
	}
	if raw, ok := body["sort"]; ok && raw != nil {
		b, err := json.Marshal(raw)
		if err != nil {
			return in, err
		}
		var n int
		if err = json.Unmarshal(b, &n); err != nil {
			return in, errors.New("sort must be an integer")
		}
		in.Sort = &n
	}
	return in, nil
}

func (s *Service) AdminEntry(ctx context.Context, row *model.Entry) map[string]any {
	if row == nil {
		return map[string]any{}
	}
	out := maps.Clone(map[string]any(row.Data))
	if out == nil {
		out = map[string]any{}
	}
	out["id"], out["status"], out["sort"] = row.ID, row.Status, row.Sort
	if _, ok := out["title"]; !ok {
		out["title"] = row.Title
	}
	out["created_at"], out["updated_at"] = row.CreatedAt, row.UpdatedAt
	if row.PublishedAt != nil {
		out["published_at"] = row.PublishedAt
	}
	return s.entryFiles(ctx, out, row.CollectionSlug, row.CollectionID, row.ID, false)
}
