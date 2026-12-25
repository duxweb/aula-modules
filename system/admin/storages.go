package admin

import (
	"context"
	"fmt"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/filter"
	"github.com/duxweb/runa/crud/orostore"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/route"
)

type storageState struct {
	kit     *aula.Kit
	service *service.StorageService
}

type storageOutput struct {
	Data *model.Storage `json:"data"`
}
type uploadSettingsOutput struct {
	Data service.UploadSettings `json:"data"`
}

func registerStorages(kit *aula.Kit) error {
	state := newStorageState(kit)
	admin := kit.Admin()
	if err := aula.Resource[model.Storage](kit, "system.storage", "/storages").
		Summary("Storage").
		Label("Storage", "system.storages").
		Parent("system.config").Icon("hard-drive").
		FrontendPath("/system/storages").
		Page("pages/storages.json").
		Search("Title", "Name").
		Filters(filter.Eq[bool]("enabled")).
		Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Storage, *oro.ModelQuery[model.Storage]]) {
			configureCRUDDocs(builder, "storage", "storages")
			builder.Actions(crud.ListAction, crud.ShowAction)
		}).Register(); err != nil {
		return err
	}
	admin.Get("/storages/options", func(ctx *route.Context) error {
		rows, err := kit.DB().Use[model.Storage]().Where("Enabled", true).OrderBy("Title").Get(ctx.Context())
		if err != nil {
			return err
		}
		builtin := kit.Translator(ctx)("system.config.builtin", "Built-in local storage")
		// label/value let a Select use the list as options directly.
		items := []map[string]any{{"name": "public", "title": builtin, "driver": "local", "label": builtin, "value": "public"}}
		for _, row := range rows {
			items = append(items, map[string]any{"name": row.Name, "title": row.Title, "driver": row.Driver, "label": row.Title, "value": row.Name})
		}
		return ctx.JSON(map[string]any{"data": items})
	}).Name("system.storage.options").Summary("List enabled upload storage choices").SkipPermission().Schema(route.TypedSchema[emptyInput, map[string]any]())
	audit := audited(kit)
	route.Post[service.StorageInput, storageOutput](admin, "/storages", func(ctx *route.Context, input *service.StorageInput) (*storageOutput, error) {
		var item *model.Storage
		err := state.configure(ctx, func() error { var err error; item, err = state.service.Save(ctx.Context(), 0, *input); return err })
		if err != nil {
			return nil, ctx.Error(http.StatusBadRequest, err)
		}
		return &storageOutput{Data: item}, nil
	}).Name("system.storage.create").Use(audit).Summary("Create a local or S3 storage configuration")
	route.Put[service.StorageInput, storageOutput](admin, "/storages/{id}", func(ctx *route.Context, input *service.StorageInput) (*storageOutput, error) {
		if ctx.Param[uint64]("id") == 0 {
			return nil, ctx.Error(http.StatusBadRequest, "A valid storage identifier is required")
		}
		var item *model.Storage
		err := state.configure(ctx, func() error {
			var err error
			item, err = state.service.Save(ctx.Context(), ctx.Param[uint64]("id"), *input)
			return err
		})
		if err != nil {
			return nil, ctx.Error(http.StatusBadRequest, err)
		}
		return &storageOutput{Data: item}, nil
	}).Name("system.storage.edit").Use(audit).Summary("Update a storage configuration")
	admin.Delete("/storages/{id}", func(ctx *route.Context) error {
		if err := state.configure(ctx, func() error { return state.service.Delete(ctx.Context(), ctx.Param[uint64]("id")) }); err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		return ctx.JSON(map[string]any{"data": map[string]bool{"ok": true}})
	}).Name("system.storage.delete").Use(audit).Summary("Delete an unused storage configuration").
		Schema(route.TypedSchema[struct {
			ID uint64 `param:"id" desc:"Storage configuration ID"`
		}, map[string]any]())

	return nil
}

func (state *storageState) configure(ctx *route.Context, fn func() error) error {
	original := ctx.Context()
	defer ctx.SetContext(original)
	key := "aula:system:storage-config"
	if part := state.kit.Partition(original); part != "" {
		key = fmt.Sprintf("aula:system:p:%d:%s:storage-config", len(part), part)
	}
	return state.kit.Locker().With(ctx.Context(), key, func(callCtx context.Context) error { ctx.SetContext(callCtx); return fn() }, lock.AutoRenew(true))
}

func protectUploadSettings(db *oro.DB) crud.BeforeFunc[model.Setting] {
	return func(ctx *crud.Context[model.Setting]) error {
		if ctx.Model.Key == service.UploadSettingKey {
			return ctx.Context.Error(http.StatusBadRequest, "Use system upload settings to change this value")
		}
		if ctx.Action != crud.CreateAction {
			current := orostore.Database(ctx, db)
			previous, err := current.Use[model.Setting]().Where("ID", ctx.Model.ID).First(ctx.Context.Context())
			if err != nil {
				return err
			}
			if previous != nil && previous.Key == service.UploadSettingKey {
				return ctx.Context.Error(http.StatusBadRequest, "Use system upload settings to change this value")
			}
		}
		return nil
	}
}

func newStorageState(kit *aula.Kit) *storageState {
	root := ""
	if kit.Setup() != nil {
		root = kit.Setup().Root()
	}
	allowPrivate := kit.Config() != nil && kit.Config().Get[bool]("app.system.allow_private_storage_endpoint")

	return &storageState{kit: kit, service: &service.StorageService{
		DB:                    kit.DB(),
		Registry:              kit.Storage(),
		Root:                  root,
		Partition:             kit.Partition,
		AllowPrivateEndpoints: allowPrivate,
	}}
}
