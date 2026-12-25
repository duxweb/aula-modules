package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/route"
)

type apiAppIDInput struct {
	ID uint64 `param:"id"`
}

type apiAppListQuery struct {
	Keyword  string `query:"keyword"`
	Search   string `query:"search"`
	Enabled  string `query:"enabled"`
	Reveal   string `query:"reveal"`
	Page     int    `query:"page"`
	PageSize int    `query:"pageSize"`
}

type apiAppStatsQuery struct {
	Days        int    `query:"days"`
	Domain      string `query:"domain"`
	Metric      string `query:"metric"`
	Dim         string `query:"dim"`
	DimValue    string `query:"dim_value"`
	Granularity string `query:"granularity"`
	From        string `query:"from"`
	To          string `query:"to"`
	Limit       int    `query:"limit"`
}

type apiAppUpdateInput struct {
	ID uint64 `param:"id"`
	service.APIAppInput
}

func registerAPIApps(kit *aula.Kit, apiApps *service.APIAppService) error {
	if apiApps == nil {
		return nil
	}
	if err := kit.Permissions().Resource("system.api-app", "API authorization", "system.apiApps"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "system.api-app.list",
		Path:     "/system/api-apps",
		Page:     "pages/api-apps.json",
		Title:    "API authorization",
		TitleKey: "system.menu.apiApps",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("system.api-app.list").Icon("key-01").Parent("system.access").Sort(35)); err != nil {
		return err
	}

	res := kit.Admin().Resource("/api-apps").Name("system.api-app")

	res.List(func(ctx *route.Context) error {
		queryParams := ctx.Request().URL.Query()
		reveal := strings.EqualFold(queryParams.Get("reveal"), "true") && aula.Allowed(kit, ctx, "system.api-app.edit")
		q := kit.DB().Use[model.APIApp]().UsePrimary()
		kw := strings.TrimSpace(queryParams.Get("keyword"))
		if kw == "" {
			kw = strings.TrimSpace(queryParams.Get("search"))
		}
		if kw != "" {
			q = q.Where("Name", "LIKE", "%"+kw+"%")
		}
		if enabledStr := strings.TrimSpace(queryParams.Get("enabled")); enabledStr != "" {
			if enabled, err := strconv.ParseBool(enabledStr); err == nil {
				q = q.Where("Enabled", enabled)
			}
		}
		requestedPage, _ := strconv.Atoi(queryParams.Get("page"))
		requestedSize, _ := strconv.Atoi(queryParams.Get("pageSize"))
		page, pageSize, offset, err := (aula.PageQuery{Page: requestedPage, PageSize: requestedSize}).Checked()
		if err != nil {
			return err
		}
		total, err := q.Count(ctx.Context())
		if err != nil {
			return err
		}
		if reveal {
			q = q.SelectHidden("SecretCiphertext")
		}
		rows, err := q.OrderByDesc("ID").Limit(pageSize).Offset(offset).Get(ctx.Context())
		if err != nil {
			return err
		}
		keys := make([]string, 0, len(rows))
		for _, row := range rows {
			keys = append(keys, row.AppKey)
		}
		counts := apiApps.Requests7dByApp(ctx.Context(), keys...)
		items := make([]service.APIAppView, 0, len(rows))
		for _, row := range rows {
			items = append(items, apiApps.ToView(row, reveal, counts[row.AppKey]))
		}
		meta := map[string]any{"total": total, "page": page, "pageSize": pageSize}
		return ctx.JSON(map[string]any{
			"data": items,
			"meta": meta,
		})
	}).Summary("List API applications").Schema(route.TypedSchema[apiAppListQuery, map[string]any]())

	res.Get("routes", "/routes", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "system.api-app.list", "system.api-app.create", "system.api-app.edit") {
			return ctx.Error(http.StatusForbidden, "Permission denied")
		}
		routes := kit.APIRoutes()
		if routes == nil {
			routes = []aula.APIRouteOption{}
		}
		return ctx.JSON(map[string]any{"data": routes})
	}).SkipPermission().Summary("List available public /api routes as a tree").Schema(route.TypedSchema[struct{}, map[string]any]())

	res.Get("stats", "/stats", func(ctx *route.Context) error {
		queryParams := ctx.Request().URL.Query()
		domain := strings.TrimSpace(queryParams.Get("domain"))
		if domain != "" {
			limit, _ := strconv.Atoi(queryParams.Get("limit"))
			points, err := kit.Stats().Query(ctx.Context(), aula.StatQuery{
				Domain:      domain,
				Metric:      strings.TrimSpace(queryParams.Get("metric")),
				Dim:         strings.TrimSpace(queryParams.Get("dim")),
				DimValue:    strings.TrimSpace(queryParams.Get("dim_value")),
				Granularity: strings.TrimSpace(queryParams.Get("granularity")),
				From:        strings.TrimSpace(queryParams.Get("from")),
				To:          strings.TrimSpace(queryParams.Get("to")),
				Limit:       limit,
			})
			if err != nil {
				return err
			}
			return ctx.JSON(map[string]any{"data": points})
		}
		days, _ := strconv.Atoi(queryParams.Get("days"))
		summary, err := apiApps.Summary(ctx.Context(), days)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": summary})
	}).Summary("Query API or multi-domain stats").Meta("labelKey", "system.apiApps.stats").Schema(route.TypedSchema[apiAppStatsQuery, map[string]any]())

	aula.TypedGet(res, "show", "/{id}", func(ctx *route.Context, in *apiAppIDInput) (*map[string]any, error) {
		row, err := kit.DB().Use[model.APIApp]().UsePrimary().SelectHidden("SecretCiphertext").Where("ID", in.ID).First(ctx.Context())
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, ctx.Error(http.StatusNotFound, "API application not found")
		}
		counts := apiApps.Requests7dByApp(ctx.Context(), row.AppKey)
		reveal := aula.Allowed(kit, ctx, "system.api-app.edit")
		out := map[string]any{"data": apiApps.ToView(row, reveal, counts[row.AppKey])}
		return &out, nil
	}).Summary("Show API application")

	aula.TypedPost(res, "create", "", func(ctx *route.Context, in *service.APIAppInput) (*map[string]any, error) {
		view, err := apiApps.Create(ctx.Context(), *in)
		if err != nil {
			return nil, mapAPIAppErr(ctx, err)
		}
		out := map[string]any{"data": view}
		return &out, nil
	}).Use(audited(kit)).Summary("Create API application")

	aula.TypedPut(res, "edit", "/{id}", func(ctx *route.Context, in *apiAppUpdateInput) (*map[string]any, error) {
		view, err := apiApps.Update(ctx.Context(), in.ID, in.APIAppInput)
		if err != nil {
			return nil, mapAPIAppErr(ctx, err)
		}
		out := map[string]any{"data": view}
		return &out, nil
	}).Use(audited(kit)).Summary("Update API application")

	aula.TypedPost(res, "reset", "/{id}/reset-secret", func(ctx *route.Context, in *apiAppIDInput) (*map[string]any, error) {
		view, err := apiApps.ResetSecret(ctx.Context(), in.ID)
		if err != nil {
			return nil, mapAPIAppErr(ctx, err)
		}
		out := map[string]any{"data": view}
		return &out, nil
	}).Use(audited(kit)).Summary("Rotate API application secret").Meta("labelKey", "system.apiApps.reset")

	aula.TypedDelete(res, "delete", "/{id}", func(ctx *route.Context, in *apiAppIDInput) (*map[string]any, error) {
		if err := apiApps.Delete(ctx.Context(), in.ID); err != nil {
			return nil, mapAPIAppErr(ctx, err)
		}
		out := map[string]any{"data": map[string]bool{"deleted": true}}
		return &out, nil
	}).Use(audited(kit)).Summary("Delete API application")

	return nil
}

func mapAPIAppErr(ctx *route.Context, err error) error {
	var appErr *service.APIAppError
	if errors.As(err, &appErr) {
		return ctx.Error(appErr.Status, appErr.Message)
	}
	return err
}
