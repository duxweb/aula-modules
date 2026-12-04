package admin

import (
	"errors"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/route"
)

type pluginUploadInput struct {
	File string `file:"file" desc:"Signed plugin tar.gz archive"`
}

func (c controller) registerPlugins() {
	g := c.kit.Admin().Resource("/extensions/plugins").Name("extensions.plugin")

	g.Get("list", "", func(r *route.Context) error {
		rt := c.kit.Plugins()
		if rt == nil {
			return r.JSON(map[string]any{"data": []aula.PluginStatus{}, "meta": map[string]any{"total": 0, "supported": false}})
		}
		rows, supported, err := rt.List(r.Context())
		if err != nil {
			return err
		}
		return r.JSON(map[string]any{"data": rows, "meta": map[string]any{"total": len(rows), "supported": supported}})
	}).Summary("List installed process plugins").Schema(route.TypedSchema[empty, map[string]any]())

	g.Post("install", "/install", func(r *route.Context) error {
		rt := c.kit.Plugins()
		if rt == nil {
			return r.Error(http.StatusBadRequest, "Process plugins are not enabled")
		}
		r.Request().Body = http.MaxBytesReader(r.Response(), r.Request().Body, 128<<20)
		if err := r.Request().ParseMultipartForm(8 << 20); err != nil {
			return r.Error(http.StatusBadRequest, "A plugin tar.gz package is required")
		}
		if r.Request().MultipartForm != nil {
			defer r.Request().MultipartForm.RemoveAll()
		}
		file, _, err := r.Request().FormFile("file")
		if err != nil {
			return r.Error(http.StatusBadRequest, "A plugin package is required")
		}
		defer file.Close()
		res, err := rt.Install(r.Context(), file)
		if err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		return r.JSON(map[string]any{"data": res})
	}).Meta("labelKey", "extensions.action.install").Summary("Install or upgrade a signed plugin package").Schema(route.TypedSchema[pluginUploadInput, map[string]any]())

	g.Post("enable", "/{name}/enable", func(r *route.Context) error {
		rt := c.kit.Plugins()
		if rt == nil {
			return r.Error(http.StatusBadRequest, "Process plugins are not enabled")
		}
		res, err := rt.Enable(r.Context(), r.Param[string]("name"))
		if err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		return r.JSON(map[string]any{"data": res})
	}).Meta("labelKey", "extensions.action.enable").Summary("Enable a process plugin").Schema(route.TypedSchema[byName, map[string]any]())

	g.Post("disable", "/{name}/disable", func(r *route.Context) error {
		rt := c.kit.Plugins()
		if rt == nil {
			return r.Error(http.StatusBadRequest, "Process plugins are not enabled")
		}
		res, err := rt.Disable(r.Context(), r.Param[string]("name"))
		if err != nil {
			if errors.Is(err, aula.ErrDependentPluginActive) {
				return r.Error(http.StatusConflict, err)
			}
			return err
		}
		return r.JSON(map[string]any{"data": res})
	}).Meta("labelKey", "extensions.action.disable").Summary("Disable a process plugin").Schema(route.TypedSchema[byName, map[string]any]())

	g.Delete("delete", "/{name}", func(r *route.Context) error {
		rt := c.kit.Plugins()
		if rt == nil {
			return r.Error(http.StatusBadRequest, "Process plugins are not enabled")
		}
		res, err := rt.Remove(r.Context(), r.Param[string]("name"))
		if err != nil {
			if errors.Is(err, aula.ErrDependentPluginActive) {
				return r.Error(http.StatusConflict, err)
			}
			return r.Error(http.StatusBadRequest, err)
		}
		return r.JSON(map[string]any{"data": res})
	}).Summary("Uninstall a process plugin while retaining its business tables").Schema(route.TypedSchema[byName, map[string]any]())
}
