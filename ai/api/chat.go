package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/cloudwego/eino/adk"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/runa/ai/uistream"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/route"
)

func registerChat(kit *aula.Kit, state *service.Service) error {
	kit.Admin().Group.Post("/ai/chat", func(ctx *route.Context) error {
		owner, err := ownerID(ctx)
		if err != nil {
			return err
		}
		ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, 4<<20)
		input, err := ctx.Input[service.ChatInput]()
		if err != nil {
			return err
		}
		info, _ := ctx.Locals("runa.auth").(*auth.Info)
		can := func(permission string) bool { return kit.Auth().Checker().Check(ctx, info, permission) == nil }
		return state.Chat(ctx.Context(), owner, *input, can, func(callCtx context.Context, events *adk.AsyncIterator[*adk.AgentEvent], options uistream.StreamOptions) error {
			return uistream.WriteResponse(ctx.Response(), callCtx, events, options)
		})
	}).Name("ai.assistant.chat").Summary("Send a message to an assistant")
	return nil
}
func ownerID(ctx *route.Context) (string, error) {
	info, _ := ctx.Locals("runa.auth").(*auth.Info)
	if info == nil || info.Data["id"] == nil {
		return "", ctx.Error(http.StatusUnauthorized, "Authentication is required")
	}
	return fmt.Sprint(info.Data["id"]), nil
}
