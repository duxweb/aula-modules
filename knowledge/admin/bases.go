package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/duxweb/aula"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/filter"
	"github.com/duxweb/runa/crud/orostore"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/resource"
	"github.com/duxweb/runa/route"
)

type baseInput struct {
	Name             *string         `json:"name"`
	Description      *string         `json:"description"`
	EmbeddingModelID *uint64         `json:"embedding_model_id"`
	ChunkSize        *int            `json:"chunk_size"`
	ChunkOverlap     *int            `json:"chunk_overlap"`
	Enabled          *bool           `json:"enabled"`
	Driver           *string         `json:"driver"`
	DriverConfig     json.RawMessage `json:"driver_config"`
}

func (input baseInput) apply(base *model.KnowledgeBase) error {
	if input.Driver != nil {
		base.Driver = *input.Driver
	}
	if len(input.DriverConfig) > 0 {
		base.DriverConfig = oro.JSONRaw(input.DriverConfig)
	}
	if input.Name != nil {
		base.Name = strings.TrimSpace(*input.Name)
	}
	if input.Description != nil {
		base.Description = *input.Description
	}
	if input.EmbeddingModelID != nil {
		base.EmbeddingModelID = *input.EmbeddingModelID
	}
	if input.ChunkSize != nil {
		base.ChunkSize = *input.ChunkSize
	}
	if input.ChunkOverlap != nil {
		base.ChunkOverlap = *input.ChunkOverlap
	}
	if input.Enabled != nil {
		base.Enabled = *input.Enabled
	}
	if base.Name == "" || base.EmbeddingModelID == 0 {
		return errors.New("knowledge base name and embedding model are required")
	}
	if base.ChunkSize < 100 || base.ChunkSize > 10000 || base.ChunkOverlap < 0 || base.ChunkOverlap > base.ChunkSize/2 {
		return errors.New("chunk size must be 100 to 10000 and overlap must be at most half the chunk size")
	}
	return nil
}

func (state *controller) baseLock(ctx *route.Context, id uint64, fn func() error) error {
	return state.Kit.Locker().With(ctx.Context(), fmt.Sprintf("aula:knowledge:base:%d", id), func(callCtx context.Context) error {
		ctx.SetContext(callCtx)
		return fn()
	}, lock.AutoRenew(true))
}

func registerBases(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	admin := kit.Admin().Group
	admin.Get("/knowledge/drivers", func(ctx *route.Context) error { return ctx.JSON(map[string]any{"data": state.VectorDrivers.Info()}) }).Name("knowledge.base.drivers").Summary("List vector storage drivers").SkipPermission()
	store := &baseStore{OroStore: orostore.Store[model.KnowledgeBase](state.Kit.DB()), service: state.Service}
	return aula.Resource[model.KnowledgeBase](state.Kit, "knowledge.base", "/knowledge-bases").
		Summary("Knowledge base").
		Label("Knowledge bases", "knowledge.bases").
		Names("embedding_model_id", "embedding_model_name", func(ctx context.Context) (map[string]string, error) {
			names, err := aula.Request(ctx, state.Kit, aiContract.ModelNames, aiContract.ModelNamesInput{})
			if errors.Is(err, aula.ErrNoHandler) {
				return map[string]string{}, nil
			}
			return names, err
		}).
		Parent("knowledge.content").
		FrontendPath("/knowledge/bases").
		Page("pages/bases.json").
		Search("Name", "Description").
		Filters(filter.Eq[bool]("enabled")).
		Store(store).
		Group(func(group *resource.Resource) {
			group.Use(func(next route.Handler) route.Handler {
				return func(ctx *route.Context) error {
					if ctx.Request().Method == http.MethodPut || ctx.Request().Method == http.MethodDelete {
						return state.baseLock(ctx, ctx.Param[uint64]("id"), func() error { return next(ctx) })
					}
					return next(ctx)
				}
			})
		}).CRUD(func(builder *crud.Builder[model.KnowledgeBase, *oro.ModelQuery[model.KnowledgeBase]]) {
		builder.Format(func(ctx *crud.Context[model.KnowledgeBase], fields *crud.Formatter[model.KnowledgeBase]) {
			ctx.Set("base.original", *ctx.Model)
			if ctx.Action == crud.CreateAction {
				*ctx.Model = model.KnowledgeBase{ChunkSize: 1200, ChunkOverlap: 150, Enabled: true, Driver: "database"}
			}
			fields.Field("name").To(&ctx.Model.Name)
			fields.Field("description").To(&ctx.Model.Description)
			fields.Field("embedding_model_id").To(&ctx.Model.EmbeddingModelID)
			fields.Field("chunk_size").To(&ctx.Model.ChunkSize)
			fields.Field("chunk_overlap").To(&ctx.Model.ChunkOverlap)
			fields.Field("enabled").To(&ctx.Model.Enabled)
			fields.Field("driver").To(&ctx.Model.Driver)
		}).Before(func(ctx *crud.Context[model.KnowledgeBase]) error {
			original := ctx.Get[model.KnowledgeBase]("base.original")
			input, err := ctx.Context.Input[baseInput]()
			if err != nil {
				return err
			}
			if ctx.Action == crud.EditAction {
				if original.EmbeddingModelID != ctx.Model.EmbeddingModelID {
					return ctx.Error(http.StatusConflict, "The embedding model is immutable; create a new knowledge base to change it")
				}
				if original.Driver != ctx.Model.Driver || len(input.DriverConfig) > 0 && !sameConfig(original.DriverConfig, input.DriverConfig) {
					return ctx.Error(http.StatusConflict, "Vector storage is immutable; create a new knowledge base to change it")
				}
			}
			if err := input.apply(ctx.Model); err != nil {
				return ctx.Error(http.StatusBadRequest, err)
			}
			return nil
		}, crud.CreateAction, crud.EditAction)
		for _, action := range []crud.Action{crud.CreateAction, crud.EditAction} {
			builder.Route(action).Envelope(route.EnvelopeFunc(func(ctx *route.Context, data any) (any, error) {
				if ctx.StatusCode() >= http.StatusBadRequest {
					return data, nil
				}
				return map[string]any{"data": data}, nil
			}))
		}
		builder.Route(crud.CreateAction).Status(http.StatusCreated).Summary("Create a knowledge base and its vector collection")
		builder.Route(crud.EditAction).Summary("Update a knowledge base")
		builder.Route(crud.DeleteAction).Summary("Delete a knowledge base and its indexed documents").Envelope(route.EnvelopeFunc(func(ctx *route.Context, data any) (any, error) {
			if ctx.StatusCode() >= http.StatusBadRequest {
				return data, nil
			}
			return map[string]any{"data": map[string]bool{"ok": true}}, nil
		}))
	}).Register()
}

// baseStore keeps CRUD's endpoint lifecycle while preserving compensation and
// retryable cleanup across SQL, vector drivers and file storage. A SQL transaction
// cannot cover an external driver; the database vector driver also uses its own
// connection. Only edit uses Oro's ordinary transaction. Create compensates a
// failed collection; delete keeps a disabled record until cleanup succeeds.
type baseStore struct {
	*orostore.OroStore[model.KnowledgeBase]
	service *service.Service
}

func (store *baseStore) Tx(ctx *crud.Context[model.KnowledgeBase], fn func(*crud.Context[model.KnowledgeBase]) error) error {
	if ctx.Action == crud.CreateAction || ctx.Action == crud.DeleteAction {
		return fn(ctx)
	}
	return store.OroStore.Tx(ctx, fn)
}
func (store *baseStore) Create(ctx *crud.Context[model.KnowledgeBase]) (*model.KnowledgeBase, error) {
	return store.service.CreateBase(ctx.Context.Context(), ctx.Model)
}
func (store *baseStore) Delete(ctx *crud.Context[model.KnowledgeBase], _ *oro.ModelQuery[model.KnowledgeBase]) error {
	return store.service.DeleteBase(ctx.Context.Context(), ctx.Model)
}

func sameConfig(first, second []byte) bool {
	var left, right any
	if len(first) > 0 && json.Unmarshal(first, &left) != nil {
		return false
	}
	if len(second) > 0 && json.Unmarshal(second, &right) != nil {
		return false
	}
	a, _ := json.Marshal(left)
	b, _ := json.Marshal(right)
	return string(a) == string(b)
}
