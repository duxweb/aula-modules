package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"net/http"

	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/runa/route"
)

func (state *controller) search(ctx *route.Context) error {
	input, err := ctx.Input[service.SearchInput]()
	if err != nil {
		return err
	}
	results, err := state.SearchResults(ctx.Context(), *input)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	return ctx.JSON(map[string]any{"data": results})
}

func registerSearch(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	kit.Admin().Group.Post("/knowledge/search", state.search).Name("knowledge.search").Summary("Search a knowledge base")
	if err := kit.Permissions().Resource("knowledge.search", "Search test", "knowledge.searchTest"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "knowledge.search", Path: "/knowledge/search", Module: "pages/search.js", Title: "Search test", TitleKey: "knowledge.searchTest"}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("knowledge.search").Parent("knowledge.tools"))
}
