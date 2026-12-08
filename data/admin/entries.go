package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/runa/route"
)

type entryListInput struct {
	bySlug
	Keyword  string `query:"keyword"`
	Status   string `query:"status"`
	Page     int    `query:"page"`
	PageSize int    `query:"pageSize"`
	Sort     string `query:"sort"`
}
type entryCreate struct {
	bySlug
	cmsservice.EntryInput
}
type batchInput struct {
	bySlug
	cmsservice.BatchInput
}
type batchResult struct {
	Changed int `json:"changed"`
}
type copyBody struct {
	ID uint64 `json:"id"`
}
type copyInput struct {
	bySlug
	copyBody
}
type entryMutation struct {
	byEntry
	cmsservice.EntryInput
}

func (c controller) entries(audit route.Middleware) {
	g := c.kit.Admin().Resource("/data/{slug}").Name("data.entry")
	g.Get("list", "/entries", func(r *route.Context) error {
		rows, total, err := c.cms.AdminList(r.Context(), r.Param[string]("slug"), cmsservice.ParseEntryQuery(r.Request().URL.Query()))
		if err != nil {
			return err
		}
		return r.JSON(listResult[map[string]any]{rows, pageMeta{total}})
	}).Summary("List permitted content entries").Fallback().Schema(route.TypedSchema[entryListInput, listResult[map[string]any]]())
	g.Get("show", "/entries/{id}", func(r *route.Context) error {
		row, err := c.cms.Entry(r.Context(), r.Param[string]("slug"), r.Param[uint64]("id"))
		if err != nil {
			return err
		}
		return r.JSON(c.cms.AdminEntry(r.Context(), row))
	}).Summary("Read a content entry").Fallback().Schema(route.TypedSchema[byEntry, map[string]any]())
	save := func(create, singleton bool) route.Handler {
		return func(r *route.Context) error {
			obj, e := jsonBody[map[string]any](r)
			if e != nil {
				return e
			}
			in, e := cmsservice.ReadEntryInput(obj)
			if e != nil {
				return r.Error(422, e)
			}
			slug := r.Param[string]("slug")
			var row *model.Entry
			if singleton {
				row, e = c.cms.SaveSingleton(r.Context(), slug, in)
			} else {
				var id uint64
				if !create {
					id = r.Param[uint64]("id")
					if id == 0 {
						return r.Error(400, "Invalid entry ID")
					}
				}
				row, e = c.cms.SaveEntry(r.Context(), slug, id, in)
			}
			if e != nil {
				return c.translateErr(r, e)
			}
			return r.JSON(c.cms.AdminEntry(r.Context(), row))
		}
	}
	g.Post("create", "/entries", save(true, false)).Meta(aula.AdminAPIRequireApproval, true).Summary("Create a content entry").Use(audit).Fallback().Schema(route.TypedSchema[entryCreate, map[string]any]())
	g.Put("edit", "/entries/{id}", save(false, false)).Meta(aula.AdminAPIRequireApproval, true).Summary("Update a content entry").Use(audit).Fallback().Schema(route.TypedSchema[entryMutation, map[string]any]())
	g.Delete("delete", "/entries/{id}", func(r *route.Context) error {
		if e := c.cms.DeleteEntry(r.Context(), r.Param[string]("slug"), r.Param[uint64]("id")); e != nil {
			return e
		}
		return r.SendStatus(204)
	}).Summary("Delete a content entry").Use(audit).Status(204).Fallback().Schema(route.TypedSchema[byEntry, empty]())
	// A copy is a new entry, so it goes through the checks of creating one.
	g.Post("copy", "/entries/copy", func(r *route.Context) error {
		in, e := jsonBody[copyBody](r)
		if e != nil {
			return e
		}
		if in.ID == 0 {
			return r.Error(400, "Invalid entry ID")
		}
		row, e := c.cms.CopyEntry(r.Context(), r.Param[string]("slug"), in.ID)
		if e != nil {
			return c.translateErr(r, e)
		}
		return r.JSON(c.cms.AdminEntry(r.Context(), row))
	}).Meta(aula.AdminAPIRequireApproval, true).Summary("Copy a content entry as an unpublished entry").SkipPermission().Use(audit).Fallback().Schema(route.TypedSchema[copyInput, map[string]any]())
	// Each selected entry goes through the checks of its single action.
	g.Post("batch", "/entries/batch", func(r *route.Context) error {
		in, e := jsonBody[cmsservice.BatchInput](r)
		if e != nil {
			return e
		}
		n, e := c.cms.BatchEntries(r.Context(), r.Param[string]("slug"), in)
		if e != nil {
			return c.translateErr(r, e)
		}
		return r.JSON(batchResult{n})
	}).Meta(aula.AdminAPIRequireApproval, true).Summary("Delete or set the status of selected entries").SkipPermission().Use(audit).Fallback().Schema(route.TypedSchema[batchInput, batchResult]())
	g.Get("singleton", "/singleton", func(r *route.Context) error {
		row, e := c.cms.Singleton(r.Context(), r.Param[string]("slug"))
		if e != nil {
			return e
		}
		return r.JSON(c.cms.AdminEntry(r.Context(), row))
	}).Summary("Read a singleton").SkipPermission().Fallback().Schema(route.TypedSchema[bySlug, map[string]any]())
	g.Put("saveSingleton", "/singleton", save(false, true)).Meta(aula.AdminAPIRequireApproval, true).Summary("Save a singleton").SkipPermission().Use(audit).Fallback().Schema(route.TypedSchema[entryCreate, map[string]any]())
}
