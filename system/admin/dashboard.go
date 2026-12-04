package admin

import (
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

// registerDashboard mounts the generic home page at "/" and its summary
// endpoint. The page is visible to every signed-in administrator; recent
// activity is only included for administrators who may read the logs.
func registerDashboard(kit *aula.Kit) error {
	started := time.Now()
	kit.Admin().Get("/system/dashboard", func(ctx *route.Context) error {
		canReadLogs := aula.Allowed(kit, ctx, "system.log.list")
		data, err := service.Dashboard(ctx.Context(), kit, started, canReadLogs)
		if err != nil {
			return err
		}
		ctx.Response().Header().Set("Cache-Control", "no-store")
		return ctx.JSON(core.Map{"data": data})
	}).Name("system.dashboard.show").Summary("Dashboard summary").Meta("module", "system").SkipPermission().Schema(route.TypedSchema[emptyInput, core.Map]())

	if err := kit.Pages().Add(aula.PageRoute{Name: "system.dashboard", Path: "/", Page: "pages/dashboard.json", Title: "Dashboard", TitleKey: "system.dashboard.title", Icon: "layout-dashboard"}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("system.dashboard").Sort(-1000))
}
