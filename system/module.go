package system

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/admin"
	moduleevent "github.com/duxweb/aula-modules/system/event"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/seed"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
)

type Module struct{}

func (Module) Name() string { return "system" }
func (Module) Boot(ctx context.Context, kit *aula.Kit) error {
	return seed.EnsureMenus(ctx, kit.DB(), kit.MenuRegistry().Items())
}
func (Module) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.Models(model.Administrator{}, model.Role{}, model.Department{}, model.Setting{}, model.Dictionary{}, model.MenuOverride{}, model.Session{}, model.Log{}, model.Storage{}, model.UploadedFile{}); err != nil {
		return err
	}
	if err := kit.Seed(func(ctx context.Context, db *oro.DB) error {
		return seed.Apply(ctx, db, kit.MenuRegistry().Items())
	}); err != nil {
		return err
	}

	if err := kit.Menus().Add(menu.Dir("system", "System").LabelKey("system.title").Icon("settings").Sort(900).Children(
		menu.Dir("system.access", "Access control").LabelKey("system.group.access").Sort(10),
		menu.Dir("system.config", "Configuration").LabelKey("system.group.config").Sort(20),
		menu.Dir("system.audit", "Audit").LabelKey("system.group.audit").Sort(30),
	)); err != nil {
		return err
	}
	if err := admin.Register(kit); err != nil {
		return err
	}
	if err := moduleevent.Register(kit); err != nil {
		return err
	}
	return kit.Assets(assets)
}
