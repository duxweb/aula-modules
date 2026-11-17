package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/route"
)

func registerTokens(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := state.registerTokenRoutes(); err != nil {
		return err
	}
	return kit.Menus().AddTo("ai.ops", menu.Page("ai.mcp-token.list", "MCP tokens").LabelKey("ai.mcpTokens").Path("/ai/mcp-tokens").Page("pages/mcp-tokens.json"))
}

func (state *controller) registerTokenRoutes() error {
	admin := state.Kit.Admin().Group
	admin.Get("/ai/mcp-tokens", func(ctx *route.Context) error {
		owner, err := ownerID(ctx)
		if err != nil {
			return err
		}
		items, err := state.Kit.DB().Use[model.MCPToken]().Where("AdminID", owner).OrderByDesc("ID").Get(ctx.Context())
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": items, "meta": map[string]int{"total": len(items)}})
	}).Name("ai.mcp-token.list").Summary("List MCP tokens")
	admin.Post("/ai/mcp-tokens", func(ctx *route.Context) error {
		owner, err := ownerID(ctx)
		if err != nil {
			return err
		}
		input, err := ctx.Input[createTokenInput]()
		if err != nil {
			return err
		}
		if strings.TrimSpace(input.Name) == "" {
			return ctx.Error(http.StatusBadRequest, "Token name is required")
		}
		token, err := randomToken()
		if err != nil {
			return err
		}
		hash := sha256.Sum256([]byte(token))
		record := &model.MCPToken{Name: input.Name, AdminID: owner, TokenHash: hex.EncodeToString(hash[:]), AllowWrite: input.AllowWrite, ExpiresAt: input.ExpiresAt}
		if _, err := state.Kit.DB().Use[model.MCPToken]().Create(ctx.Context(), record); err != nil {
			return err
		}
		ctx.Status(http.StatusCreated)
		return ctx.JSON(map[string]any{"data": map[string]any{"id": record.ID, "name": record.Name, "token": token, "allow_write": record.AllowWrite, "expires_at": record.ExpiresAt}})
	}).Name("ai.mcp-token.create").Summary("Create an MCP token")
	admin.Delete("/ai/mcp-tokens/{id}", func(ctx *route.Context) error {
		owner, err := ownerID(ctx)
		if err != nil {
			return err
		}
		_, err = state.Kit.DB().Use[model.MCPToken]().Where("ID", ctx.Param[uint64]("id")).Where("AdminID", owner).Update(ctx.Context(), oro.Map{"RevokedAt": time.Now().UTC()})
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": map[string]bool{"ok": true}})
	}).Name("ai.mcp-token.revoke").Summary("Revoke an MCP token")
	return nil
}

type createTokenInput struct {
	Name       string     `json:"name"`
	AllowWrite bool       `json:"allow_write"`
	ExpiresAt  *time.Time `json:"expires_at"`
}
