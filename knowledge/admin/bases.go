package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/route"
)

type basePayload struct {
	Name           *string `json:"name"`
	Description    *string `json:"description"`
	Scope          *string `json:"scope"`
	ScopeID        *string `json:"scope_id"`
	Icon           *string `json:"icon"`
	Color          *string `json:"color"`
	ChunkStrategy  *string `json:"chunk_strategy"`
	ChunkSize      *int    `json:"chunk_size"`
	ChunkOverlap   *int    `json:"chunk_overlap"`
	ChunkDelimiter *string `json:"chunk_delimiter"`
	Enabled        *bool   `json:"enabled"`
}

func (input basePayload) apply(base *model.KnowledgeBase) {
	if input.Name != nil {
		base.Name = strings.TrimSpace(*input.Name)
	}
	if input.Description != nil {
		base.Description = *input.Description
	}
	if input.Scope != nil {
		base.Scope = strings.TrimSpace(*input.Scope)
	}
	if input.ScopeID != nil {
		base.ScopeID = strings.TrimSpace(*input.ScopeID)
	}
	if input.Icon != nil {
		base.Icon = strings.TrimSpace(*input.Icon)
	}
	if input.Color != nil {
		base.Color = strings.TrimSpace(*input.Color)
	}
	if input.ChunkStrategy != nil {
		base.ChunkStrategy = strings.TrimSpace(*input.ChunkStrategy)
	}
	if input.ChunkSize != nil {
		base.ChunkSize = *input.ChunkSize
	}
	if input.ChunkOverlap != nil {
		base.ChunkOverlap = *input.ChunkOverlap
	}
	if input.ChunkDelimiter != nil {
		base.ChunkDelimiter = *input.ChunkDelimiter
	}
	if input.Enabled != nil {
		base.Enabled = *input.Enabled
	}
}

type baseView struct {
	model.KnowledgeBase
	DocCount   int64 `json:"doc_count"`
	ChunkCount int64 `json:"chunk_count"`
	CharCount  int64 `json:"char_count"`
}

func (state *controller) baseLock(ctx *route.Context, id uint64, fn func() error) error {
	return state.Kit.Locker().With(ctx.Context(), fmt.Sprintf("aula:knowledge:base:%d", id), func(callCtx context.Context) error {
		ctx.SetContext(callCtx)
		return fn()
	}, lock.AutoRenew(true))
}

func (state *controller) listBases(ctx *route.Context) error {
	scope := strings.TrimSpace(ctx.Query[string]("scope"))
	scopeID := strings.TrimSpace(ctx.Query[string]("scope_id"))
	enabledParam := strings.TrimSpace(ctx.Query[string]("enabled"))
	search := strings.ToLower(strings.TrimSpace(ctx.Query[string]("search")))

	q := state.Kit.DB().Use[model.KnowledgeBase]()
	if scope != "" {
		q = q.Where("Scope", scope)
	}
	if scopeID != "" {
		q = q.Where("ScopeID", scopeID)
	}
	if enabledParam == "true" {
		q = q.Where("Enabled", true)
	} else if enabledParam == "false" {
		q = q.Where("Enabled", false)
	}
	rows, err := q.OrderByDesc("ID").Get(ctx.Context())
	if err != nil {
		return err
	}
	summaries, err := state.ListBaseSummaries(ctx.Context(), contract.BasesListInput{Scope: scope, ScopeID: scopeID})
	if err != nil {
		return err
	}
	statMap := make(map[uint64]contract.BaseSummary, len(summaries))
	for _, s := range summaries {
		statMap[s.ID] = s
	}

	out := make([]baseView, 0, len(rows))
	for _, b := range rows {
		if b.Scope == "" {
			b.Scope = contract.ScopeGeneral
		}
		if search != "" &&
			!strings.Contains(strings.ToLower(b.Name), search) &&
			!strings.Contains(strings.ToLower(b.Description), search) &&
			!strings.Contains(strings.ToLower(b.Scope), search) &&
			!strings.Contains(strings.ToLower(b.ScopeID), search) {
			continue
		}
		st := statMap[b.ID]
		out = append(out, baseView{
			KnowledgeBase: *b,
			DocCount:      st.DocCount,
			ChunkCount:    st.ChunkCount,
			CharCount:     st.CharCount,
		})
	}
	scopes, err := state.ListScopes(ctx.Context())
	if err != nil {
		return err
	}
	return ctx.JSON(map[string]any{
		"data":   out,
		"scopes": scopes,
		"meta":   map[string]int{"total": len(out)},
	})
}

func (state *controller) getBase(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	b, err := state.KnowledgeBaseAny(ctx.Context(), id)
	if err != nil {
		if errors.Is(err, service.ErrBaseNotFound) {
			return ctx.Error(http.StatusNotFound, err)
		}
		return err
	}
	if b.Scope == "" {
		b.Scope = contract.ScopeGeneral
	}
	summaries, _ := state.ListBaseSummaries(ctx.Context(), contract.BasesListInput{IDs: []uint64{b.ID}})
	var st contract.BaseSummary
	if len(summaries) > 0 {
		st = summaries[0]
	}
	return ctx.JSON(map[string]any{
		"data": baseView{
			KnowledgeBase: *b,
			DocCount:      st.DocCount,
			ChunkCount:    st.ChunkCount,
			CharCount:     st.CharCount,
		},
	})
}

func (state *controller) createBase(ctx *route.Context) error {
	input, err := ctx.Input[basePayload]()
	if err != nil {
		return err
	}
	b := &model.KnowledgeBase{
		Scope:         contract.ScopeGeneral,
		Icon:          "book-open-01",
		Color:         "#3b82f6",
		ChunkStrategy: "heading",
		ChunkSize:     800,
		ChunkOverlap:  100,
		Enabled:       true,
	}
	input.apply(b)
	created, err := state.CreateBase(ctx.Context(), b)
	if err != nil {
		return writeServiceError(ctx, err)
	}
	ctx.Status(http.StatusCreated)
	return ctx.JSON(map[string]any{"data": baseView{KnowledgeBase: *created}})
}

func (state *controller) updateBase(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	input, err := ctx.Input[basePayload]()
	if err != nil {
		return err
	}
	return state.baseLock(ctx, id, func() error {
		updated, err := state.UpdateBase(ctx.Context(), id, func(b *model.KnowledgeBase) {
			input.apply(b)
		})
		if err != nil {
			return writeServiceError(ctx, err)
		}
		summaries, _ := state.ListBaseSummaries(ctx.Context(), contract.BasesListInput{IDs: []uint64{updated.ID}})
		var st contract.BaseSummary
		if len(summaries) > 0 {
			st = summaries[0]
		}
		return ctx.JSON(map[string]any{
			"data": baseView{
				KnowledgeBase: *updated,
				DocCount:      st.DocCount,
				ChunkCount:    st.ChunkCount,
				CharCount:     st.CharCount,
			},
		})
	})
}

func (state *controller) deleteBase(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	return state.baseLock(ctx, id, func() error {
		b, err := state.KnowledgeBaseAny(ctx.Context(), id)
		if err != nil {
			if errors.Is(err, service.ErrBaseNotFound) {
				return ctx.Error(http.StatusNotFound, err)
			}
			return err
		}
		if err := state.DeleteBase(ctx.Context(), b); err != nil {
			return err
		}
		ctx.Status(http.StatusNoContent)
		return nil
	})
}

type rebuildBaseInput struct {
	Async bool `json:"async,omitempty"`
}

func (state *controller) rebuildBase(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	var asyncFlag bool
	if ctx.Request().ContentLength > 0 {
		if parsed, err := ctx.Input[rebuildBaseInput](); err == nil {
			asyncFlag = parsed.Async
		}
	}
	if wantsAsync(ctx, asyncFlag) {
		jobID, err := state.QueueRebuildBase(ctx.Context(), id)
		if err != nil {
			if errors.Is(err, service.ErrBaseNotFound) {
				return ctx.Error(http.StatusNotFound, err)
			}
			return err
		}
		ctx.Status(http.StatusAccepted)
		return ctx.JSON(map[string]any{"data": map[string]any{"status": "processing", "job_id": jobID}})
	}
	return state.baseLock(ctx, id, func() error {
		if _, err := state.KnowledgeBaseAny(ctx.Context(), id); err != nil {
			if errors.Is(err, service.ErrBaseNotFound) {
				return ctx.Error(http.StatusNotFound, err)
			}
			return err
		}
		count, err := state.RebuildBaseIndex(ctx.Context(), id)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": map[string]any{"indexed_chunks": count}})
	})
}

func registerBases(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	admin := kit.Admin().Group
	admin.Get("/knowledge-bases", state.listBases).Name("knowledge.base.list").Summary("List knowledge bases")
	admin.Get("/knowledge-bases/{id}", state.getBase).Name("knowledge.base.show").Summary("Get a knowledge base")
	admin.Post("/knowledge-bases", state.createBase).Name("knowledge.base.create").Summary("Create a knowledge base")
	admin.Put("/knowledge-bases/{id}", state.updateBase).Name("knowledge.base.edit").Summary("Update a knowledge base")
	admin.Delete("/knowledge-bases/{id}", state.deleteBase).Name("knowledge.base.delete").Summary("Delete a knowledge base")
	admin.Post("/knowledge-bases/{id}/rebuild", state.rebuildBase).Name("knowledge.base.rebuild").Meta("labelKey", "knowledge.action.rebuild").Summary("Rebuild full-text index for a knowledge base")

	if err := kit.Permissions().Resource("knowledge.base", "Knowledge bases", "knowledge.bases"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "knowledge.base.list",
		Path:     "/knowledge/bases",
		Module:   "pages/index.js",
		Title:    "Knowledge bases",
		TitleKey: "knowledge.bases",
		Icon:     "book-open-01",
	}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("knowledge.base.list").Icon("book-open-01").Parent("knowledge.content").Sort(10))
}
