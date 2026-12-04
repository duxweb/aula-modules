package cmsservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
)

var phonePattern = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{4,22}[0-9]$`)

func numeric(v any) (float64, error) {
	switch x := v.(type) {
	case int:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case uint64:
		return float64(x), nil
	case float64:
		if !math.IsInf(x, 0) && !math.IsNaN(x) {
			return x, nil
		}
	case json.Number, string:
		n, e := strconv.ParseFloat(fmt.Sprint(x), 64)
		if e == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return n, nil
		}
	}
	return 0, errors.New("Enter a valid number")
}
func boolValue(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		switch strings.ToLower(x) {
		case "true", "1":
			return true, nil
		case "false", "0":
			return false, nil
		}
	}
	return false, errors.New("Enter a boolean value")
}
func instant(v any, date bool) (time.Time, error) {
	s, ok := v.(string)
	if ok {
		if date {
			if t, e := time.Parse(time.DateOnly, s); e == nil {
				return t, nil
			}
		}
		if t, e := time.Parse(time.RFC3339Nano, s); e == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, errors.New("Enter a valid ISO date or date-time")
}
func sliceValue(v any) ([]any, bool) {
	if vs, ok := v.([]any); ok {
		return vs, true
	}
	r := reflect.ValueOf(v)
	if !r.IsValid() || r.Kind() != reflect.Slice {
		return nil, false
	}
	out := make([]any, r.Len())
	for i := range out {
		out[i] = r.Index(i).Interface()
	}
	return out, true
}
func emptyValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	if a, ok := sliceValue(v); ok {
		return len(a) == 0
	}
	return false
}
func same(a, b any) bool { return strScalar(a) && strScalar(b) && fmt.Sprint(a) == fmt.Sprint(b) }
func conditionMatches(c *model.Condition, data model.Document) bool {
	if c == nil {
		return true
	}
	v := data[c.Field]
	switch c.Op {
	case "eq":
		return same(v, c.Value)
	case "ne", "neq":
		return !same(v, c.Value)
	case "empty":
		return emptyValue(v)
	case "exists", "not_empty":
		return !emptyValue(v)
	case "truthy":
		return !emptyValue(v) && v != false
	case "falsy":
		return emptyValue(v) || v == false
	case "contains":
		if a, ok := sliceValue(v); ok {
			for _, x := range a {
				if same(x, c.Value) {
					return true
				}
			}
			return false
		}
		s, ok := v.(string)
		return ok && strings.Contains(s, fmt.Sprint(c.Value))
	case "in", "not_in":
		a, _ := sliceValue(c.Value)
		for _, x := range a {
			if same(v, x) {
				return c.Op == "in"
			}
		}
		return c.Op == "not_in"
	}
	a, e := numeric(v)
	b, e2 := numeric(c.Value)
	if e != nil || e2 != nil {
		return false
	}
	switch c.Op {
	case "gt":
		return a > b
	case "gte":
		return a >= b
	case "lt":
		return a < b
	case "lte":
		return a <= b
	}
	return false
}
func publicFieldExposed(f model.FieldSchema) bool {
	if !f.Public {
		return false
	}
	if f.Type == "relation" && f.Relation != nil && f.Relation.Resource != "" {
		return false
	}
	return true
}

func (s *Service) validateData(ctx context.Context, tx *oro.DB, fields []model.FieldSchema, data model.Document, public bool, prefix string) (model.Document, error) {
	raw := model.Document{}
	out := model.Document{}
	messages := map[string]string{}
	for _, f := range fields {
		if public && !publicFieldExposed(f) {
			continue
		}
		v, ok := data[f.Key]
		if !ok {
			v = f.Default
		}
		raw[f.Key] = v
	}
	all := fieldMap(fields)
	for k := range data {
		if _, ok := all[k]; !ok && !public && k != "title" {
			messages[prefix+k] = "Unknown field"
		}
	}
	visible := func(f model.FieldSchema) bool {
		for f.VisibleWhen != nil {
			if !conditionMatches(f.VisibleWhen, raw) {
				return false
			}
			f = all[f.VisibleWhen.Field]
		}
		return true
	}
	for _, f := range fields {
		if (public && !publicFieldExposed(f)) || !visible(f) {
			continue
		}
		v := raw[f.Key]
		if emptyValue(v) {
			if f.Required {
				messages[prefix+f.Key] = "This field is required"
			}
			continue
		}
		if f.Type == "repeater" {
			rows, ok := sliceValue(v)
			if !ok || len(rows) > 1000 || (f.Max > 0 && len(rows) > f.Max) {
				messages[prefix+f.Key] = "Invalid number of rows"
				continue
			}
			items := make([]model.Document, 0, len(rows))
			for i, row := range rows {
				key := fmt.Sprintf("%s%s.%d", prefix, f.Key, i)
				doc, ok := row.(map[string]any)
				if !ok {
					if d, yes := row.(model.Document); yes {
						doc = d
						ok = true
					}
				}
				if !ok {
					messages[key] = "Expected a row object"
					continue
				}
				item, e := s.validateData(ctx, tx, f.Subfields, doc, public, key+".")
				if fe, ok := e.(*aula.FieldError); ok {
					for k, msg := range fe.Fields {
						messages[k] = msg
					}
				} else if e != nil {
					return nil, e
				}
				items = append(items, item)
			}
			out[f.Key] = items
			continue
		}
		clean, e := s.fieldValue(ctx, tx, f, v, public)
		if e != nil {
			messages[prefix+f.Key] = e.Error()
		} else {
			out[f.Key] = clean
		}
	}
	if len(messages) > 0 {
		return nil, aula.FieldErrors("Invalid entry", messages)
	}
	return out, nil
}
func valueRange(f model.FieldSchema, n float64) error {
	if f.Validation.Min != nil && n < *f.Validation.Min {
		return fmt.Errorf("Minimum is %g", *f.Validation.Min)
	}
	if f.Validation.Max != nil && n > *f.Validation.Max {
		return fmt.Errorf("Maximum is %g", *f.Validation.Max)
	}
	return nil
}
func (s *Service) fieldValue(ctx context.Context, tx *oro.DB, f model.FieldSchema, v any, public bool) (any, error) {
	switch f.Type {
	case "text", "textarea", "richtext":
		str, ok := v.(string)
		if !ok {
			return nil, errors.New("Enter text")
		}
		if err := valueRange(f, float64(utf8.RuneCountInString(str))); err != nil {
			return nil, err
		}
		switch f.Validation.Format {
		case "email":
			addr, e := mail.ParseAddress(str)
			if e != nil || addr.Address != str {
				return nil, errors.New("Enter a valid email address")
			}
		case "phone":
			if !phonePattern.MatchString(str) {
				return nil, errors.New("Enter a valid phone number")
			}
		case "url":
			if !validURL(str) {
				return nil, errors.New("Enter an HTTP or HTTPS URL")
			}
		}
		if f.Validation.Pattern != "" {
			matched, e := regexp.MatchString(f.Validation.Pattern, str)
			if e != nil || !matched {
				return nil, errors.New("Value does not match the required pattern")
			}
		}
		return str, nil
	case "number", "money":
		n, e := numeric(v)
		if e != nil {
			return nil, e
		}
		if e = valueRange(f, n); e != nil {
			return nil, e
		}
		if f.Precision > 0 {
			rounded := strconv.FormatFloat(n, 'f', f.Precision, 64)
			check, _ := strconv.ParseFloat(rounded, 64)
			if check != n {
				return nil, fmt.Errorf("Use at most %d decimal places", f.Precision)
			}
		}
		return n, nil
	case "boolean":
		return boolValue(v)
	case "date", "datetime":
		t, e := instant(v, f.Type == "date")
		if e != nil {
			return nil, e
		}
		if f.Type == "date" {
			return t.Format(time.DateOnly), nil
		}
		return t.Format(time.RFC3339Nano), nil
	case "select":
		return s.optionValue(ctx, f, v)
	case "multiselect":
		a, ok := sliceValue(v)
		if !ok || len(a) > 1000 {
			return nil, errors.New("Expected a list of options")
		}
		out := make([]any, 0, len(a))
		seen := map[string]bool{}
		for _, v := range a {
			option, e := s.optionValue(ctx, f, v)
			if e != nil {
				return nil, e
			}
			k := fmt.Sprint(option)
			if !seen[k] {
				seen[k] = true
				out = append(out, option)
			}
		}
		return out, nil
	case "relation":
		return s.relationValue(ctx, tx, f, v, public)
	case "file", "image":
		if a, ok := sliceValue(v); ok {
			if (!f.Multiple && len(a) > 1) || len(a) > 100 || (f.Max > 0 && len(a) > f.Max) {
				return nil, errors.New("Invalid number of files")
			}
			out := make([]any, 0, len(a))
			for _, value := range a {
				file, e := fileValue(value)
				if e != nil {
					return nil, e
				}
				out = append(out, file)
			}
			return out, nil
		}
		return fileValue(v)
	}
	return nil, errors.New("Unknown field type")
}
func fileValue(v any) (any, error) {
	if str, ok := v.(string); ok && str != "" && len(str) <= 2048 {
		if !strings.ContainsAny(str, "\\\n\r\t") && (strings.HasPrefix(str, "/") && !strings.HasPrefix(str, "//") || validURL(str) || keyPattern.MatchString(str)) {
			return str, nil
		}
	}
	if obj, ok := v.(map[string]any); ok {
		clean := map[string]any{}
		for _, key := range []string{"id", "name", "url", "type", "size", "path", "media_kind", "alt", "thumbnail"} {
			value, ok := obj[key]
			if !ok {
				continue
			}
			if !strScalar(value) {
				return nil, errors.New("Invalid attachment metadata")
			}
			if key == "url" || key == "path" || key == "thumbnail" {
				if _, e := fileValue(fmt.Sprint(value)); e != nil {
					return nil, e
				}
			}
			clean[key] = value
		}
		if clean["id"] != nil || clean["url"] != nil || clean["path"] != nil {
			return clean, nil
		}
	}
	return nil, errors.New("Select a valid file")
}
func (s *Service) optionValue(ctx context.Context, f model.FieldSchema, v any) (any, error) {
	if strScalar(v) {
		if f.Dictionary != "" {
			ok, e := s.Kit.Dictionaries().Has(ctx, f.Dictionary, fmt.Sprint(v))
			if e != nil {
				return nil, e
			}
			if ok {
				return fmt.Sprint(v), nil
			}
		} else {
			for _, o := range f.Options {
				if same(o.Value, v) {
					return o.Value, nil
				}
			}
		}
	}
	return nil, errors.New("Select an available option")
}
func (s *Service) relationValue(ctx context.Context, tx *oro.DB, f model.FieldSchema, v any, public bool) (any, error) {
	missing := errors.New("Select an available related record")
	id, e := strconv.ParseUint(fmt.Sprint(v), 10, 64)
	if e != nil || id == 0 || f.Relation == nil {
		return nil, missing
	}
	if f.Relation.Collection != "" {
		target, e := tx.Use[model.Collection]().Where("Slug", f.Relation.Collection).Where("Enabled", true).First(ctx)
		if e != nil {
			return nil, e
		}
		if target == nil {
			return nil, missing
		}
		q := tx.Use[model.Entry]().Where("CollectionID", target.ID).Where("ID", id)
		if public {
			if !target.Access.PublicRead {
				return nil, missing
			}
			q = q.Where("Status", "published")
		} else {
			if !s.Kit.ReportAllowed(ctx, "data.entry.list") {
				return nil, missing
			}
			q, e = s.scope(ctx, target, q, false)
			if e != nil {
				return nil, missing
			}
		}
		count, e := q.Count(ctx)
		if e != nil {
			return nil, e
		}
		if count == 0 {
			return nil, missing
		}
		return id, nil
	}
	if public {
		return nil, missing
	}
	info, e := s.Kit.Tools().Get("admin.api.get")
	if e != nil {
		return nil, missing
	}
	raw, _ := json.Marshal(aula.AdminAPIGetInput{Path: "/api/admin/" + f.Relation.Resource + "/" + url.PathEscape(strconv.FormatUint(id, 10))})
	response, e := info.Invoke(ctx, raw)
	var out aula.AdminAPIResponse
	if e != nil || json.Unmarshal(response, &out) != nil || !out.OK {
		return nil, missing
	}
	return id, nil
}
