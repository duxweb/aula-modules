package install

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/install/admin"
	"github.com/duxweb/aula-modules/install/web"
)

type Module struct{}

func (Module) Name() string { return "install" }
func (Module) Register(_ context.Context, kit *aula.Kit) error {
	if err := admin.Register(kit); err != nil {
		return err
	}
	if err := web.Register(kit, assets, views); err != nil {
		return err
	}
	// The admin shell only forwards to the standalone installer.
	// It is the whole admin until installation completes, and has no stored menu.
	if err := kit.Pages().Add(aula.PageRoute{Name: "install.status", Path: "/", Module: "pages/redirect.js", Title: "Installation", TitleKey: "install.title", Icon: "database"}); err != nil {
		return err
	}
	return kit.Assets(assets)
}
