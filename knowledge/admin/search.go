package admin

import (
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/route"
)

func (state *controller) search(ctx *route.Context) error {
	input, err := ctx.Input[service.SearchInput]()
	if err != nil {
		return err
	}
	res, err := state.Search(ctx.Context(), *input)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	return ctx.JSON(map[string]any{"data": res})
}

func registerSearch(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	kit.Admin().Group.Post("/knowledge/search", state.search).Name("knowledge.search").Summary("Search knowledge bases with Bleve BM25")
	if err := kit.Permissions().Resource("knowledge.search", "Search knowledge", "knowledge.searchMenu"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "knowledge.search",
		Path:     "/knowledge/search",
		Module:   "pages/search.js",
		Title:    "Search",
		TitleKey: "knowledge.searchMenu",
		Icon:     "search-01",
	}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("knowledge.search").Icon("search-01").Parent("knowledge.content").Sort(30))
}
