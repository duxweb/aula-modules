package admin

import (
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type dashboardInput struct {
	Days int `query:"days" desc:"Trend window in days: 7, 14, or 30"`
}

// registerDashboard mounts the default home page at "/" and its summary
// endpoint. The page is visible to every signed-in administrator; sensitive
// sections (audit logs, background jobs, shortcuts, module widgets) are
// filtered by the caller's permissions.
func registerDashboard(kit *aula.Kit) error {
	started := time.Now()
	kit.Admin().Get("/system/dashboard", func(ctx *route.Context) error {
		input, _ := ctx.Input[dashboardInput]()
		days := 14
		if input != nil && (input.Days == 7 || input.Days == 14 || input.Days == 30) {
			days = input.Days
		}
		can := func(permission string) bool {
			return aula.Allowed(kit, ctx, permission)
		}
		data, err := service.Dashboard(ctx.Context(), kit, started, days, can)
		if err != nil {
			return err
		}
		ctx.Response().Header().Set("Cache-Control", "no-store")
		return ctx.JSON(core.Map{"data": data})
	}).Name("system.dashboard.show").Summary("Dashboard summary").Meta("module", "system").SkipPermission().Schema(route.TypedSchema[dashboardInput, core.Map]())

	if err := kit.Pages().Add(aula.PageRoute{Name: "system.dashboard", Path: "/", Module: "pages/dashboard.js", Title: "Dashboard", TitleKey: "system.dashboard.title", Icon: "layout-dashboard"}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("system.dashboard").Sort(-1000))
}
