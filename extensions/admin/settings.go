package admin

import (
	"net/http"

	"github.com/duxweb/aula-modules/extensions/internal/service"
	"github.com/duxweb/runa/route"
)

type sourcesPayload struct {
	Sources []service.Source `json:"sources"`
}

func (c controller) registerSettings() {
	g := c.kit.Admin().Resource("/extensions/settings").Name("extensions.source")
	g.Get("show", "/sources", func(r *route.Context) error {
		list, err := c.s.MaskedSources(r.Context())
		if err != nil {
			return err
		}
		if list == nil {
			list = []service.Source{}
		}
		return r.JSON(map[string]any{"data": map[string]any{"sources": list}})
	}).Summary("Read configured software sources").Schema(route.TypedSchema[empty, map[string]any]())

	g.Put("edit", "/sources", func(r *route.Context) error {
		var req struct {
			Body sourcesPayload `body:"json"`
		}
		if err := r.Bind(&req); err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		saved, err := c.s.SaveSources(r.Context(), req.Body.Sources)
		if err != nil {
			return r.Error(http.StatusUnprocessableEntity, err)
		}
		if saved == nil {
			saved = []service.Source{}
		}
		return r.JSON(map[string]any{"data": map[string]any{"sources": saved}})
	}).Summary("Save configured software sources").Schema(route.TypedSchema[sourcesPayload, map[string]any]())
}
