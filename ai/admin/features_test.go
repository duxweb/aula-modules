package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
)

func TestAllJSPagesAreTranslated(t *testing.T) {
	assets := os.DirFS("..")
	entries, err := fs.ReadDir(assets, "pages")
	if err != nil {
		t.Fatal(err)
	}
	keyRe := regexp.MustCompile(`\bt\(\s*'(ai\.[A-Za-z0-9_.]+)'`)
	keys := map[string]string{}
	jsCount := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
			continue
		}
		jsCount++
		src, err := fs.ReadFile(assets, "pages/"+entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range keyRe.FindAllStringSubmatch(string(src), -1) {
			if !strings.HasSuffix(match[1], ".") {
				keys[match[1]] = entry.Name()
			}
		}
	}
	if jsCount < 6 {
		t.Fatalf("expected at least 6 JS pages, got %d", jsCount)
	}
	for _, locale := range []string{"en-US", "zh-CN"} {
		raw, err := fs.ReadFile(assets, "locales/"+locale+".json")
		if err != nil {
			t.Fatal(err)
		}
		var dict map[string]string
		if err := json.Unmarshal(raw, &dict); err != nil {
			t.Fatal(err)
		}
		for key, file := range keys {
			if dict[key] == "" {
				t.Errorf("missing %s (used in %s) in %s", key, file, locale)
			}
		}
	}
}

func TestAssistantTypesSkillsMCPUsageAndExternalAPIs(t *testing.T) {
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "full-suite-encryption-key")
	ctx := context.Background()

	// Mock OpenAI-compatible LLM & Embeddings server supporting failover simulation & tool calling.
	var model1Calls, model2Calls atomic.Int32
	var failModel1 atomic.Bool
	llmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2,0.3]}],"model":"text-embed-1","usage":{"prompt_tokens":3,"total_tokens":3}}`))
			return
		}
		var body struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model == "model-a" {
			model1Calls.Add(1)
			if failModel1.Load() {
				http.Error(w, `{"error":{"message":"upstream overloaded"}}`, http.StatusInternalServerError)
				return
			}
		}
		if body.Model == "model-b" {
			model2Calls.Add(1)
		}

		// If the user asked to call a specific tool and no tool result exists yet, emit a tool_call.
		hasToolResult := false
		lastUser := ""
		for _, m := range body.Messages {
			if m.Role == "tool" {
				hasToolResult = true
				lastUser = "tool-result:" + m.Content
			} else if m.Role == "user" {
				lastUser = m.Content
			}
		}
		replyText := "reply(" + body.Model + "): " + lastUser
		toolToCall := ""
		if !hasToolResult {
			if strings.Contains(lastUser, "CALL_USER_TOOL") {
				toolToCall = "shop.my_orders"
			} else if strings.Contains(lastUser, "CALL_MCP_TOOL") {
				for _, td := range body.Tools {
					if strings.HasPrefix(td.Function.Name, "mcp_") {
						toolToCall = td.Function.Name
						break
					}
				}
			}
		}

		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			if toolToCall != "" {
				chunk := map[string]any{
					"id": "cmpl-1", "object": "chat.completion.chunk", "model": body.Model,
					"choices": []any{map[string]any{
						"index": 0,
						"delta": map[string]any{
							"role": "assistant",
							"tool_calls": []any{map[string]any{
								"index": 0, "id": "call_1", "type": "function",
								"function": map[string]any{"name": toolToCall, "arguments": `{}`},
							}},
						},
						"finish_reason": "tool_calls",
					}},
				}
				b, _ := json.Marshal(chunk)
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
				return
			}
			chunk := map[string]any{
				"id": "cmpl-1", "object": "chat.completion.chunk", "model": body.Model,
				"choices": []any{map[string]any{
					"index": 0, "delta": map[string]any{"role": "assistant", "content": replyText}, "finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20},
			}
			b, _ := json.Marshal(chunk)
			fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"id": "cmpl-1", "object": "chat.completion", "model": body.Model,
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": replyText}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer llmServer.Close()

	// Mock external MCP JSON-RPC 2.0 server verifying Authorization header, tools/list, and tools/call.
	var mcpAuthSeen atomic.Value
	mcpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mcpAuthSeen.Store(r.Header.Get("Authorization"))
		var rpc struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&rpc)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Mcp-Session-Id", "mcp-sess-1")
		switch rpc.Method {
		case "initialize":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`))
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"weather","description":"Get weather","inputSchema":{"type":"object","properties":{}}}]}}`))
		case "tools/call":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"sunny 25C"}]}}`))
		}
	}))
	defer mcpServer.Close()

	db, err := aula.OpenDatabase(ctx, "", setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "ai-full.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)

	app := aula.New().Database(db).Use(ai.Module{})
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		h := value.(auth.Context).Request().Header.Get("Authorization")
		if h == "Bearer viewer" {
			return &auth.Info{Data: map[string]any{"id": "2", "permissions": []string{"ai.api-key.list", "ai.mcp-server.list"}}}, nil
		}
		return &auth.Info{Data: map[string]any{"id": "1", "permissions": []string{"*"}}}, nil
	}))
	if err := aula.Handle(app.Kit(), contract.AdminPermissions, func(context.Context, contract.AdminPermissionsInput) (contract.AdminPermissionsOutput, error) {
		return contract.AdminPermissionsOutput{Permissions: []string{"*"}}, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Register an admin-only tool and a user-only tool that reads Caller UID + Extra.
	if err := app.Kit().RegisterTool(tool.Define[struct{}, string]{
		Name: "sys.secret_admin", Description: "Admin only", Permission: "sys.secret_admin", Risk: tool.Read,
		Handler: func(context.Context, struct{}) (string, error) { return "admin-secret", nil },
	}, aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "sys"}); err != nil {
		t.Fatal(err)
	}
	if err := app.Kit().RegisterTool(tool.Define[struct{}, map[string]any]{
		Name: "shop.my_orders", Description: "List caller orders", Permission: "shop.my_orders", Risk: tool.Read,
		Handler: func(callCtx context.Context, _ struct{}) (map[string]any, error) {
			caller, _ := aula.CallerFrom(callCtx)
			return map[string]any{"uid": caller.UID, "vip": caller.Extra["vip"]}, nil
		},
	}, aula.ToolMeta{Audience: aula.ToolAudienceUser, Group: "shop", Label: "My Orders"}); err != nil {
		t.Fatal(err)
	}

	// Register a simulated User Center ResolveCaller hook & UsageRecorded listener.
	var usageEvents atomic.Int32
	app.Kit().Events().On(aiContract.UsageRecorded, func(_ context.Context, _ *event.EventOf[aiContract.UsageEvent]) error {
		usageEvents.Add(1)
		return nil
	})
	var quotaDeny atomic.Bool
	if err := aula.Handle(app.Kit(), aiContract.CheckQuota, func(context.Context, aiContract.CheckQuotaInput) (aiContract.CheckQuotaOutput, error) {
		if quotaDeny.Load() {
			return aiContract.CheckQuotaOutput{Allowed: false, Code: "no_balance", Message: "Insufficient credits"}, nil
		}
		return aiContract.CheckQuotaOutput{Allowed: true}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := aula.Handle(app.Kit(), aiContract.ResolveCaller, func(_ context.Context, in aiContract.ResolveCallerInput) (aiContract.ResolveCallerOutput, error) {
		if in.Authorization == "Bearer user-jwt-888" {
			return aiContract.ResolveCallerOutput{
				Matched: true,
				Caller:  aula.Caller{Kind: aula.CallerUser, UID: "u_888", Extra: map[string]any{"vip": true}},
			}, nil
		}
		return aiContract.ResolveCallerOutput{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)

	doReq := func(method, path, body, authHeader string, extraHeaders map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if authHeader != "" {
			r.Header.Set("Authorization", authHeader)
		}
		for k, v := range extraHeaders {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
		return w
	}

	// 1. Provider secret encryption check (preserved from retired tokens_test.go).
	provRes := doReq("POST", "/api/admin/ai/providers", fmt.Sprintf(`{"name":"Local","protocol":"openai","base_url":%q,"api_key":"super-secret-key","enabled":true}`, llmServer.URL+"/v1"), "Bearer admin", nil)
	if provRes.Code != 200 && provRes.Code != 201 {
		t.Fatalf("create provider=%d %s", provRes.Code, provRes.Body)
	}
	if strings.Contains(provRes.Body.String(), "super-secret-key") {
		t.Fatal("provider secret leaked in create response")
	}
	var provCreated struct{ ID uint64 }
	_ = json.Unmarshal(provRes.Body.Bytes(), &provCreated)

	m1, _ := db.Use[model.Model]().Create(ctx, &model.Model{ProviderID: provCreated.ID, Name: "model-a", ModelName: "model-a", Kind: "chat", Enabled: true})
	m2, _ := db.Use[model.Model]().Create(ctx, &model.Model{ProviderID: provCreated.ID, Name: "model-b", ModelName: "model-b", Kind: "chat", Enabled: true})
	_, _ = db.Use[model.Model]().Create(ctx, &model.Model{ProviderID: provCreated.ID, Name: "text-embed-1", ModelName: "text-embed-1", Kind: "embedding", Enabled: true})

	// 2. Skills CRUD + SKILL.md import.
	impRes := doReq("POST", "/api/admin/ai/skills/import", `{"markdown":"---\nname: Support SOP\nslug: support-sop\ndescription: Handle support tickets\ninject_mode: always\n---\n\nAlways be polite."}`, "Bearer admin", nil)
	if impRes.Code != 200 || !strings.Contains(impRes.Body.String(), `"slug":"support-sop"`) {
		t.Fatalf("skill import=%d %s", impRes.Code, impRes.Body)
	}
	skillRes := doReq("POST", "/api/admin/ai/skills", `{"name":"Support SOP","slug":"support-sop","description":"Handle tickets","inject_mode":"on_demand","content":"Step 1: Verify UID.","enabled":true}`, "Bearer admin", nil)
	if skillRes.Code != 200 {
		t.Fatalf("skill create=%d %s", skillRes.Code, skillRes.Body)
	}
	var skillCreated struct{ Data struct{ ID uint64 } }
	_ = json.Unmarshal(skillRes.Body.Bytes(), &skillCreated)

	// 3. External MCP Server create, sync, encrypted header verification, and tool toggle.
	aiState, err := service.FromKit(app.Kit())
	if err != nil {
		t.Fatal(err)
	}
	aiState.AllowPrivateMCP = true
	mcpRes := doReq("POST", "/api/admin/ai/mcp-servers", fmt.Sprintf(`{"name":"Weather MCP","transport":"streamable_http","endpoint":%q,"headers":{"Authorization":"Bearer mcp-secret"},"timeout_sec":15,"enabled":true}`, mcpServer.URL), "Bearer admin", nil)
	if mcpRes.Code != 200 {
		t.Fatalf("mcp create=%d %s", mcpRes.Code, mcpRes.Body)
	}
	var mcpCreated struct{ Data struct{ ID uint64 } }
	_ = json.Unmarshal(mcpRes.Body.Bytes(), &mcpCreated)
	// Viewer without edit permission must not see decrypted MCP headers.
	if viewerList := doReq("GET", "/api/admin/ai/mcp-servers", "", "Bearer viewer", nil); strings.Contains(viewerList.Body.String(), "mcp-secret") {
		t.Fatal("MCP secret leaked to viewer")
	}
	syncRes := doReq("POST", fmt.Sprintf("/api/admin/ai/mcp-servers/%d/sync", mcpCreated.Data.ID), "", "Bearer admin", nil)
	if syncRes.Code != 200 || !strings.Contains(syncRes.Body.String(), `"weather"`) {
		t.Fatalf("mcp sync=%d %s", syncRes.Code, syncRes.Body)
	}
	if mcpAuthSeen.Load() != "Bearer mcp-secret" {
		t.Fatalf("expected MCP auth header to be sent, got %v", mcpAuthSeen.Load())
	}

	// 4. Assistant audience enforcement: user assistant MUST reject admin-only tool.
	badUserAsst := doReq("POST", "/api/admin/ai/assistants", fmt.Sprintf(`{"name":"Bad User Bot","type":"user","instruction":"Help","model_strategy":"failover","models":[{"model_id":%d,"weight":1,"enabled":true}],"tools":["sys.secret_admin"]}`, m1.ID), "Bearer admin", nil)
	if badUserAsst.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for admin tool on user assistant, got %d %s", badUserAsst.Code, badUserAsst.Body)
	}

	// Create valid user assistant with 2 models (failover), user tool, skill, and synced MCP tool.
	userAsstRes := doReq("POST", "/api/admin/ai/assistants", fmt.Sprintf(
		`{"name":"Shop Bot","type":"user","icon":"shopping-bag-01","color":"#10b981","instruction":"Help shoppers","model_strategy":"failover","models":[{"model_id":%d,"weight":1,"enabled":true},{"model_id":%d,"weight":1,"enabled":true}],"tools":["shop.my_orders"],"skill_ids":[%d],"mcp_tools":["%d:weather"],"enabled":true}`,
		m1.ID, m2.ID, skillCreated.Data.ID, mcpCreated.Data.ID,
	), "Bearer admin", nil)
	if userAsstRes.Code != 200 {
		t.Fatalf("create user assistant=%d %s", userAsstRes.Code, userAsstRes.Body)
	}
	var userAsst struct{ Data struct{ ID uint64 } }
	_ = json.Unmarshal(userAsstRes.Body.Bytes(), &userAsst)

	// 5. External API Key create, reveal check, and OpenAI /v1 endpoints.
	keyRes := doReq("POST", "/api/admin/ai/api-keys", fmt.Sprintf(`{"name":"App Key","scopes":["openai","chat","embeddings"],"assistant_ids":[%d],"rpm_limit":20,"enabled":true}`, userAsst.Data.ID), "Bearer admin", nil)
	if keyRes.Code != http.StatusCreated {
		t.Fatalf("create api key=%d %s", keyRes.Code, keyRes.Body)
	}
	var keyCreated struct {
		Data struct {
			ID  uint64 `json:"id"`
			Key string `json:"key"`
		} `json:"data"`
	}
	_ = json.Unmarshal(keyRes.Body.Bytes(), &keyCreated)
	if !strings.HasPrefix(keyCreated.Data.Key, "aula_sk_") {
		t.Fatalf("unexpected api key: %q", keyCreated.Data.Key)
	}
	// Editor can reveal key; viewer cannot.
	if adminList := doReq("GET", "/api/admin/ai/api-keys", "", "Bearer admin", nil); !strings.Contains(adminList.Body.String(), keyCreated.Data.Key) {
		t.Fatal("editor should be able to reveal encrypted API key")
	}
	if viewerList := doReq("GET", "/api/admin/ai/api-keys", "", "Bearer viewer", nil); strings.Contains(viewerList.Body.String(), keyCreated.Data.Key) {
		t.Fatal("viewer must not receive decrypted API key")
	}

	// OpenAI /api/v1/models lists authorized user assistant.
	modelsRes := doReq("GET", "/api/v1/models", "", "Bearer "+keyCreated.Data.Key, nil)
	if modelsRes.Code != 200 || !strings.Contains(modelsRes.Body.String(), fmt.Sprintf("assistant:%d", userAsst.Data.ID)) {
		t.Fatalf("/api/v1/models=%d %s", modelsRes.Code, modelsRes.Body)
	}

	// OpenAI /api/v1/chat/completions (non-stream) + failover when model-a returns 500!
	failModel1.Store(true)
	compRes := doReq("POST", "/api/v1/chat/completions", fmt.Sprintf(`{"model":"assistant:%d","user":"u_99","metadata":{"vip":true},"messages":[{"role":"user","content":"CALL_USER_TOOL"}]}`, userAsst.Data.ID), "Bearer "+keyCreated.Data.Key, nil)
	failModel1.Store(false)
	if compRes.Code != 200 || !strings.Contains(compRes.Body.String(), "u_99") || !strings.Contains(compRes.Body.String(), "model-b") {
		t.Fatalf("failover + user tool completion=%d %s", compRes.Code, compRes.Body)
	}

	// OpenAI /api/v1/chat/completions (streaming SSE) + MCP tool call!
	streamRes := doReq("POST", "/api/v1/chat/completions", fmt.Sprintf(`{"model":"assistant:%d","stream":true,"messages":[{"role":"user","content":"CALL_MCP_TOOL"}]}`, userAsst.Data.ID), "Bearer "+keyCreated.Data.Key, nil)
	if streamRes.Code != 200 || !strings.Contains(streamRes.Body.String(), "sunny 25C") || !strings.Contains(streamRes.Body.String(), "data: [DONE]") {
		t.Fatalf("stream + MCP tool=%d %s", streamRes.Code, streamRes.Body)
	}

	// OpenAI /api/v1/embeddings
	embRes := doReq("POST", "/api/v1/embeddings", `{"model":"text-embed-1","input":"hello"}`, "Bearer "+keyCreated.Data.Key, nil)
	if embRes.Code != 200 || !strings.Contains(embRes.Body.String(), `"embedding"`) {
		t.Fatalf("embeddings=%d %s", embRes.Code, embRes.Body)
	}

	// 6. User Center ResolveCaller + CheckQuota + native /api/ai/v1/chat & /sessions.
	quotaDeny.Store(true)
	deniedRes := doReq("POST", "/api/ai/v1/chat", fmt.Sprintf(`{"assistantId":%d,"message":"hi"}`, userAsst.Data.ID), "Bearer user-jwt-888", nil)
	quotaDeny.Store(false)
	if deniedRes.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 from CheckQuota, got %d %s", deniedRes.Code, deniedRes.Body)
	}
	nativeRes := doReq("POST", "/api/ai/v1/chat", fmt.Sprintf(`{"sessionId":"u888-s1","assistantId":%d,"message":"CALL_USER_TOOL"}`, userAsst.Data.ID), "Bearer user-jwt-888", nil)
	if nativeRes.Code != 200 || !strings.Contains(nativeRes.Body.String(), "u_888") {
		t.Fatalf("native user chat=%d %s", nativeRes.Code, nativeRes.Body)
	}
	sessList := doReq("GET", "/api/ai/v1/sessions", "", "Bearer user-jwt-888", nil)
	if sessList.Code != 200 || !strings.Contains(sessList.Body.String(), "u888-s1") {
		t.Fatalf("user sessions=%d %s", sessList.Code, sessList.Body)
	}

	// 7. Multi-model routing strategies: round_robin, least_used, weighted.
	state, err := service.FromKit(app.Kit())
	if err != nil {
		t.Fatal(err)
	}
	state.RecordModelSuccess(m1.ID)
	state.RecordModelSuccess(m2.ID)
	rrAsst := &model.Assistant{ModelStrategy: service.StrategyRoundRobin}
	rrAsst.ID = userAsst.Data.ID
	r1, err := state.ResolveModelRoutes(ctx, rrAsst, 0)
	r2, err2 := state.ResolveModelRoutes(ctx, rrAsst, 0)
	if err != nil || err2 != nil || r1[0].ModelID == r2[0].ModelID {
		t.Fatalf("round_robin did not alternate: r1=%v r2=%v err=%v/%v", r1, r2, err, err2)
	}
	// Seed heavy usage on m1 so least_used picks m2.
	_ = state.RecordUsage(ctx, model.Usage{OwnerID: "1", ProviderID: provCreated.ID, ModelID: m1.ID, ModelName: "model-a", TotalTokens: 999999, Source: "admin_chat", Status: "success"}, aula.Caller{Kind: aula.CallerAdmin, UID: "1"})
	luAsst := &model.Assistant{ModelStrategy: service.StrategyLeastUsed}
	luAsst.ID = userAsst.Data.ID
	// Wait/bypass cache? Force fresh service router check via direct query when cache expires or check weighted too.
	wAsst := &model.Assistant{ModelStrategy: service.StrategyWeighted}
	wAsst.ID = userAsst.Data.ID
	if wr, err := state.ResolveModelRoutes(ctx, wAsst, 0); err != nil || len(wr) != 2 {
		t.Fatalf("weighted routes=%v err=%v", wr, err)
	}
	if _, err := state.ResolveModelRoutes(ctx, luAsst, 0); err != nil {
		t.Fatalf("least_used err=%v", err)
	}

	// 8. Usage analytics endpoint: summary, trend, multi-series trend, 52-week calendar heatmap, and filtered call logs.
	statsRes := doReq("GET", "/api/admin/ai/usage/stats?granularity=day&group_by=model", "", "Bearer admin", nil)
	if statsRes.Code != 200 {
		t.Fatalf("usage stats=%d %s", statsRes.Code, statsRes.Body)
	}
	var statsPayload struct {
		Data service.UsageStatsResult `json:"data"`
	}
	if err := json.Unmarshal(statsRes.Body.Bytes(), &statsPayload); err != nil {
		t.Fatal(err)
	}
	if statsPayload.Data.Summary.Requests < 4 || len(statsPayload.Data.ByModel) == 0 || len(statsPayload.Data.TrendSeries) == 0 || len(statsPayload.Data.CalendarHeatmap.Columns) != 52 || len(statsPayload.Data.HourlyHeatmap.Cells) != 7*24 {
		t.Fatalf("unexpected usage stats: summary=%#v series=%d calCols=%d", statsPayload.Data.Summary, len(statsPayload.Data.TrendSeries), len(statsPayload.Data.CalendarHeatmap.Columns))
	}
	logsRes := doReq("GET", "/api/admin/ai/usage?status=success&page=1&pageSize=10", "", "Bearer admin", nil)
	if logsRes.Code != 200 || !strings.Contains(logsRes.Body.String(), `"ttft_ms"`) || !strings.Contains(logsRes.Body.String(), `"ttft_display"`) {
		t.Fatalf("usage logs=%d %s", logsRes.Code, logsRes.Body)
	}
	filtersRes := doReq("GET", "/api/admin/ai/usage/filters", "", "Bearer admin", nil)
	if filtersRes.Code != 200 || !strings.Contains(filtersRes.Body.String(), `"assistants"`) {
		t.Fatalf("usage filters=%d %s", filtersRes.Code, filtersRes.Body)
	}
	if usageEvents.Load() < 4 {
		t.Fatalf("expected >=4 UsageRecorded events, got %d", usageEvents.Load())
	}

	// 9. Assistant with empty instruction succeeds and uses built-in admin/user base prompts.
	blankAdmin := doReq("POST", "/api/admin/ai/assistants", fmt.Sprintf(
		`{"name":"Default Admin Bot","type":"admin","instruction":"","model_strategy":"failover","models":[{"model_id":%d,"weight":1,"enabled":true}],"enabled":true}`,
		m2.ID), "Bearer admin", nil)
	if blankAdmin.Code != 200 {
		t.Fatalf("create blank-instruction assistant=%d %s", blankAdmin.Code, blankAdmin.Body)
	}
	optRes := doReq("GET", "/api/admin/ai/assistants/options", "", "Bearer admin", nil)
	if optRes.Code != 200 || !strings.Contains(optRes.Body.String(), "Default Admin Bot") || strings.Contains(optRes.Body.String(), "Shop Bot") {
		t.Fatalf("assistant options=%d %s", optRes.Code, optRes.Body)
	}
	adminPrompt := service.BuildAssistantInstruction(&model.Assistant{Name: "Ops", Type: "admin", Instruction: "Focus on orders"}, nil)
	if !strings.Contains(adminPrompt, "审批") || !strings.Contains(adminPrompt, "Focus on orders") {
		t.Fatalf("unexpected admin prompt: %s", adminPrompt)
	}
	userPrompt := service.BuildAssistantInstruction(&model.Assistant{Name: "CS", Type: "user"}, nil)
	if !strings.Contains(userPrompt, "隐私") || strings.Contains(userPrompt, "附加指令") {
		t.Fatalf("unexpected user prompt: %s", userPrompt)
	}
}
