package admin

import (
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/spec"
	"github.com/duxweb/runa/route"
)

type previewInput struct {
	Mode       string                `json:"mode"`
	Collection model.CollectionInput `json:"collection"`
}
type previewOutput struct {
	Spec     spec.Spec        `json:"spec"`
	MockRows []map[string]any `json:"mockRows,omitempty"`
}
type formQuery struct {
	bySlug
	ID    uint64 `query:"id"`
	Mode  string `query:"mode"`
	Route string `query:"route"`
}

func (c controller) specs() {
	g := c.kit.Admin().Resource("/data").Name("data.collection")
	g.Post("previewSpec", "/preview-spec", func(r *route.Context) error {
		if err := c.can(r.Context(), "data.collection.create", "data.collection.edit"); err != nil {
			return err
		}
		in, err := jsonBody[previewInput](r)
		if err != nil {
			return err
		}
		if len(in.Collection.Fields) > 200 {
			return r.Error(422, "Too many fields")
		}
		col := model.Collection{CollectionInput: in.Collection}
		switch in.Mode {
		case "list":
			compiled := spec.CompileListSpec(col, spec.Viewer{Text: c.kit.Translator(r)})
			for i, field := range col.Fields {
				if field.Dictionary == "" {
					continue
				}
				locale := r.Lang()
				if locale == "" {
					locale = r.Request().Header.Get("Accept-Language")
				}
				options, err := c.cms.DictionaryOptions(r.Context(), field.Dictionary, locale)
				if err != nil {
					return err
				}
				col.Fields[i].Options = options
			}
			return r.JSON(previewOutput{compiled, spec.MockRows(col)})
		case "", "form", "preview":
			return r.JSON(previewOutput{Spec: spec.CompileFormSpec(col, spec.FormSpecOptions{Mode: "preview"})})
		default:
			return r.Error(422, "Unknown preview mode")
		}
	}).Summary("Preview native Lumi content specifications").SkipPermission().Schema(route.TypedSchema[previewInput, previewOutput]())
	g.Get("listSpec", "/specs/{slug}/list.json", func(r *route.Context) error {
		col, err := c.cms.CollectionBySlug(r.Context(), r.Param[string]("slug"), "data.entry.list")
		if err != nil {
			return err
		}
		r.Set("Cache-Control", "private, no-store")
		return r.JSON(spec.CompileListSpec(*col, c.cms.SpecViewer(r.Context(), col, c.kit.Translator(r))))
	}).Summary("Read a content list specification").SkipPermission().Schema(route.TypedSchema[bySlug, spec.Spec]())
	g.Get("formSpec", "/specs/{slug}/form.json", func(r *route.Context) error {
		mode := r.Query[string]("mode")
		id := r.Query[uint64]("id")
		if mode == "" {
			mode = "admin_create"
			if id > 0 {
				mode = "admin_edit"
			}
		}
		perm := "data.entry.create"
		switch mode {
		case "singleton":
			perm = "data.entry.list"
		case "admin_edit":
			perm = "data.entry.edit"
		case "admin_create":
		default:
			return r.Error(422, "Unknown form mode")
		}
		col, e := c.cms.CollectionBySlug(r.Context(), r.Param[string]("slug"), perm)
		if e != nil {
			return e
		}
		if mode == "singleton" && col.Kind != "singleton" {
			return r.Error(404, "Singleton not found")
		}
		r.Set("Cache-Control", "private, no-store")
		opts := spec.FormSpecOptions{Mode: mode, ID: id, Route: r.Query[string]("route") == "1", Viewer: c.cms.SpecViewer(r.Context(), col, c.kit.Translator(r))}
		return r.JSON(spec.CompileFormSpec(*col, opts))
	}).Summary("Read an entry form specification").SkipPermission().Schema(route.TypedSchema[formQuery, spec.Spec]())
}
