package admin

import (
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/runa/route"
)

type collectionQuery struct {
	Keyword  string `query:"keyword"`
	Kind     string `query:"kind"`
	Page     int    `query:"page"`
	PageSize int    `query:"pageSize"`
}
type collectionUpdate struct {
	byID
	model.CollectionInput
}
type jobResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func (c controller) collections(mw route.Middleware) {
	g := c.kit.Admin().Resource("/data").Name("data.collection")
	g.Get("list", "/collections", func(r *route.Context) error {
		q := cmsservice.CollectionQuery{Page: r.Query[int]("page"), PageSize: r.Query[int]("pageSize", r.Query[int]("page_size")), Keyword: r.Query[string]("keyword"), Kind: r.Query[string]("kind")}
		out, err := c.cms.Collections(r.Context(), q)
		if err != nil {
			return err
		}
		return r.JSON(listResult[*model.Collection]{out.Items, pageMeta{int64(out.Total)}})
	}).Summary("List content models").Schema(route.TypedSchema[collectionQuery, listResult[*model.Collection]]())
	g.Get("show", "/collections/{id}", func(r *route.Context) error {
		v, e := c.cms.Collection(r.Context(), r.Param[uint64]("id"))
		return write(r, v, e)
	}).Summary("Read a content model").SkipPermission().Schema(route.TypedSchema[byID, model.Collection]())
	g.Post("create", "/collections", func(r *route.Context) error {
		in, e := jsonBody[model.CollectionInput](r)
		if e != nil {
			return e
		}
		v, e := c.cms.SaveCollection(r.Context(), 0, in)
		return write(r, v, c.translateErr(r, e))
	}).Summary("Create a content model").Use(mw).Meta(aula.AdminAPIRequireApproval, true).Schema(route.TypedSchema[model.CollectionInput, model.Collection]())
	g.Put("edit", "/collections/{id}", func(r *route.Context) error {
		id := r.Param[uint64]("id")
		if id == 0 {
			return r.Error(400, "Invalid model ID")
		}
		in, e := jsonBody[model.CollectionInput](r)
		if e != nil {
			return e
		}
		v, e := c.cms.SaveCollection(r.Context(), id, in)
		return write(r, v, c.translateErr(r, e))
	}).Summary("Update a content model").Use(mw).Meta(aula.AdminAPIRequireApproval, true).Schema(route.TypedSchema[collectionUpdate, model.Collection]())
	g.Delete("delete", "/collections/{id}", func(r *route.Context) error {
		if err := c.cms.DeleteCollection(r.Context(), r.Param[uint64]("id")); err != nil {
			return err
		}
		return r.SendStatus(204)
	}).Summary("Delete a content model and its entries").Use(mw).Status(204).Schema(route.TypedSchema[byID, empty]())
	g.Post("reindex", "/collections/{id}/reindex", func(r *route.Context) error {
		job, err := c.cms.QueueReindex(r.Context(), r.Param[uint64]("id"))
		if err != nil {
			return err
		}
		return r.Status(http.StatusAccepted).JSON(jobResult{job, "pending"})
	}).Summary("Rebuild content field indexes").Use(mw).Meta("labelKey", "cms.action.reindex").Status(http.StatusAccepted).Schema(route.TypedSchema[byID, jobResult]())
	g.Get("parents", "/menu-parents", func(r *route.Context) error {
		if err := c.can(r.Context(), "data.collection.create", "data.collection.edit"); err != nil {
			return err
		}
		locale := r.Lang()
		if locale == "" {
			locale = c.kit.Locale(r.Request().Header.Get("Accept-Language"))
		}
		opts, err := c.kit.MenuParentOptions(r.Context(), locale)
		if err != nil {
			return err
		}
		return r.JSON(listResult[aula.MenuParentOption]{opts, pageMeta{int64(len(opts))}})
	}).Summary("List content model publication groups").SkipPermission().Schema(route.TypedSchema[empty, listResult[aula.MenuParentOption]]())
	g.Get("resources", "/resources", func(r *route.Context) error {
		if err := c.can(r.Context(), "data.collection.create", "data.collection.edit"); err != nil {
			return err
		}
		locale := r.Lang()
		if locale == "" {
			locale = c.kit.Locale(r.Request().Header.Get("Accept-Language"))
		}
		opts := c.kit.ResourceOptions(r.Context(), locale)
		return r.JSON(listResult[aula.ResourceOption]{opts, pageMeta{int64(len(opts))}})
	}).Summary("List registered admin resources for relations").SkipPermission().Schema(route.TypedSchema[empty, listResult[aula.ResourceOption]]())
}
