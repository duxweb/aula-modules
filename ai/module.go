package ai

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/admin"
	"github.com/duxweb/aula-modules/ai/api"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	moduleevent "github.com/duxweb/aula-modules/ai/event"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula-modules/ai/internal/upgrade"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	aistore "github.com/duxweb/runa/ai/session/orostore"
)

type Module struct{}

func (Module) Name() string { return "ai" }
func (Module) Register(_ context.Context, kit *aula.Kit) error {
	models := append([]oro.Definer{model.Provider{}, model.Model{}, model.Assistant{}, model.MCPToken{}, model.Usage{}, model.Approval{}, model.ToolAudit{}, model.PendingTool{}}, aistore.Models()...)
	if err := kit.Models(models...); err != nil {
		return err
	}
	db := kit.DB()
	// DDL uses the root connection; Oro does not expose SQL handles from a transaction.
	if err := kit.Upgrade("20261117-timestamps", func(ctx context.Context, _ *oro.DB) error {
		return upgrade.Timestamps(ctx, db)
	}); err != nil {
		return err
	}
	state, err := service.New(kit)
	if err != nil {
		return err
	}
	kit.RouteRegistry().Service(state, "aula.ai")
	if err := moduleevent.Register(kit, state); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Dir("ai", "AI").LabelKey("ai.title").Icon("sparkles").Sort(200).Children(
		menu.Dir("ai.setup", "Models").LabelKey("ai.group.setup").Sort(10),
		menu.Dir("ai.agents", "Assistants").LabelKey("ai.group.agents").Sort(20),
		menu.Dir("ai.ops", "Usage and security").LabelKey("ai.group.ops").Sort(30),
	)); err != nil {
		return err
	}
	if err := admin.Register(kit); err != nil {
		return err
	}
	if err := api.Register(kit); err != nil {
		return err
	}
	return kit.Assets(assets)
}
func (Module) Boot(ctx context.Context, kit *aula.Kit) error {
	state, err := service.FromKit(kit)
	if err != nil {
		return err
	}
	return kit.Events().Emit(ctx, aiContract.ModelDrivers, &aiContract.Drivers{Registry: state.Models})
}
