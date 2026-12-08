package web

import (
	"io/fs"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/route"
)

func Register(kit *aula.Kit, assets, views fs.FS) error {
	manager := kit.Setup()
	page, err := newInstallPage(kit, assets, views)
	if err != nil {
		return err
	}
	kit.Web().SkipDoc().Get("/install", func(ctx *route.Context) error {
		state, err := manager.State()
		if err != nil {
			return err
		}
		if state == setup.Ready {
			return ctx.Redirect(adminURL)
		}
		header := ctx.Response().Header()
		header.Set("Cache-Control", "no-store")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Content-Type", "text/html; charset=utf-8")
		return page.render(ctx.Response(), ctx.Request(), string(state), manager.Environment())
	}).Name("install.page").Summary("Standalone installation wizard").SkipAuth().SkipPermission()

	return nil
}
