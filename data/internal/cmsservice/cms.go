package cmsservice

import (
	"context"
	"reflect"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
)

type Service struct{ Kit *aula.Kit }

func New(k *aula.Kit) *Service { return &Service{Kit: k} }

type CollectionQuery struct {
	Keyword  string `json:"keyword,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
}
type CollectionList struct {
	Items []*model.Collection `json:"items"`
	Total int64               `json:"total"`
}
type EntryQuery struct {
	Keyword  string         `json:"keyword,omitempty"`
	Status   string         `json:"status,omitempty"`
	Sort     string         `json:"sort,omitempty"`
	Page     int            `json:"page,omitempty"`
	PageSize int            `json:"page_size,omitempty"`
	Filters  map[string]any `json:"filters,omitempty"`
}
type EntryList struct {
	Items []*model.Entry `json:"items"`
	Total int64          `json:"total"`
}
type EntryInput struct {
	Status string         `json:"status,omitempty"`
	Data   map[string]any `json:"data,omitempty"`
	Sort   *int           `json:"sort,omitempty"`
}

func missing() error {
	return &aula.HTTPError{Status: 404, Code: "cms_not_found", Message: "Content not found"}
}
func (s *Service) authorize(ctx context.Context, perms ...string) (context.Context, error) {
	ctx, e := s.Kit.ReportContext(ctx)
	if e != nil {
		return nil, e
	}
	for _, p := range perms {
		if s.Kit.ReportAllowed(ctx, p) {
			return ctx, nil
		}
	}
	return nil, aula.ReportPermissionDenied(strings.Join(perms, " / "))
}
func pageBounds(page, size, def int) (int, int) {
	if size <= 0 {
		size = def
	}
	if size <= 0 {
		size = 20
	}
	size = min(size, 200)
	page = min(max(page, 1), 10000000)
	return size, (page - 1) * size
}
func (s *Service) Collections(ctx context.Context, in CollectionQuery) (out CollectionList, e error) {
	ctx, e = s.authorize(ctx, "data.collection.list")
	if e != nil {
		return
	}
	q := s.Kit.DB().Use[model.Collection]()
	if in.Keyword != "" {
		like := "%" + in.Keyword + "%"
		q = q.Where(oro.Or(oro.Field("Name").Like(like), oro.Field("Slug").Like(like)))
	}
	if in.Kind != "" {
		q = q.Where("Kind", in.Kind)
	}
	out.Total, e = q.Count(ctx)
	if e != nil {
		return
	}
	size, offset := pageBounds(in.Page, in.PageSize, 20)
	out.Items, e = q.OrderByDesc("ID").Offset(offset).Limit(size).Get(ctx)
	return
}
func (s *Service) Collection(ctx context.Context, id uint64) (*model.Collection, error) {
	ctx, e := s.authorize(ctx, "data.collection.show", "data.collection.list", "data.collection.edit", "data.collection.reindex")
	if e != nil {
		return nil, e
	}
	c, e := s.Kit.DB().Use[model.Collection]().Where("ID", id).First(ctx)
	if e == nil && c == nil {
		e = missing()
	}
	return c, e
}
func (s *Service) CollectionBySlug(ctx context.Context, slug, permission string) (*model.Collection, error) {
	ctx, e := s.authorize(ctx, permission)
	if e != nil {
		return nil, e
	}
	return enabledCollection(ctx, s.Kit.DB(), slug, false)
}
func enabledCollection(ctx context.Context, db *oro.DB, slug string, lock bool) (*model.Collection, error) {
	if db == nil {
		return nil, &aula.HTTPError{Status: 503, Code: "cms_unavailable", Message: "Content database is unavailable"}
	}
	q := db.Use[model.Collection]().Where("Slug", slug).Where("Enabled", true)
	if lock {
		q = q.LockForUpdate()
	}
	c, e := q.First(ctx)
	if e == nil && c == nil {
		e = missing()
	}
	return c, e
}
func (s *Service) PublicCollection(ctx context.Context, slug string, submit bool) (*model.Collection, error) {
	c, e := enabledCollection(ctx, s.Kit.DB(), slug, false)
	if e != nil {
		return nil, e
	}
	if !allowedPublic(c, submit) {
		return nil, missing()
	}
	return c, nil
}
func allowedPublic(c *model.Collection, submit bool) bool {
	if submit {
		return c.Kind == "form" && c.Access.PublicSubmit
	}
	return c.Access.PublicRead
}
func collectionValues(d model.CollectionInput) oro.Map {
	return oro.Map{"Slug": d.Slug, "Name": d.Name, "Kind": d.Kind, "Icon": d.Icon, "Description": d.Description, "TitleField": d.TitleField, "Fields": d.Fields, "ListConfig": d.ListConfig, "Access": d.Access, "Publish": d.Publish, "Hooks": d.Hooks, "Enabled": *d.Enabled, "ReportEnabled": *d.ReportEnabled, "MentionEnabled": *d.MentionEnabled}
}
func (s *Service) SaveCollection(ctx context.Context, id uint64, in model.CollectionInput) (*model.Collection, error) {
	perm := "data.collection.create"
	if id != 0 {
		perm = "data.collection.edit"
	}
	ctx, e := s.authorize(ctx, perm)
	if e != nil {
		return nil, e
	}
	if e = ValidateCollection(&in); e != nil {
		return nil, e
	}
	var out *model.Collection
	var queue bool
	e = s.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		q := tx.Use[model.Collection]()
		if id == 0 {
			out, e = q.Create(ctx, &model.Collection{CollectionInput: in})
			return e
		}
		old, e := q.Where("ID", id).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		if old == nil {
			return missing()
		}
		entries := tx.Use[model.Entry]().Where("CollectionID", id)
		count, e := entries.Count(ctx)
		if e != nil {
			return e
		}
		if count != 0 && old.Kind != in.Kind {
			return invalid("kind", "Changing the kind requires an empty model")
		}
		values := collectionValues(in)
		idxChanged := !reflect.DeepEqual(projectionSpec(old.Fields, false), projectionSpec(in.Fields, false))
		uniqueChanged := !reflect.DeepEqual(projectionSpec(old.Fields, true), projectionSpec(in.Fields, true))
		queue = count > 0 && (old.IndexPending || idxChanged || old.TitleField != in.TitleField)
		values["IndexPending"] = queue
		if _, e = q.Where("ID", id).Update(ctx, values); e != nil {
			return e
		}
		if old.Slug != in.Slug {
			if _, e = entries.Update(ctx, oro.Map{"CollectionSlug": in.Slug}); e != nil {
				return e
			}
			if e = renameRelationTargets(ctx, tx, old.Slug, in.Slug); e != nil {
				return e
			}
		}
		out, e = q.Where("ID", id).First(ctx)
		if e != nil {
			return e
		}
		// Historical values must satisfy a new uniqueness rule before it becomes active.
		if uniqueChanged && count > 0 {
			if e = s.rebuild(ctx, tx, out); e != nil {
				return e
			}
			queue = false
			out.IndexPending = false
			_, e = q.Where("ID", id).Update(ctx, oro.Map{"IndexPending": false})
		}
		return e
	})
	if e != nil {
		if uniqueConflict(e) {
			other, lookup := s.Kit.DB().Use[model.Collection]().Where("Slug", in.Slug).First(ctx)
			if lookup == nil && other != nil && other.ID != id {
				return nil, invalid("slug", "Slug is already in use")
			}
		}
		return nil, e
	}
	if queue {
		e = s.queueReindex(ctx, id)
	}
	return out, e
}
func (s *Service) DeleteCollection(ctx context.Context, id uint64) error {
	ctx, e := s.authorize(ctx, "data.collection.delete")
	if e != nil {
		return e
	}
	return s.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		q := tx.Use[model.Collection]().Where("ID", id)
		c, e := q.LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		if c == nil {
			return missing()
		}
		candidates := tx.Use[model.Entry]().Select("ID", "Data").Where("CollectionID", id).Where(oro.Field("Data").Like("%/api/data/%"))
		for rows, err := range candidates.ChunkByIDSeq(ctx, 100) {
			if err != nil {
				return err
			}
			for _, row := range rows {
				if err = s.retireUploads(ctx, tx, id, row.Data, nil); err != nil {
					return err
				}
			}
		}
		if _, e = tx.Use[model.EntryIndex]().Where("CollectionID", id).Delete(ctx); e != nil {
			return e
		}
		if _, e = tx.Use[model.Entry]().Where("CollectionID", id).Delete(ctx); e != nil {
			return e
		}
		_, e = q.Delete(ctx)
		return e
	})
}
func (s *Service) scope(ctx context.Context, c *model.Collection, q *oro.ModelQuery[model.Entry], write bool) (*oro.ModelQuery[model.Entry], error) {
	if q, ok := s.access(ctx, c).restrictScope(q, write); ok {
		return q, nil
	}
	if !c.Access.DataScopeEnabled {
		return q, nil
	}
	return aula.ScopedQuery(s.Kit, ctx, "data.entry", q, write)
}
func (s *Service) ScopedEntries(ctx context.Context, c *model.Collection, write bool) (*oro.ModelQuery[model.Entry], error) {
	perm := "data.entry.list"
	if write {
		perm = "data.entry.edit"
	}
	ctx, e := s.authorize(ctx, perm)
	if e != nil {
		return nil, e
	}
	action := model.ActionList
	if write {
		action = model.ActionEdit
	}
	if !s.access(ctx, c).Can(action) {
		return nil, denied(action)
	}
	return s.scope(ctx, c, s.Kit.DB().Use[model.Entry]().Where("CollectionID", c.ID), write)
}
