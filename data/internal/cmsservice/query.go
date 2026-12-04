package cmsservice

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
)

func (s *Service) Entries(ctx context.Context, slug string, in EntryQuery) (EntryList, error) {
	ctx, e := s.authorize(ctx, "data.entry.list")
	if e != nil {
		return EntryList{}, e
	}
	c, e := enabledCollection(ctx, s.Kit.DB(), slug, false)
	if e != nil {
		return EntryList{}, e
	}
	return s.listEntries(ctx, c, in, false)
}
func (s *Service) PublicEntries(ctx context.Context, slug string, in EntryQuery) (EntryList, error) {
	c, e := s.PublicCollection(ctx, slug, false)
	if e != nil {
		return EntryList{}, e
	}
	return s.listEntries(ctx, c, in, true)
}
func awaitingIndex() error {
	return &aula.HTTPError{Status: 409, Code: "cms_reindex_pending", Message: "This model's indexes are being rebuilt"}
}
func filterParts(raw string) (key, op string) {
	key, op = "", "eq"
	if k, s, ok := strings.Cut(raw, "["); ok && strings.HasSuffix(s, "]") {
		return k, strings.TrimSuffix(s, "]")
	}
	return raw, op
}
func filterCondition(column, op string, value any) (oro.Condition, error) {
	f := oro.Field(column)
	switch op {
	case "eq", "=":
		return f.Eq(value), nil
	case "ne", "neq":
		return f.NotEq(value), nil
	case "gt":
		return f.Gt(value), nil
	case "gte":
		return f.Gte(value), nil
	case "lt":
		return f.Lt(value), nil
	case "lte":
		return f.Lte(value), nil
	case "contains", "like":
		return f.Like("%" + fmt.Sprint(value) + "%"), nil
	case "in":
		vs, ok := sliceValue(value)
		if ok {
			return f.In(vs...), nil
		}
	}
	return oro.Condition{}, invalid("filters", "Unknown filter operator")
}
func (s *Service) listEntries(ctx context.Context, c *model.Collection, in EntryQuery, public bool) (out EntryList, e error) {
	db := s.Kit.DB()
	q := db.Use[model.Entry]().Where("CollectionID", c.ID)
	fields := fieldMap(c.Fields)
	acc := Access{all: true}
	if public {
		q = q.Where("Status", "published")
	} else {
		acc = s.access(ctx, c)
		if !acc.Can(model.ActionList) {
			return out, denied(model.ActionList)
		}
		q, e = s.scope(ctx, c, q, false)
		if e != nil {
			return
		}
	}
	if in.Status != "" {
		if !validStatus(c, in.Status) {
			return out, invalid("status", "Unknown status")
		}
		q = q.Where("Status", in.Status)
	}
	// A field the viewer may not see cannot narrow or order the rows either,
	// since the result would reveal its values.
	indexed := func(f model.FieldSchema) bool {
		return (f.Indexed || f.Unique) && (!public || f.Public) && !acc.hidden(f.Key)
	}
	builtin := func(key string) string {
		if key == "title" && (fields["title"].Key != "" && c.TitleField != "title" || public && !fields[c.TitleField].Public || acc.titleHidden()) {
			return ""
		}
		return builtins[key]
	}
	if in.Keyword != "" {
		like := "%" + in.Keyword + "%"
		search := []any{}
		for _, key := range c.ListConfig.SearchFields {
			f := fields[key]
			if key != c.TitleField && indexed(f) {
				search = append(search, key)
			}
		}
		useTitle := (!public || fields[c.TitleField].Public) && !acc.titleHidden()
		if public && useTitle && c.IndexPending {
			return out, awaitingIndex()
		}
		if len(search) > 0 && c.IndexPending {
			return out, awaitingIndex()
		}
		sub := db.Use[model.EntryIndex]().Select("EntryID").Where("CollectionID", c.ID).Where(oro.Field("FieldKey").In(search...)).Where(oro.Field("ValStr").Like(like))
		q = q.WhereGroup(func(w *oro.WhereBuilder) {
			if useTitle {
				w.Where(oro.Field("Title").Like(like))
			}
			if len(search) > 0 {
				w.OrWhereIn("ID", oro.Query(sub))
			} else if !useTitle {
				w.Where(oro.Field("ID").Eq(0))
			}
		})
	}
	for raw, value := range in.Filters {
		key, op := filterParts(raw)
		if m, ok := value.(map[string]any); ok {
			v, ok := m["value"]
			if !ok {
				return out, invalid(key, "Expected a filter value")
			}
			op, _ = m["op"].(string)
			value = v
		}
		if vs, ok := sliceValue(value); ok && op == "eq" {
			op = "in"
			value = vs
		}
		if col := builtin(key); col != "" {
			if public && col == "Title" && c.IndexPending {
				return out, awaitingIndex()
			}
			cond, e := filterCondition(col, op, value)
			if e != nil {
				return out, e
			}
			q = q.Where(cond)
			continue
		}
		f := fields[key]
		if !indexed(f) {
			return out, invalid(raw, "Unknown or unindexed filter")
		}
		if c.IndexPending {
			return out, awaitingIndex()
		}
		input := []any{value}
		if op == "in" {
			if vs, ok := sliceValue(value); ok {
				input = vs
			} else if str, ok := value.(string); ok && str != "" {
				input = nil
				for _, part := range strings.Split(str, ",") {
					input = append(input, part)
				}
			} else {
				return out, invalid(key, "Expected a list of values")
			}
		}
		if len(input) == 0 {
			q = q.Where("ID", uint64(0))
			continue
		}
		if f.Type == "datetime" && op != "in" {
			if str, ok := input[0].(string); ok {
				if day, parseErr := time.Parse(time.DateOnly, str); parseErr == nil {
					next := day.AddDate(0, 0, 1)
					sub := db.Use[model.EntryIndex]().Select("EntryID").Where("CollectionID", c.ID).Where("FieldKey", key)
					switch op {
					case "eq", "=":
						sub = sub.Where(oro.Field("ValTime").Gte(day)).Where(oro.Field("ValTime").Lt(next))
					case "ne", "neq":
						sub = sub.Where(oro.Or(oro.Field("ValTime").Lt(day), oro.Field("ValTime").Gte(next)))
					case "gte", "lt":
						cond, e := filterCondition("ValTime", op, day)
						if e != nil {
							return out, e
						}
						sub = sub.Where(cond)
					case "lte":
						sub = sub.Where(oro.Field("ValTime").Lt(next))
					case "gt":
						sub = sub.Where(oro.Field("ValTime").Gte(next))
					default:
						return out, invalid("filters", "Unknown filter operator")
					}
					q = q.WhereIn("ID", oro.Query(sub))
					continue
				}
			}
		}
		var column string
		normalized := make([]any, 0, len(input))
		for _, v := range input {
			col, val, e := projectionValue(f, v)
			if e != nil {
				return out, invalid(key, e.Error())
			}
			column = col
			normalized = append(normalized, val)
		}
		if (op == "contains" || op == "like") && column != "ValStr" {
			return out, invalid(key, "Text filter requires a text field")
		}
		var operand any = normalized[0]
		if op == "in" {
			operand = normalized
		}
		cond, e := filterCondition(column, op, operand)
		if e != nil {
			return out, e
		}
		sub := db.Use[model.EntryIndex]().Select("EntryID").Where("CollectionID", c.ID).Where("FieldKey", key).Where(cond)
		q = q.WhereIn("ID", oro.Query(sub))
	}
	out.Total, e = q.Count(ctx)
	if e != nil {
		return
	}
	sort := in.Sort
	if sort == "" {
		sort = c.ListConfig.DefaultSort
	}
	if sort == "" {
		sort = "-id"
	}
	seen := map[string]bool{}
	for _, token := range strings.Split(sort, ",") {
		key := strings.TrimPrefix(token, "-")
		desc := strings.HasPrefix(token, "-")
		if name, direction, ok := strings.Cut(key, ":"); ok {
			key = name
			if !slices.Contains([]string{"asc", "desc", "ascend", "descend"}, direction) {
				return out, invalid("sort", "Unknown sort direction")
			}
			desc = strings.HasPrefix(direction, "desc")
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		col := builtin(key)
		if public && col == "Title" && c.IndexPending {
			return out, awaitingIndex()
		}
		if col == "" {
			f := fields[key]
			if !indexed(f) || !scalar(f.Type) {
				// A default sort the reader may not use is skipped rather than refused.
				if in.Sort == "" && (public || acc.hidden(key) || key == "title" && acc.titleHidden()) {
					continue
				}
				return out, invalid("sort", "Unknown or unindexed sort field")
			}
			if c.IndexPending {
				return out, awaitingIndex()
			}
			idxCol := "ValStr"
			switch f.Type {
			case "number", "money":
				idxCol = "ValNum"
			case "date", "datetime":
				idxCol = "ValTime"
			case "boolean":
				idxCol = "ValBool"
			}
			alias := fmt.Sprintf("cms_sort_%d", len(seen))
			sub := db.Use[model.EntryIndex]().Select("EntryID", oro.As(idxCol, "sort_value")).Where("CollectionID", c.ID).Where("FieldKey", key)
			q = q.LeftJoin(oro.Query(sub).As(alias), func(j *oro.Join) { j.OnColumn(db.TableName("data_entries")+".id", alias+".entry_id") })
			col = alias + ".sort_value"
			q = q.OrderByRaw("CASE WHEN " + col + " IS NULL THEN 1 ELSE 0 END")
		}
		if desc {
			q = q.OrderByDesc(col)
		} else {
			q = q.OrderBy(col)
		}
	}
	if !seen["id"] {
		q = q.OrderBy("ID")
	}
	size, offset := pageBounds(in.Page, in.PageSize, c.ListConfig.PageSize)
	out.Items, e = q.Limit(size).Offset(offset).Get(ctx)
	if e == nil {
		for i, row := range out.Items {
			out.Items[i] = acc.view(entryView(c, row, public))
		}
	}
	return
}
