package ai

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/admin"
	"github.com/duxweb/aula-modules/ai/api"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	moduleevent "github.com/duxweb/aula-modules/ai/event"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/seed"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula-modules/ai/internal/upgrade"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	aisearch "github.com/duxweb/runa/ai/search"
	aistore "github.com/duxweb/runa/ai/session/orostore"
	"github.com/duxweb/runa/ai/tool"
)

type Module struct{}

func (Module) Name() string { return "ai" }
func (Module) Register(_ context.Context, kit *aula.Kit) error {
	if err := service.RegisterReportDatasets(kit); err != nil {
		return err
	}
	models := append([]oro.Definer{
		model.Provider{}, model.Model{}, model.ModelCatalog{},
		model.Assistant{}, model.AssistantModel{},
		model.Skill{}, model.SkillFile{}, model.MCPServer{}, model.MCPTool{}, model.SearchEngine{},
		model.APIKey{}, model.Usage{},
		model.Approval{}, model.ToolAudit{}, model.PendingTool{},
	}, aistore.Models()...)
	if err := kit.Models(models...); err != nil {
		return err
	}
	if err := kit.Seed(func(ctx context.Context, tx *oro.DB) error {
		return seed.Apply(ctx, tx)
	}); err != nil {
		return err
	}
	db := kit.DB()
	// DDL uses the root connection; Oro does not expose SQL handles from a transaction.
	if err := kit.Upgrade("20261117-timestamps", func(ctx context.Context, _ *oro.DB) error {
		return upgrade.Timestamps(ctx, db)
	}); err != nil {
		return err
	}
	// Row changes use the upgrade transaction: on SQLite a second connection
	// cannot write while it is open.
	if err := kit.Upgrade("20261130-assistant-routes", func(ctx context.Context, tx *oro.DB) error {
		return upgrade.AssistantRoutes(ctx, tx)
	}); err != nil {
		return err
	}
	if err := kit.Upgrade("20261130-long-columns", func(ctx context.Context, _ *oro.DB) error {
		return upgrade.LongColumns(ctx, db)
	}); err != nil {
		return err
	}
	if err := kit.Upgrade("20261205-default-search-engines", func(ctx context.Context, tx *oro.DB) error {
		return seed.Apply(ctx, tx)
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
	if err := kit.RegisterTool(
		tool.Define[service.WebSearchInput, *aisearch.Response]{
			Name:        "web.search",
			Description: "Search the web using configured search engines and return normalized titles, URLs, and snippets",
			Permission:  "ai.search.use",
			Risk:        tool.Read,
			Handler:     state.WebSearchTool,
		},
		aula.ToolMeta{
			Audience: aula.ToolAudienceBoth,
			Group:    "search",
			Label:    "Web search",
			LabelKey: "ai.tool.webSearch",
		},
	); err != nil {
		return err
	}
	return kit.Assets(assets)
}
func (Module) Boot(ctx context.Context, kit *aula.Kit) error {
	state, err := service.FromKit(kit)
	if err != nil {
		return err
	}
	if err := kit.Events().Emit(ctx, aiContract.ModelDrivers, &aiContract.Drivers{Registry: state.Models}); err != nil {
		return err
	}
	return kit.Events().Emit(ctx, aiContract.SearchDrivers, &aiContract.SearchDriversPayload{Registry: state.Search})
}

var _ aula.ModuleShutdown = Module{}

func (Module) Shutdown(ctx context.Context, kit *aula.Kit) error {
	state, err := service.FromKit(kit)
	if err != nil {
		return nil
	}
	return state.StopCatalogRefresh(ctx)
}
