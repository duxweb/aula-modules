package admin

import (
	"context"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/route"
)

type noticeListQuery struct {
	Status   string `query:"status" desc:"Filter by status (e.g. unread)"`
	Page     int    `query:"page" desc:"Page number (starting at 1)"`
	PageSize int    `query:"pageSize" desc:"Items per page (1-100)"`
}

type noticeReadInput struct {
	Unread bool     `json:"unread" desc:"Restore the specified notices to unread"`
	IDs    []uint64 `json:"ids" desc:"Notice IDs to mark read (empty marks all read)"`
}

type noticeIDInput struct {
	ID uint64 `param:"id" desc:"Notice ID"`
}

// registerNotices mounts the reader's own notices: every administrator reads
// and clears their own, so the routes need a sign-in but no permission.
func registerNotices(kit *aula.Kit, notices *service.Notices) error {
	admin := kit.Admin()
	admin.Get("/system/notices", func(ctx *route.Context) error {
		owner, err := aula.OwnerID(ctx)
		if err != nil {
			return err
		}
		page, size := ctx.Query[int]("page"), ctx.Query[int]("pageSize", ctx.Query[int]("page_size"))
		if page < 1 {
			page = 1
		}
		if size < 1 || size > 100 {
			size = 20
		}
		items, total, err := notices.List(ctx.Context(), owner, ctx.Query[string]("status") == "unread", page, size)
		if err != nil {
			return err
		}
		unread, err := notices.Unread(ctx.Context(), owner)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": items, "meta": map[string]any{"total": total, "page": page, "page_size": size, "unread": unread}})
	}).Name("system.notice.list").Summary("List my notices").SkipPermission().Schema(route.TypedSchema[noticeListQuery, map[string]any]())
	admin.Post("/system/notices/read", func(ctx *route.Context) error {
		owner, err := aula.OwnerID(ctx)
		if err != nil {
			return err
		}
		var request struct {
			Body noticeReadInput `body:"json"`
		}
		if err := ctx.Bind(&request); err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		if request.Body.Unread && len(request.Body.IDs) == 0 {
			return ctx.Error(http.StatusBadRequest, "Notice IDs are required to mark unread")
		}
		changed, err := notices.Read(ctx.Context(), owner, request.Body.IDs, request.Body.Unread)
		if err != nil {
			return err
		}
		unread, err := notices.Unread(ctx.Context(), owner)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": map[string]any{"unread": unread, "changed": changed}})
	}).Name("system.notice.read").Summary("Mark my notices read; no ids marks all").SkipPermission().Schema(route.TypedSchema[noticeReadInput, map[string]any]())
	admin.Delete("/system/notices/{id}", func(ctx *route.Context) error {
		owner, err := aula.OwnerID(ctx)
		if err != nil {
			return err
		}
		if err := notices.Delete(ctx.Context(), owner, ctx.Param[uint64]("id")); err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": nil})
	}).Name("system.notice.delete").Summary("Delete one of my notices").SkipPermission().Schema(route.TypedSchema[noticeIDInput, map[string]any]())
	// The admin shows its bell, and the page behind it, once notices are kept.
	kit.AppConfig(func(context.Context, func(string) bool) map[string]any {
		return map[string]any{"notices": map[string]any{"resource": "system/notices", "page": "/system/notices"}}
	})
	return kit.Pages().Add(aula.PageRoute{Name: "system.notice.page", Path: "/system/notices", Module: "pages/notices.js", Title: "Notices", TitleKey: "system.notices"})
}
