package install

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/install/admin"
	"github.com/duxweb/aula-modules/install/web"
	"github.com/duxweb/aula/menu"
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
	if err := kit.Menus().Add(menu.Page("install.status", "Installation").LabelKey("install.title").Icon("database").Path("/").Module("pages/redirect.js")); err != nil {
		return err
	}
	return kit.Assets(assets)
}
