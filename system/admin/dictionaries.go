package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

func registerDictionaries(kit *aula.Kit) error {
	return aula.Resource[model.Dictionary](kit, "system.dictionary", "/dictionaries").
		Summary("Dictionary").
		Label("Dictionaries", "system.dictionaries").
		Parent("system.config").
		FrontendPath("/system/dictionaries").
		Page("pages/dictionaries.json").
		Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Dictionary, *oro.ModelQuery[model.Dictionary]]) {
			configureCRUDDocs(builder, "dictionary", "dictionaries")
			builder.Format(func(ctx *crud.Context[model.Dictionary], fields *crud.Formatter[model.Dictionary]) {
				fields.Field("category").To(&ctx.Model.Category)
				fields.Field("key").To(&ctx.Model.Key)
				fields.Field("label").To(&ctx.Model.Label)
				fields.Field("value").To(&ctx.Model.Value)
				fields.Field("sort").To(&ctx.Model.Sort)
			})

		}).Register()
}
