package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/route"
)

type searchEngineIDInput struct {
	ID uint64 `path:"id" desc:"Search engine ID"`
}

type searchEngineUpdateInput struct {
	ID uint64 `path:"id" desc:"Search engine ID"`
	service.SearchEnginePayload
}

type searchEngineTestByIDInput struct {
	ID    uint64 `path:"id" desc:"Search engine ID"`
	Query string `json:"query" desc:"Optional test query"`
}

type searchEngineDraftTestInput struct {
	ID    uint64 `json:"id" desc:"Optional existing engine ID to reuse stored API key"`
	Query string `json:"query" desc:"Optional test query"`
	service.SearchEnginePayload
}

func registerSearchEngines(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := kit.Permissions().Resource("ai.search", "Search engines", "ai.searchEngines"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "ai.search.list",
		Path:     "/ai/search-engines",
		Module:   "pages/search-engines.js",
		Title:    "Search engines",
		TitleKey: "ai.searchEngines",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("ai.search.list").Icon("globe-02").Parent("ai.agents").Sort(25)); err != nil {
		return err
	}

	group := kit.Admin().Group
	group.Get("/ai/search-engines/drivers", func(ctx *route.Context) error {
		return ctx.JSON(map[string]any{"data": state.ListSearchDrivers()})
	}).Name("ai.search.drivers").Summary("List registered web search drivers").SkipPermission().Schema(route.TypedSchema[struct{}, map[string]any]())

	res := kit.Admin().Resource("/ai/search-engines").Name("ai.search")
	aula.TypedList(res, func(ctx *route.Context, _ *struct{}) (*map[string]any, error) {
		items, err := state.ListSearchEngines(ctx.Context())
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": items, "total": len(items)}
		return &out, nil
	}).Summary("List configured search engines")

	aula.TypedGet(res, "show", "/{id}", func(ctx *route.Context, in *searchEngineIDInput) (*map[string]any, error) {
		item, err := state.GetSearchEngine(ctx.Context(), in.ID)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": item}
		return &out, nil
	}).Summary("Read a search engine configuration")

	aula.TypedPost(res, "create", "", func(ctx *route.Context, input *service.SearchEnginePayload) (*map[string]any, error) {
		item, err := state.CreateSearchEngine(ctx.Context(), *input)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": item}
		return &out, nil
	}).Summary("Create a search engine configuration")

	aula.TypedPut(res, "edit", "/{id}", func(ctx *route.Context, input *searchEngineUpdateInput) (*map[string]any, error) {
		item, err := state.UpdateSearchEngine(ctx.Context(), input.ID, input.SearchEnginePayload)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": item}
		return &out, nil
	}).Summary("Update a search engine configuration")

	aula.TypedDelete(res, "delete", "/{id}", func(ctx *route.Context, in *searchEngineIDInput) (*map[string]any, error) {
		if err := state.DeleteSearchEngine(ctx.Context(), in.ID); err != nil {
			return nil, err
		}
		out := map[string]any{"deleted": true}
		return &out, nil
	}).Summary("Delete a search engine configuration")

	aula.TypedPost(res, "test", "/{id}/test", func(ctx *route.Context, input *searchEngineTestByIDInput) (*map[string]any, error) {
		result, err := state.TestSearchEngine(ctx.Context(), input.ID, input.Query)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": result}
		return &out, nil
	}).Summary("Run a live test search against a configured search engine").Meta("labelKey", "ai.search.test")

	aula.TypedPost(res, "testDraft", "/test", func(ctx *route.Context, input *searchEngineDraftTestInput) (*map[string]any, error) {
		result, err := state.TestSearchEngineDraft(ctx.Context(), input.ID, input.SearchEnginePayload, input.Query)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": result}
		return &out, nil
	}).Summary("Test an unsaved search engine configuration").Meta("labelKey", "ai.search.test")

	return nil
}
