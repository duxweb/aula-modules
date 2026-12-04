package admin

import (
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type translationController struct {
	kit       *aula.Kit
	languages *service.Languages
}

type translationListQuery struct {
	Locale   string `query:"locale" desc:"Locale code to inspect"`
	Module   string `query:"module" desc:"Filter by module name"`
	Search   string `query:"q" desc:"Search by key or text"`
	Status   string `query:"status" desc:"Filter by status (e.g. missing, overridden)"`
	Page     int    `query:"page" desc:"Page number"`
	PageSize int    `query:"pageSize" desc:"Items per page"`
}

type translationUpdateInput struct {
	Locale string `json:"locale" required:"true" desc:"Locale code"`
	Key    string `json:"key" required:"true" desc:"Translation key"`
	Value  string `json:"value" desc:"Translated text (empty restores default)"`
}

// registerTranslations mounts the editor of one language's texts. A text
// entered here replaces the module's wording until it is cleared.
func registerTranslations(kit *aula.Kit, languages *service.Languages) error {
	c := &translationController{kit: kit, languages: languages}
	if err := kit.Permissions().Resource("system.translation", "Translations", "system.translations"); err != nil {
		return err
	}
	resource := kit.Admin().Resource("/system/translations").Name("system.translation")
	resource.Get("list", "", c.list).Summary("List a language's texts").Schema(route.TypedSchema[translationListQuery, core.Map]())
	resource.Put("edit", "", c.update).Summary("Change or restore a text").Use(audited(kit)).Schema(route.TypedSchema[translationUpdateInput, core.Map]())
	return nil
}

func (c *translationController) list(ctx *route.Context) error {
	page, err := c.languages.Translations(ctx.Context(), service.TranslationQuery{
		Locale: ctx.Query[string]("locale"), Module: ctx.Query[string]("module"), Search: ctx.Query[string]("q"),
		Status: ctx.Query[string]("status"), Page: ctx.Query[int]("page"), PageSize: ctx.Query[int]("pageSize"),
	})
	if err != nil {
		return languageFailure(c.kit, ctx, err)
	}
	// A module is named as the role editor names it.
	translate := c.kit.Translator(ctx)
	modules := make([]core.Map, 0, len(page.Modules))
	for _, module := range page.Modules {
		modules = append(modules, core.Map{"value": module, "label": translate(module+".title", module)})
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	return ctx.JSON(core.Map{"data": page.Rows, "meta": core.Map{"total": page.Total, "page": page.Page, "pageSize": page.PageSize, "modules": modules}})
}

func (c *translationController) update(ctx *route.Context) error {
	var request struct {
		Values struct {
			Locale string `json:"locale"`
			Key    string `json:"key"`
			Value  string `json:"value"`
		} `body:"json"`
	}
	if err := ctx.Bind(&request); err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	row, err := c.languages.SetTranslation(ctx.Context(), request.Values.Locale, request.Values.Key, request.Values.Value)
	if err != nil {
		return languageFailure(c.kit, ctx, err)
	}
	return ctx.JSON(core.Map{"data": row})
}
