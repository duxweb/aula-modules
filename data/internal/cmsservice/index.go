package cmsservice

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
)

// Some drivers return their constraint error while scanning INSERT ... RETURNING.
func uniqueConflict(err error) bool {
	var sqlite interface{ Code() int }
	var pg interface{ SQLState() string }
	if errors.As(err, &sqlite) && (sqlite.Code() == 2067 || sqlite.Code() == 1555) || errors.As(err, &pg) && pg.SQLState() == "23505" {
		return true
	}
	return errors.Is(err, oro.ErrConflict) || strings.Contains(strings.ToLower(err.Error()), "duplicate entry")
}
func projectionSpec(fs []model.FieldSchema, uniqueOnly bool) map[string]string {
	out := map[string]string{}
	for _, f := range fs {
		if f.Unique || (!uniqueOnly && f.Indexed) {
			out[f.Key] = f.Type + ":" + strconv.FormatBool(f.Unique)
		}
	}
	return out
}
func projectionValue(f model.FieldSchema, v any) (column string, value any, e error) {
	switch f.Type {
	case "number", "money":
		n, e := numeric(v)
		return "ValNum", n, e
	case "date", "datetime":
		t, e := instant(v, f.Type == "date")
		return "ValTime", t, e
	case "boolean":
		b, e := boolValue(v)
		return "ValBool", b, e
	case "text", "multiselect", "select", "relation":
		if !strScalar(v) {
			break
		}
		str := fmt.Sprint(v)
		if utf8.RuneCountInString(str) > 255 {
			break
		}
		return "ValStr", str, nil
	}
	return "", nil, errors.New("Invalid indexed value or length exceeds 255 characters")
}
func (s *Service) project(ctx context.Context, tx *oro.DB, c *model.Collection, row *model.Entry) error {
	if _, e := tx.Use[model.EntryIndex]().Where("EntryID", row.ID).Delete(ctx); e != nil {
		return e
	}
	return s.addProjections(ctx, tx, c, row, false)
}
func (s *Service) addProjections(ctx context.Context, tx *oro.DB, c *model.Collection, row *model.Entry, rebuilding bool) error {
	var batch []*model.EntryIndex
	var batchUnique []bool
	for _, f := range c.Fields {
		v := row.Data[f.Key]
		if (!f.Indexed && !f.Unique) || emptyValue(v) {
			continue
		}
		values := []any{v}
		if f.Type == "multiselect" {
			var ok bool
			values, ok = sliceValue(v)
			if !ok {
				if rebuilding && !f.Unique {
					continue
				}
				return invalid(f.Key, "Expected a list of options")
			}
		}
		for _, item := range values {
			column, value, e := projectionValue(f, item)
			if e != nil {
				if rebuilding && !f.Unique {
					continue
				}
				return invalid(f.Key, e.Error())
			}
			idx := &model.EntryIndex{CollectionID: c.ID, EntryID: row.ID, FieldKey: f.Key}
			switch column {
			case "ValStr":
				idx.ValStr = value.(string)
			case "ValNum":
				n := value.(float64)
				if n == 0 {
					n = 0
				}
				idx.ValNum = &n
				value = n
			case "ValBool":
				b := value.(bool)
				idx.ValBool = &b
			case "ValTime":
				t := value.(time.Time)
				idx.ValTime = &t
				value = t.UTC().Format(time.RFC3339Nano)
			}
			if f.Unique {
				digest := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%v", c.ID, f.Key, value))))
				idx.UniqueValue = &digest
			}
			batch = append(batch, idx)
			batchUnique = append(batchUnique, f.Unique)
		}
	}
	if len(batch) == 0 {
		return nil
	}
	if len(batch) == 1 {
		if _, e := tx.Use[model.EntryIndex]().Create(ctx, batch[0]); e != nil {
			if batchUnique[0] && uniqueConflict(e) {
				return invalid(batch[0].FieldKey, "Value already exists")
			}
			return e
		}
		return nil
	}
	if _, e := tx.Use[model.EntryIndex]().CreateMany(ctx, batch); e != nil {
		if uniqueConflict(e) {
			for i, idx := range batch {
				if _, rowErr := tx.Use[model.EntryIndex]().Create(ctx, idx); rowErr != nil {
					if batchUnique[i] && uniqueConflict(rowErr) {
						return invalid(idx.FieldKey, "Value already exists")
					}
					return rowErr
				}
			}
			return nil
		}
		return e
	}
	return nil
}

// Reindex rebuilds a collection's projection atomically. Locking its schema serializes
// concurrent entry mutations and makes repeated or stale jobs use the current fields.
func (s *Service) Reindex(ctx context.Context, id uint64) error {
	return s.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		q := tx.Use[model.Collection]().Where("ID", id)
		c, e := q.LockForUpdate().First(ctx)
		if e != nil || c == nil {
			return e
		}
		if e = s.rebuild(ctx, tx, c); e != nil {
			return e
		}
		_, e = q.Update(ctx, oro.Map{"IndexPending": false})
		return e
	})
}
func (s *Service) rebuild(ctx context.Context, tx *oro.DB, c *model.Collection) error {
	if _, e := tx.Use[model.EntryIndex]().Where("CollectionID", c.ID).Delete(ctx); e != nil {
		return e
	}
	var cursor uint64
	for {
		rows, e := tx.Use[model.Entry]().Where("CollectionID", c.ID).Where(oro.Field("ID").Gt(cursor)).OrderBy("ID").Limit(200).Get(ctx)
		if e != nil {
			return e
		}
		if len(rows) == 0 {
			return nil
		}
		for _, row := range rows {
			cursor = row.ID
			if e = s.addProjections(ctx, tx, c, row, true); e != nil {
				return e
			}
			title := entryTitle(c, row.Data)
			if title != row.Title {
				if _, e = tx.Use[model.Entry]().Where("ID", row.ID).Update(ctx, oro.Map{"Title": title}); e != nil {
					return e
				}
			}
		}
	}
}
