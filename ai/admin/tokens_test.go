package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
)

func TestProviderSecretsAndRevocableOwnedMCPTokens(t *testing.T) {
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "test encryption key")
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, "", setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "ai.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	app := aula.New().Database(db).Use(ai.Module{})
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		owner := "1"
		if value.(auth.Context).Request().Header.Get("Authorization") == "Bearer other" {
			owner = "2"
		}
		return &auth.Info{Data: map[string]any{"id": owner, "permissions": []string{"*"}}}, nil
	}))
	if err := aula.Handle(app.Kit(), contract.AdminPermissions, func(context.Context, contract.AdminPermissionsInput) (contract.AdminPermissionsOutput, error) {
		return contract.AdminPermissionsOutput{Permissions: []string{"*"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	request := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/admin"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
		return w
	}
	created := request("POST", "/ai/providers", `{"name":"Test","protocol":"openai","api_key":"private-provider-secret","enabled":true}`, "valid")
	if created.Code != 200 && created.Code != 201 {
		t.Fatalf("provider create=%d %s", created.Code, created.Body)
	}
	if strings.Contains(created.Body.String(), "private-provider-secret") || strings.Contains(created.Body.String(), "api_key") {
		t.Fatal("provider credentials leaked")
	}
	var provider struct{ ID uint64 }
	json.Unmarshal(created.Body.Bytes(), &provider)
	original, err := db.Use[model.Provider]().SelectHidden("APIKeyCiphertext").Where("ID", provider.ID).First(ctx)
	if err != nil || original == nil || original.APIKeyCiphertext == "" {
		t.Fatalf("encrypted provider missing: id=%d response=%s record=%#v error=%v", provider.ID, created.Body, original, err)
	}
	if w := request("PUT", fmt.Sprintf("/ai/providers/%d", provider.ID), `{"name":"Edited","api_key":""}`, "valid"); w.Code != 200 {
		t.Fatalf("blank credential edit=%d %s", w.Code, w.Body)
	}
	edited, err := db.Use[model.Provider]().SelectHidden("APIKeyCiphertext").Where("ID", provider.ID).First(ctx)
	if err != nil || edited.APIKeyCiphertext != original.APIKeyCiphertext {
		t.Fatal("blank edit replaced stored credentials")
	}
	tokenResponse := request("POST", "/ai/mcp-tokens", `{"name":"Test client","allow_write":false}`, "valid")
	if tokenResponse.Code != 201 {
		t.Fatalf("token create=%d %s", tokenResponse.Code, tokenResponse.Body)
	}
	var token struct {
		Data struct {
			ID    uint64
			Token string
		}
	}
	json.Unmarshal(tokenResponse.Body.Bytes(), &token)
	if token.Data.ID == 0 || token.Data.Token == "" {
		t.Fatal("token identifier or one-time secret is missing")
	}
	stored, err := db.Use[model.MCPToken]().Where("ID", token.Data.ID).First(ctx)
	if err != nil || stored == nil || stored.ExpiresAt != nil || stored.RevokedAt != nil {
		t.Fatalf("optional token timestamps must remain null: record=%#v error=%v", stored, err)
	}
	if w := request("GET", "/ai/mcp-tokens", "", "other"); strings.Contains(w.Body.String(), "Test client") {
		t.Fatal("another owner's token was listed")
	}
	if w := request("GET", "/ai/mcp-tokens", "", "valid"); strings.Contains(w.Body.String(), token.Data.Token) || strings.Contains(w.Body.String(), "token_hash") {
		t.Fatal("MCP secret leaked in token list")
	}
	state := app.Kit().RouteRegistry().Services()["aula.ai"].(*service.Service)
	mcpRequest := httptest.NewRequest(http.MethodPost, "/api/mcp/ai", nil)
	mcpRequest.Header.Set("Authorization", "Bearer "+token.Data.Token)
	identity, err := state.ResolveMCPIdentity(ctx, mcpRequest)
	if err != nil || identity.AdminID != "1" || identity.AllowWrite {
		t.Fatalf("MCP identity=%v,%v", identity, err)
	}
	if w := request("DELETE", fmt.Sprintf("/ai/mcp-tokens/%d", token.Data.ID), "", "valid"); w.Code != 200 {
		t.Fatalf("token revoke=%d %s", w.Code, w.Body)
	}
	if _, err := state.ResolveMCPIdentity(ctx, mcpRequest); err == nil {
		t.Fatal("revoked token authenticated")
	}
	_, err = db.Use[model.MCPToken]().Where("ID", token.Data.ID).Update(ctx, oro.Map{"RevokedAt": nil, "ExpiresAt": time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.ResolveMCPIdentity(ctx, mcpRequest); err == nil {
		t.Fatal("expired token authenticated")
	}
}
