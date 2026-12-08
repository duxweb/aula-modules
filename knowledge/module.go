package knowledge

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/admin"
	"github.com/duxweb/aula-modules/knowledge/contract"
	moduleevent "github.com/duxweb/aula-modules/knowledge/event"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/ai/rag"
	"github.com/duxweb/runa/ai/tool"
)

type Module struct {
	Parsers   map[string]rag.Parser
	Scopes    []contract.ScopeSpec
	IndexPath string
}

func (Module) Name() string { return "knowledge" }

func (module Module) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.Models(model.KnowledgeBase{}, model.Document{}, model.Chunk{}, model.SearchLog{}); err != nil {
		return err
	}
	state, err := service.New(kit, module.Parsers, module.IndexPath, module.Scopes...)
	if err != nil {
		return err
	}
	kit.RouteRegistry().Service(state, "aula.knowledge")
	if err := kit.AddQueueWorker(aula.WorkerDefinition{Name: service.QueueKnowledge, Label: "Knowledge worker", LabelKey: "knowledge.queue.worker", Concurrency: 2}); err != nil {
		return err
	}
	if err := kit.AddQueue(aula.QueueDefinition{Name: service.QueueKnowledge, Label: "Knowledge jobs", LabelKey: "knowledge.queue.name", Workers: []string{service.QueueKnowledge}, Retry: 2, TimeoutSec: 300}); err != nil {
		return err
	}
	if err := state.RegisterJobs(); err != nil {
		return err
	}
	moduleevent.Register(kit, state)
	if parent, ok := kit.MenuRegistry().Lookup("ai"); ok && parent.Kind == menu.Directory {
		if err := kit.Menus().Add(menu.Dir("knowledge.content", "Knowledge").LabelKey("knowledge.title").Icon("book-open-01").Parent("ai").Sort(25)); err != nil {
			return err
		}
	} else {
		if err := kit.Menus().Add(menu.Dir("knowledge", "Knowledge").LabelKey("knowledge.title").Icon("book-open-01").Sort(300).Children(
			menu.Dir("knowledge.content", "Content").LabelKey("knowledge.group.content").Sort(10),
		)); err != nil {
			return err
		}
	}
	if err := admin.Register(kit); err != nil {
		return err
	}

	if err := kit.RegisterTool(
		tool.Define[service.ListBasesToolInput, []contract.BaseSummary]{
			Name:        "knowledge.list",
			Description: "List available enabled knowledge bases with document and chunk counts",
			Permission:  "knowledge.search",
			Handler:     state.ListBasesTool,
		},
		aula.ToolMeta{Audience: aula.ToolAudienceBoth, Group: "knowledge", Label: "List knowledge bases", LabelKey: "knowledge.tool.list"},
	); err != nil {
		return err
	}
	if err := kit.RegisterTool(
		tool.Define[service.TOCInput, []service.DocumentTOC]{
			Name:        "knowledge.toc",
			Description: "Get hierarchical heading table of contents (PageIndex) and section summaries for documents in a knowledge base",
			Permission:  "knowledge.search",
			Handler:     state.GetTOC,
		},
		aula.ToolMeta{Audience: aula.ToolAudienceBoth, Group: "knowledge", Label: "Browse document TOC", LabelKey: "knowledge.tool.toc"},
	); err != nil {
		return err
	}
	if err := kit.RegisterTool(
		tool.Define[service.SearchInput, *service.SearchResponse]{
			Name:        "knowledge.search",
			Description: "Full-text BM25 search across knowledge bases returning ranked snippets with document IDs and chunk sequence numbers (prefers matching all query terms with automatic OR fallback; leave min_score unset/0 by default since BM25 scores are unbounded TF-IDF values)",
			Permission:  "knowledge.search",
			Handler: func(ctx context.Context, input service.SearchInput) (*service.SearchResponse, error) {
				if input.Source == "" {
					input.Source = "ai"
				}
				return state.Search(ctx, input)
			},
		},
		aula.ToolMeta{Audience: aula.ToolAudienceBoth, Group: "knowledge", Label: "Search knowledge base", LabelKey: "knowledge.tool.search"},
	); err != nil {
		return err
	}
	if err := kit.RegisterTool(
		tool.Define[service.ReadInput, *service.ReadOutput]{
			Name:        "knowledge.read",
			Description: "Read contiguous chunks or surrounding context of a knowledge document by document_id and chunk_start/chunk_end or around_seq",
			Permission:  "knowledge.search",
			Handler:     state.ReadDocument,
		},
		aula.ToolMeta{Audience: aula.ToolAudienceBoth, Group: "knowledge", Label: "Read document context", LabelKey: "knowledge.tool.read"},
	); err != nil {
		return err
	}
	return kit.Assets(assets)
}

var _ aula.ModuleShutdown = Module{}

func (Module) Boot(ctx context.Context, kit *aula.Kit) error { return moduleevent.Boot(ctx, kit) }

func (Module) Shutdown(_ context.Context, kit *aula.Kit) error {
	state, err := service.FromKit(kit)
	if err != nil {
		return nil
	}
	return state.Close()
}
