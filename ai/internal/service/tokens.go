package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/runa/ai/mcp"
	"github.com/duxweb/runa/auth"
)

func (state *Service) ResolveMCPIdentity(ctx context.Context, request *http.Request) (mcp.Identity, error) {
	const prefix = "Bearer "
	header := request.Header.Get("Authorization")
	if !strings.HasPrefix(header, prefix) {
		return mcp.Identity{}, errors.New("bearer token is required")
	}
	hash := sha256.Sum256([]byte(strings.TrimSpace(strings.TrimPrefix(header, prefix))))
	value := hex.EncodeToString(hash[:])
	token, err := state.Kit.DB().Use[model.MCPToken]().Where("TokenHash", value).First(ctx)
	if err != nil {
		return mcp.Identity{}, err
	}
	if token == nil || token.RevokedAt != nil || (token.ExpiresAt != nil && !token.ExpiresAt.After(time.Now())) {
		return mcp.Identity{}, errors.New("MCP token is invalid or expired")
	}
	adminID, err := parseAdminID(token.AdminID)
	if err != nil {
		return mcp.Identity{}, err
	}
	permissions, err := aula.Request(ctx, state.Kit, contract.AdminPermissions, contract.AdminPermissionsInput{AdminID: adminID})
	if err != nil {
		return mcp.Identity{}, err
	}
	info := &auth.Info{Name: "ai-mcp", Method: "bearer", Data: map[string]any{"id": adminID, "permissions": permissions.Permissions}}
	return mcp.Identity{
		AdminID:    token.AdminID,
		AllowWrite: token.AllowWrite,
		Context:    func(ctx context.Context) context.Context { return auth.WithInfo(ctx, info) },
		Can: func(permission string) bool {
			return state.Kit.Auth().Checker().Check(request, info, permission) == nil
		},
	}, nil
}
