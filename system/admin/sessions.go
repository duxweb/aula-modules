package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type revokeSessionsInput struct {
	ID uint64 `param:"id" desc:"Administrator ID"`
}

func registerSessionRevocation(kit *aula.Kit) {
	svc := &service.Service{DB: kit.DB()}
	kit.Admin().Post("/administrators/{id}/revoke-sessions", func(ctx *route.Context) error {
		actorID := signedInID(ctx)
		token := auth.Header("Authorization").Token(ctx)
		if actorID == 0 || token == "" {
			return ctx.Error(http.StatusUnauthorized, "Authentication is required")
		}
		targetID, err := strconv.ParseUint(ctx.Param[string]("id"), 10, 64)
		if err != nil || targetID == 0 {
			return ctx.Error(http.StatusNotFound, service.ErrSessionRevocationTargetNotFound)
		}
		revoked, err := svc.RevokeSessions(ctx.Context(), actorID, targetID, token, ctx.Request().RemoteAddr)
		switch {
		case errors.Is(err, service.ErrSessionRevocationTargetNotFound):
			return ctx.Error(http.StatusNotFound, err)
		case errors.Is(err, service.ErrSessionRevocationForbidden):
			return ctx.Error(http.StatusForbidden, err)
		case err != nil:
			return err
		}
		return ctx.JSON(core.Map{"data": core.Map{"revoked": revoked}})
	}).Name(service.SessionRevocationAction).Summary("Revoke administrator sessions").
		Meta("module", "system").Meta("labelKey", "system.action.revoke_sessions").
		Schema(route.TypedSchema[revokeSessionsInput, core.Map]())
}
