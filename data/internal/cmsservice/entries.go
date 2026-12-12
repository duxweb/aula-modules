package cmsservice

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	datacontract "github.com/duxweb/aula-modules/data/contract"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func (s *Service) Entry(ctx context.Context, slug string, id uint64) (*model.Entry, error) {
	ctx, e := s.authorize(ctx, "data.entry.show", "data.entry.list", "data.entry.edit")
	if e != nil {
		return nil, e
	}
	c, e := enabledCollection(ctx, s.Kit.DB(), slug, false)
	if e != nil {
		return nil, e
	}
	acc := s.access(ctx, c)
	if !acc.Can(model.ActionList) && !acc.Can(model.ActionEdit) {
		return nil, denied(model.ActionList)
	}
	q, e := s.scope(ctx, c, s.Kit.DB().Use[model.Entry]().Where("CollectionID", c.ID).Where("ID", id), false)
	if e != nil {
		return nil, e
	}
	row, e := q.First(ctx)
	if e == nil && row == nil {
		e = missing()
	}
	if e == nil && row != nil {
		row = acc.view(entryView(c, row, false))
	}
	return row, e
}
func (s *Service) Singleton(ctx context.Context, slug string) (*model.Entry, error) {
	ctx, e := s.authorize(ctx, "data.entry.list", "data.entry.show", "data.entry.create", "data.entry.edit")
	if e != nil {
		return nil, e
	}
	c, e := enabledCollection(ctx, s.Kit.DB(), slug, false)
	if e != nil {
		return nil, e
	}
	if c.Kind != "singleton" {
		return nil, missing()
	}
	acc := s.access(ctx, c)
	if !acc.Can(model.ActionList) && !acc.Can(model.ActionEdit) {
		return nil, denied(model.ActionList)
	}
	q, e := s.scope(ctx, c, s.Kit.DB().Use[model.Entry]().Where("SingletonKey", c.ID), false)
	if e != nil {
		return nil, e
	}
	row, e := q.First(ctx)
	if e == nil && row != nil && !s.Kit.ReportAllowed(ctx, "data.entry.list") && !s.Kit.ReportAllowed(ctx, "data.entry.show") && !s.Kit.ReportAllowed(ctx, "data.entry.edit") {
		return nil, aula.ReportPermissionDenied("data.entry.list")
	}
	if e == nil && row != nil {
		row = acc.view(entryView(c, row, false))
	}
	return row, e
}
func (s *Service) SaveEntry(ctx context.Context, slug string, id uint64, in EntryInput) (*model.Entry, error) {
	return s.writeEntry(ctx, slug, id, in, false, false, "")
}
func (s *Service) SaveSingleton(ctx context.Context, slug string, in EntryInput) (*model.Entry, error) {
	return s.writeEntry(ctx, slug, 0, in, true, false, "")
}
func (s *Service) Submit(ctx context.Context, slug, ip string, data map[string]any) (*model.Entry, error) {
	return s.writeEntry(ctx, slug, 0, EntryInput{Data: data}, false, true, ip)
}
func validStatus(c *model.Collection, status string) bool {
	return slices.Contains(model.EntryStatuses(c.Kind), status)
}
func entryTitle(c *model.Collection, data model.Document) string {
	v := data[c.TitleField]
	if v == nil {
		return ""
	}
	title := fmt.Sprint(v)
	if utf8.RuneCountInString(title) > 255 {
		title = string([]rune(title)[:255])
	}
	return title
}

// A schema edit leaves the original document on disk. Deliver only the current
// fields and compatible values to forms, API readers and assistants.
func currentDocument(data model.Document, fields []model.FieldSchema, public bool) model.Document {
	out := model.Document{}
	for _, f := range fields {
		if public && !f.Public {
			continue
		}
		v, ok := data[f.Key]
		if !ok || v == nil {
			continue
		}
		switch f.Type {
		case "repeater":
			a, ok := sliceValue(v)
			if !ok {
				continue
			}
			rows := make([]any, 0, len(a))
			for _, item := range a {
				switch r := item.(type) {
				case map[string]any:
					rows = append(rows, map[string]any(currentDocument(r, f.Subfields, public)))
				case model.Document:
					rows = append(rows, map[string]any(currentDocument(r, f.Subfields, public)))
				}
			}
			v = rows
		case "number", "money":
			n, e := numeric(v)
			if e != nil {
				continue
			}
			v = n
		case "boolean":
			b, e := boolValue(v)
			if e != nil {
				continue
			}
			v = b
		case "text", "textarea", "richtext":
			if _, ok := v.(string); !ok {
				continue
			}
		case "date", "datetime":
			if _, e := instant(v, f.Type == "date"); e != nil {
				continue
			}
		case "select":
			if !strScalar(v) {
				continue
			}
		case "multiselect":
			if _, ok := sliceValue(v); !ok {
				continue
			}
		case "relation":
			if _, e := strconv.ParseUint(fmt.Sprint(v), 10, 64); e != nil {
				continue
			}
		case "file", "image":
			a, ok := sliceValue(v)
			if !ok {
				a = []any{v}
			}
			valid := true
			for _, f := range a {
				if _, e := fileValue(f); e != nil {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
		}
		out[f.Key] = v
	}
	return out
}
func entryView(c *model.Collection, row *model.Entry, public bool) *model.Entry {
	copy := *row
	copy.Data = currentDocument(row.Data, c.Fields, public)
	copy.Title = entryTitle(c, copy.Data)
	if public {
		copy.OwnerID = 0
		copy.DepartmentID = 0
		copy.SubmittedIP = ""
	}
	return &copy
}
func publicEntry(c *model.Collection, row *model.Entry) *model.Entry { return entryView(c, row, true) }
func (s *Service) PublicEntry(ctx context.Context, slug string, id uint64) (*model.Entry, error) {
	c, e := s.PublicCollection(ctx, slug, false)
	if e != nil {
		return nil, e
	}
	row, e := s.Kit.DB().Use[model.Entry]().Where("CollectionID", c.ID).Where("Status", "published").Where("ID", id).First(ctx)
	if e != nil {
		return nil, e
	}
	if row == nil {
		return nil, missing()
	}
	return publicEntry(c, row), nil
}
func (s *Service) validateUploads(ctx context.Context, c *model.Collection, data model.Document) error {
	for _, f := range c.Fields {
		if (f.Type != "file" && f.Type != "image") || data[f.Key] == nil {
			continue
		}
		vs, ok := sliceValue(data[f.Key])
		if !ok {
			vs = []any{data[f.Key]}
		}
		for _, v := range vs {
			link, ok := v.(string)
			if !ok {
				if o, ok := v.(map[string]any); ok {
					link, _ = o["url"].(string)
					for _, key := range []string{"thumbnail", "path"} {
						if other, exists := o[key]; exists && other != link {
							return invalid(f.Key, "Only this field's uploaded file is allowed")
						}
					}
				}
			}
			if link == "" {
				return invalid(f.Key, "Upload a file for this form field")
			}
			if e := s.ValidatePublicUpload(ctx, c, f.Key, link); e != nil {
				return invalid(f.Key, e.Error())
			}
		}
	}
	return nil
}
func (s *Service) writeEntry(ctx context.Context, slug string, id uint64, in EntryInput, singleton, public bool, ip string) (*model.Entry, error) {
	var err error
	if !public {
		ctx, err = s.Kit.ReportContext(ctx)
		if err != nil {
			return nil, err
		}
	}
	// Dictionary, permission and extension handlers may need another DB connection.
	// Validate before acquiring locks, then compare the schema and entry under lock.
	db := s.Kit.DB()
	c, e := enabledCollection(ctx, db, slug, false)
	if e != nil {
		return nil, e
	}
	if public && !allowedPublic(c, true) || singleton && c.Kind != "singleton" {
		return nil, missing()
	}
	target := id
	if singleton {
		one, e := db.Use[model.Entry]().Select("ID").Where("SingletonKey", c.ID).First(ctx)
		if e != nil {
			return nil, e
		}
		if one != nil {
			target = one.ID
		}
	}
	perm := "data.entry.create"
	if target != 0 {
		perm = "data.entry.edit"
	}
	if !public && !s.Kit.ReportAllowed(ctx, perm) {
		return nil, aula.ReportPermissionDenied(perm)
	}
	acc := Access{all: true}
	if !public {
		acc = s.access(ctx, c)
		action := model.ActionCreate
		if target != 0 {
			action = model.ActionEdit
		}
		if !acc.Can(action) {
			return nil, denied(action)
		}
		in.Data = acc.input(in.Data)
	}
	q := db.Use[model.Entry]().Where("CollectionID", c.ID)
	row := &model.Entry{CollectionID: c.ID, CollectionSlug: c.Slug, SubmittedIP: ip}
	if target != 0 {
		q, e = s.scope(ctx, c, q.Where("ID", target), true)
		if e != nil {
			return nil, e
		}
		row, e = q.First(ctx)
		if e != nil {
			return nil, e
		}
		if row == nil {
			return nil, missing()
		}
	} else if !public {
		actor, e := s.Kit.ReportActor(ctx)
		if e != nil {
			return nil, e
		}
		row.OwnerID = actor.ID
		if authInfo := auth.InfoFromContext(ctx); authInfo != nil {
			row.DepartmentID = core.Cast[uint64](authInfo.Data["department_id"])
		}
		if acc.scope != "" {
			// The new entry must fall inside the role's own write scope.
			if acc.scope == model.ScopePublished || acc.scope == model.ScopeDepartment && row.DepartmentID == 0 || acc.scope == model.ScopeSelf && row.OwnerID == 0 {
				return nil, denied(model.ActionCreate)
			}
		} else if c.Access.DataScopeEnabled {
			g, e := s.Kit.ResolveDataScope(ctx, "data.entry")
			if e != nil {
				return nil, e
			}
			row.DepartmentID = g.DepartmentID
			if !g.Allows(row.OwnerID, row.DepartmentID, true) {
				return nil, aula.ReportPermissionDenied("data.entry.create")
			}
		}
	}
	before := *row
	if c.Kind == "singleton" {
		row.SingletonKey = &c.ID
	}
	if in.Status != "" {
		row.Status = in.Status
	}
	if row.Status == "" {
		row.Status = "published"
		if c.Kind == "form" {
			row.Status = "pending"
		} else if !acc.Can(model.ActionPublish) {
			row.Status = "draft"
		}
	}
	if !validStatus(c, row.Status) {
		return nil, invalid("status", "Unknown status for this content model")
	}
	// Publishing and withdrawing a published entry both need the publish grant.
	if c.Kind != "form" && (row.Status == "published") != (before.Status == "published") && (target != 0 || row.Status == "published") && !acc.Can(model.ActionPublish) {
		return nil, denied(model.ActionPublish)
	}
	if row.Status == "published" && row.PublishedAt == nil {
		now := time.Now().UTC()
		row.PublishedAt = &now
	}
	if row.Status != "published" {
		row.PublishedAt = nil
	}
	if in.Sort != nil {
		row.Sort = *in.Sort
	}
	// Preserve omitted fields on edits, dropping inputs from removed schema fields.
	raw := currentDocument(row.Data, c.Fields, false)
	known := fieldMap(c.Fields)
	for key, value := range in.Data {
		if old, exists := row.Data[key]; exists {
			if _, active := known[key]; !active {
				continue
			}
			// Old clients may post an unchanged value that can no longer be
			// represented under the new schema.
			if reflect.DeepEqual(value, old) {
				continue
			}
		}
		raw[key] = value
	}
	row.Data, e = s.validateData(ctx, db, acc.required(c.Fields), raw, public, "")
	if e != nil {
		return nil, e
	}
	row.Title = entryTitle(c, row.Data)
	if public {
		if e = s.validateUploads(ctx, c, row.Data); e != nil {
			return nil, e
		}
	}
	cleanEntryFileLinks(row.Data)
	serialized, e := json.Marshal(row.Data)
	if e != nil {
		return nil, e
	}
	var validationData map[string]any
	if e = json.Unmarshal(serialized, &validationData); e != nil {
		return nil, e
	}
	hook := datacontract.CMSValidation{CMSEntryEventPayload: datacontract.CMSEntryEventPayload{CollectionID: c.ID, CollectionSlug: c.Slug, Kind: c.Kind, EntryID: row.ID, Status: row.Status, Title: row.Title, Data: validationData, OwnerID: row.OwnerID, SubmittedIP: row.SubmittedIP}}
	if e = s.Kit.Events().Emit(ctx, datacontract.CMSValidateEventPrefix+c.Slug, &hook); e != nil {
		return nil, e
	}
	if len(hook.Errors) > 0 {
		fields := map[string]string{}
		for _, v := range hook.Errors {
			fields[v.Path] = v.Message
		}
		return nil, aula.FieldErrors("Invalid entry", fields)
	}
	var saved *model.Entry
	err = db.Transaction(ctx, func(tx *oro.DB) error {
		if e := lockCollectionVersion(ctx, tx, c); e != nil {
			return e
		}
		q := tx.Use[model.Entry]().Where("CollectionID", c.ID).Where("ID", target)
		if target != 0 {
			locked, e := q.LockForUpdate().First(ctx)
			if e != nil {
				return e
			}
			if locked == nil {
				return missing()
			}
			if !sameEntryState(locked, &before) {
				return changed()
			}
		}
		event := datacontract.CMSEntryCreatedEvent
		if target == 0 {
			if c.Kind == "singleton" {
				count, e := tx.Use[model.Entry]().Where("SingletonKey", c.ID).Count(ctx)
				if e != nil {
					return e
				}
				if count != 0 {
					return invalid("collection", "Singleton already contains an entry")
				}
			}
			saved, e = tx.Use[model.Entry]().Create(ctx, row)
		} else {
			event = datacontract.CMSEntryUpdatedEvent
			_, e = q.Update(ctx, oro.Map{"Status": row.Status, "Title": row.Title, "Data": row.Data, "Sort": row.Sort, "PublishedAt": row.PublishedAt})
			if e == nil {
				saved, e = tx.Use[model.Entry]().Where("ID", target).First(ctx)
			}
		}
		if e != nil {
			return e
		}
		if e = s.project(ctx, tx, c, saved); e != nil {
			return e
		}
		if e = s.retireUploads(ctx, tx, c.ID, before.Data, saved.Data); e != nil {
			return e
		}
		if e = s.entryCommitted(ctx, tx, c, saved, event, public); e != nil {
			return e
		}
		if public {
			_ = tx.OnCommit(func() {
				done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				defer cancel()
				s.revokeUploadTickets(done, c, saved.Data)
			})
		}
		if public {
			saved = publicEntry(c, saved)
		} else {
			saved = acc.view(saved)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}
func changed() error {
	return &aula.HTTPError{Status: 409, Code: "cms_changed", Message: "The model or entry changed. Reload and try again."}
}
func lockCollectionVersion(ctx context.Context, tx *oro.DB, c *model.Collection) error {
	locked, e := enabledCollection(ctx, tx, c.Slug, true)
	if e != nil {
		return e
	}
	if locked.ID != c.ID || !reflect.DeepEqual(locked.CollectionInput, c.CollectionInput) {
		return changed()
	}
	return nil
}
func sameEntryState(a, b *model.Entry) bool {
	return a.UpdatedAt.Equal(b.UpdatedAt) && a.Sort == b.Sort && a.Status == b.Status && a.Title == b.Title && a.OwnerID == b.OwnerID && a.DepartmentID == b.DepartmentID && reflect.DeepEqual(a.Data, b.Data)
}
func (s *Service) DeleteEntry(ctx context.Context, slug string, id uint64) error {
	ctx, e := s.authorize(ctx, "data.entry.delete")
	if e != nil {
		return e
	}
	db := s.Kit.DB()
	c, e := enabledCollection(ctx, db, slug, false)
	if e != nil {
		return e
	}
	if !s.access(ctx, c).Can(model.ActionDelete) {
		return denied(model.ActionDelete)
	}
	permitted, e := s.scope(ctx, c, db.Use[model.Entry]().Where("CollectionID", c.ID).Where("ID", id), true)
	if e != nil {
		return e
	}
	before, e := permitted.First(ctx)
	if e != nil {
		return e
	}
	if before == nil {
		return missing()
	}
	return db.Transaction(ctx, func(tx *oro.DB) error {
		if e := lockCollectionVersion(ctx, tx, c); e != nil {
			return e
		}
		q := tx.Use[model.Entry]().Where("CollectionID", c.ID).Where("ID", id)
		row, e := q.LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		if row == nil {
			return missing()
		}
		if !sameEntryState(row, before) {
			return changed()
		}
		if _, e = tx.Use[model.EntryIndex]().Where("CollectionID", c.ID).Where("EntryID", id).Delete(ctx); e != nil {
			return e
		}
		if _, e = q.Delete(ctx); e != nil {
			return e
		}
		if e = s.retireUploads(ctx, tx, c.ID, row.Data, nil); e != nil {
			return e
		}
		return s.entryCommitted(ctx, tx, c, row, datacontract.CMSEntryDeletedEvent, false)
	})
}
