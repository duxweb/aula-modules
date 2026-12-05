package admin

import (
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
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
	return kit.Permissions().Resource("knowledge.search", "Search knowledge", "knowledge.searchTest")
}
