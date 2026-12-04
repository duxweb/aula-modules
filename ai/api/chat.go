package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/cloudwego/eino/adk"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/runa/ai/uistream"
	"github.com/duxweb/runa/route"
)

func registerChat(kit *aula.Kit, state *service.Service) error {
	kit.Admin().Group.Post("/ai/chat", func(ctx *route.Context) error {
		owner, err := aula.OwnerID(ctx)
		if err != nil {
			return err
		}
		ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, 4<<20)
		input, err := ctx.Input[service.ChatInput]()
		if err != nil {
			return err
		}
		can := func(permission string) bool { return aula.Allowed(kit, ctx, permission) }
		err = state.Chat(ctx.Context(), owner, *input, can, func(callCtx context.Context, events *adk.AsyncIterator[*adk.AgentEvent], options uistream.StreamOptions) error {
			return uistream.WriteResponse(ctx.Response(), callCtx, events, options)
		})
		// A refusal the reader can act on, such as no agent being set up, is
		// told in the reader's language; the panel shows the message as is.
		var refused *service.InputError
		if errors.As(err, &refused) && refused.Code != "" {
			return &service.InputError{Status: refused.Status, Code: refused.Code, Message: kit.Translator(ctx)("ai.chat.error."+refused.Code, refused.Message)}
		}
		return err
	}).Name("ai.assistant.chat").Meta("labelKey", "ai.action.chat").Summary("Send a message to an assistant")
	return nil
}
