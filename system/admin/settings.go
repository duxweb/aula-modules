package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/orostore"
)

func registerSettings(kit *aula.Kit) error {
	return aula.Resource[model.Setting](kit, "system.setting", "/settings").
		Summary("Setting").
		Label("Stored settings", "system.settingRecords").
		Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Setting, *oro.ModelQuery[model.Setting]]) {
			configureCRUDDocs(builder, "setting", "settings")
			builder.Format(func(ctx *crud.Context[model.Setting], fields *crud.Formatter[model.Setting]) {
				fields.Field("key").To(&ctx.Model.Key)
				fields.Field("value").To(&ctx.Model.Value)
			}).Before(protectUploadSettings(kit.DB()), crud.CreateAction, crud.EditAction, crud.DeleteAction)
			builder.After(func(ctx *crud.Context[model.Setting]) error {
				reqCtx := ctx.Context.Context()
				return orostore.Database(ctx, kit.DB()).OnCommit(func() { kit.InvalidateBrandingContext(reqCtx) })
			}, crud.CreateAction, crud.EditAction, crud.DeleteAction)

		}).Register()
}
