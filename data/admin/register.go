package admin

import (
	"context"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/reportservice"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/audit"
	auditmw "github.com/duxweb/runa/audit/middleware"
	"github.com/duxweb/runa/route"
)

type controller struct {
	kit    *aula.Kit
	cms    *cmsservice.Service
	report *reportservice.Service
}

type empty struct{}
type byID struct {
	ID uint64 `param:"id"`
}
type bySlug struct {
	Slug string `param:"slug"`
}
type byEntry struct {
	bySlug
	byID
}
type pageMeta struct {
	Total int64 `json:"total"`
}
type listResult[T any] struct {
	Data []T      `json:"data"`
	Meta pageMeta `json:"meta"`
}
type items[T any] struct {
	Items []T `json:"items"`
}
type choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

func Register(kit *aula.Kit, cs *cmsservice.Service, rs *reportservice.Service) error {
	for _, v := range []struct{ key, label, title string }{
		{"data.collection", "Content models", "cms.collections"},
		{"data.entry", "Content entries", "cms.entries"},
		{"data.report", "Reports", "report.definitions"},
		{"data.export", "Exports", "report.exports"},
	} {
		if err := kit.Permissions().Resource(v.key, v.label, v.title); err != nil {
			return err
		}
	}
	if err := kit.Pages().Add(
		aula.PageRoute{Name: "data.collection.list", Path: "/data/collections", Module: "pages/cms/collections.js", Title: "Content models", TitleKey: "cms.collections"},
		aula.PageRoute{Name: "data.collection.create", Path: "/data/collections/builder", Module: "pages/cms/builder.js", Title: "Model designer", TitleKey: "cms.builder"},
		aula.PageRoute{Name: "data.collection.edit", Path: "/data/collections/builder/:id", Module: "pages/cms/builder.js", Title: "Model designer", TitleKey: "cms.builder"},
		aula.PageRoute{Name: "data.report.list", Path: "/data/reports", Module: "pages/report/list.js", Title: "Reports", TitleKey: "report.definitions"},
		aula.PageRoute{Name: "data.report.create", Path: "/data/reports/builder", Module: "pages/report/builder.js", Title: "Report designer", TitleKey: "report.builder"},
		aula.PageRoute{Name: "data.report.edit", Path: "/data/reports/builder/:id", Module: "pages/report/builder.js", Title: "Report designer", TitleKey: "report.builder"},
		aula.PageRoute{Name: "data.report.view", Path: "/data/reports/v/:slug", Module: "pages/report/view.js", Title: "View report", TitleKey: "report.view"},
		aula.PageRoute{Name: "data.export.list", Path: "/data/exports", Module: "pages/report/exports.js", Title: "Exports", TitleKey: "report.exports"},
	); err != nil {
		return err
	}
	if err := kit.Menus().Add(
		menu.Preset("data.collection.list").Parent("data.models").Icon("database").Sort(10),
		menu.Preset("data.report.list").Parent("data.reports").Icon("chart-column").Sort(10),
		menu.Preset("data.export.list").Parent("data.reports").Icon("download").Sort(20),
	); err != nil {
		return err
	}
	mw := auditmw.New(audit.Config{Mode: audit.Sync, Writer: audit.DefaultLogWriter()}, auditmw.Build(func(r *route.Context, e *audit.Entry) error { e.ActorID, _ = aula.OwnerID(r); return nil }))
	c := controller{kit: kit, cms: cs, report: rs}
	c.collections(mw)
	c.entries(mw)
	c.specs()
	c.definitions(mw)
	c.exports(mw)
	return nil
}

func write[T any](r *route.Context, v T, err error) error {
	if err != nil {
		return err
	}
	return r.JSON(v)
}

func jsonBody[T any](r *route.Context) (T, error) {
	var req struct {
		Body T `body:"json"`
	}
	if err := r.Bind(&req); err != nil {
		return req.Body, r.Error(http.StatusBadRequest, err)
	}
	return req.Body, nil
}

func body[I, O any](fn func(context.Context, I) (O, error)) route.Handler {
	return func(c *route.Context) error {
		var input struct {
			Body I `body:"json"`
		}
		if err := c.Bind(&input); err != nil {
			return c.Error(http.StatusBadRequest, err)
		}
		out, err := fn(c.Context(), input.Body)
		return write(c, out, err)
	}
}

func (c controller) can(ctx context.Context, permissions ...string) error {
	for _, perm := range permissions {
		if c.kit.ReportAllowed(ctx, perm) {
			return nil
		}
	}
	return aula.ReportPermissionDenied(permissions[0])
}

func (c controller) translateErr(r *route.Context, err error) error {
	return cmsservice.TranslateError(err, c.kit.Translator(r))
}

func (c controller) parents(ctx *route.Context) error {
	if !c.kit.ReportAllowed(ctx.Context(), "data.report.create") && !c.kit.ReportAllowed(ctx.Context(), "data.report.edit") {
		return aula.ReportPermissionDenied("data.report.edit")
	}
	locale := ctx.Lang()
	if locale == "" {
		locale = c.kit.Locale(ctx.Request().Header.Get("Accept-Language"))
	}
	choices, err := c.kit.MenuParentOptions(ctx.Context(), locale)
	return write(ctx, items[aula.MenuParentOption]{choices}, err)
}
