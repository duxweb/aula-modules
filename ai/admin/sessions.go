package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/uistream"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/route"
)

func registerSessions(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := state.registerSessionRoutes(); err != nil {
		return err
	}
	return kit.Menus().AddTo("ai.agents", menu.Page("ai.session.list", "Sessions").LabelKey("ai.sessions").Path("/ai/sessions").Page("pages/sessions.json"))
}

func (state *controller) registerSessionRoutes() error {
	admin := state.Kit.Admin().Group
	admin.Get("/agent-sessions", func(ctx *route.Context) error {
		ownerID, err := ownerID(ctx)
		if err != nil {
			return err
		}
		items, err := state.Sessions.List(ctx.Context(), ownerID)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": items, "meta": map[string]int{"total": len(items)}})
	}).Name("ai.session.list").Summary("List assistant sessions")
	admin.Get("/agent-sessions/{id}/messages", func(ctx *route.Context) error {
		ownerID, err := ownerID(ctx)
		if err != nil {
			return err
		}
		history, err := state.Sessions.History(ctx.Context(), ownerID, ctx.Param[string]("id"))
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		messages := make([]*schema.Message, 0, len(history))
		for _, item := range history {
			messages = append(messages, item.Value)
		}
		return ctx.JSON(map[string]any{"data": uistream.Messages(messages)})
	}).Name("ai.session.messages").Summary("Read assistant session messages")
	return state.registerSessionExtras()
}

func (state *controller) registerSessionExtras() error {
	admin := state.Kit.Admin().Group
	admin.Get("/agent-sessions/{id}", func(ctx *route.Context) error {
		owner, err := ownerID(ctx)
		if err != nil {
			return err
		}
		value, err := state.Sessions.Get(ctx.Context(), owner, ctx.Param[string]("id"))
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		history, err := state.Sessions.History(ctx.Context(), owner, value.ID)
		if err != nil {
			return err
		}
		messages := make([]*schema.Message, 0, len(history))
		for _, message := range history {
			messages = append(messages, message.Value)
		}
		return ctx.JSON(map[string]any{"data": map[string]any{"id": value.ID, "title": value.Title, "model": value.Model, "assistant_id": value.AssistantID, "messages": uistream.Messages(messages)}})
	}).Name("ai.session.show").Summary("Read a conversation and its messages")
	admin.Put("/agent-sessions/{id}", func(ctx *route.Context) error {
		owner, err := ownerID(ctx)
		if err != nil {
			return err
		}
		input, err := ctx.Input[struct {
			Title   *string `json:"title"`
			ModelID uint64  `json:"modelId"`
		}]()
		if err != nil {
			return err
		}
		if input.Title != nil {
			value := strings.TrimSpace(*input.Title)
			if value == "" || len([]rune(value)) > 255 {
				return ctx.Error(http.StatusBadRequest, "A title of at most 255 characters is required")
			}
			*input.Title = value
		}
		id := ctx.Param[string]("id")
		return state.Kit.Locker().With(ctx.Context(), "aula:ai:session:"+owner+":"+id, func(callCtx context.Context) error {
			if _, err := state.Sessions.Get(callCtx, owner, id); err != nil {
				return ctx.Error(http.StatusNotFound, err)
			}
			if input.ModelID != 0 {
				approvals, err := state.Kit.DB().Use[model.Approval]().Where("OwnerID", owner).Where("SessionID", id).Where("Finished", false).Count(callCtx)
				if err != nil {
					return err
				}
				pending, err := state.Kit.DB().Use[model.PendingTool]().Where("OwnerID", owner).Where("SessionID", id).Where("Status", "!=", "completed").Where("Status", "!=", "cancelled").Count(callCtx)
				if err != nil {
					return err
				}
				if approvals+pending > 0 {
					return ctx.Error(http.StatusConflict, "Complete pending tool calls before switching models")
				}
				if _, _, _, err := state.ChatModel(callCtx, input.ModelID); err != nil {
					return ctx.Error(http.StatusBadRequest, err)
				}
				if err := state.Sessions.SetModel(callCtx, owner, id, strconv.FormatUint(input.ModelID, 10)); err != nil {
					return err
				}
			}
			if input.Title != nil {
				if err := state.Sessions.Rename(callCtx, owner, id, *input.Title); err != nil {
					return err
				}
			}
			value, err := state.Sessions.Get(callCtx, owner, id)
			if err != nil {
				return err
			}
			return ctx.JSON(map[string]any{"data": value})
		}, lock.AutoRenew(true))
	}).Name("ai.session.edit").Summary("Rename a conversation or select its model")
	admin.Delete("/agent-sessions/{id}", func(ctx *route.Context) error {
		owner, err := ownerID(ctx)
		if err != nil {
			return err
		}
		id := ctx.Param[string]("id")
		return state.Kit.Locker().With(ctx.Context(), "aula:ai:session:"+owner+":"+id, func(callCtx context.Context) error {
			if err := state.Sessions.Delete(callCtx, owner, id); err != nil {
				return ctx.Error(http.StatusNotFound, err)
			}
			if _, err := state.Kit.DB().Use[model.Approval]().Where("OwnerID", owner).Where("SessionID", id).Where("Finished", false).Update(callCtx, oro.Map{"Finished": true, "Status": "cancelled"}); err != nil {
				return err
			}
			if _, err := state.Kit.DB().Use[model.PendingTool]().Where("OwnerID", owner).Where("SessionID", id).Update(callCtx, oro.Map{"Status": "cancelled"}); err != nil {
				return err
			}
			return ctx.JSON(map[string]any{"data": map[string]bool{"ok": true}})
		}, lock.AutoRenew(true))
	}).Name("ai.session.delete").Summary("Delete an owned conversation")
	return nil
}
