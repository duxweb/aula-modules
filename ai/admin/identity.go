package admin

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"

	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/route"
)

func ownerID(ctx *route.Context) (string, error) {
	info, _ := ctx.Locals("runa.auth").(*auth.Info)
	if info == nil || info.Data["id"] == nil {
		return "", ctx.Error(http.StatusUnauthorized, "Authentication is required")
	}
	return fmt.Sprint(info.Data["id"]), nil
}

func randomToken() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return "aula_mcp_" + hex.EncodeToString(value[:]), nil
}
