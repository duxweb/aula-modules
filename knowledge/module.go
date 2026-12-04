package knowledge

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/admin"
	moduleevent "github.com/duxweb/aula-modules/knowledge/event"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/ai/rag"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/ai/vector"
)

type Module struct{ Parsers map[string]rag.Parser }

func (Module) Name() string { return "knowledge" }
func (module Module) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.Models(model.KnowledgeBase{}, model.Document{}); err != nil {
		return err
	}
	state, err := service.New(kit, module.Parsers)
	if err != nil {
		return err
	}
	kit.RouteRegistry().Service(state, "aula.knowledge")
	moduleevent.Register(kit, state)
	if err := kit.Menus().Add(menu.Dir("knowledge", "Knowledge").LabelKey("knowledge.title").Icon("files").Sort(300).Children(
		menu.Dir("knowledge.content", "Content").LabelKey("knowledge.group.content").Sort(10),
		menu.Dir("knowledge.tools", "Tools").LabelKey("knowledge.group.tools").Sort(20),
	)); err != nil {
		return err
	}
	if err := admin.Register(kit); err != nil {
		return err
	}
	if err := kit.RegisterTool(
		tool.Define[service.SearchInput, []vector.Result]{Name: "knowledge.search", Description: "Search indexed knowledge documents and return source snippets", Permission: "knowledge.search", Handler: state.SearchResults},
		aula.ToolMeta{Audience: aula.ToolAudienceBoth, Group: "knowledge", Label: "Search knowledge base", LabelKey: "knowledge.tool.search"},
	); err != nil {
		return err
	}
	return kit.Assets(assets)
}
func (Module) Boot(ctx context.Context, kit *aula.Kit) error { return moduleevent.Boot(ctx, kit) }
