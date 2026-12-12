package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	knowledgeContract "github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	runaai "github.com/duxweb/runa/ai"
	"github.com/duxweb/runa/ai/tool"
)

func setupAIRegressionService(t *testing.T) *Service {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "ai_reg.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.SearchEngine{}, &model.APIKey{}, &model.Usage{}, &model.Provider{}, &model.Model{}, &model.Assistant{}, &model.AssistantModel{}, &model.Skill{}, &model.SkillFile{}, &model.MCPServer{}, &model.MCPTool{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db)
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	svc, err := New(app.Kit())
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestSearchEngineHiddenCiphertextAndDraftOriginCheck(t *testing.T) {
	ctx := context.Background()
	svc := setupAIRegressionService(t)

	enc := "sk-secret-search-key"
	created, err := svc.Kit.DB().Use[model.SearchEngine]().Create(ctx, &model.SearchEngine{
		Name:             "Custom Search",
		Driver:           "tavily",
		BaseURL:          "https://api.tavily.com/search",
		APIKeyCiphertext: enc,
		Enabled:          true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Default query must NOT load hidden APIKeyCiphertext.
	plainRow, err := svc.Kit.DB().Use[model.SearchEngine]().Where("ID", created.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if plainRow.APIKeyCiphertext != "" {
		t.Fatalf("expected APIKeyCiphertext to be hidden in default query, got %q", plainRow.APIKeyCiphertext)
	}

	// TestSearchEngineDraft with changed origin and empty api_key must be rejected.
	_, err = svc.TestSearchEngineDraft(ctx, created.ID, SearchEnginePayload{
		Name:    "Custom Search",
		Driver:  "tavily",
		BaseURL: "https://attacker.example.com/steal",
		APIKey:  "",
	}, "test")
	if err == nil || !strings.Contains(err.Error(), "re-entered") {
		t.Fatalf("expected origin-change rejection error, got %v", err)
	}
}

func TestAPIKeyConcurrentUsedTokensAndDailyLimitWithUserOverride(t *testing.T) {
	ctx := context.Background()
	svc := setupAIRegressionService(t)

	rawToken := apiKeyPrefix + "test_concurrent_token_123456"
	sum := sha256.Sum256([]byte(rawToken))
	key, err := svc.Kit.DB().Use[model.APIKey]().Create(ctx, &model.APIKey{
		Name:            "Test Key",
		KeyPrefix:       apiKeyPrefix + "test",
		KeyHash:         hex.EncodeToString(sum[:]),
		DailyTokenLimit: 100,
		Enabled:         true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 20 concurrent goroutines each adding 10 tokens -> total must be 200.
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.RecordAPIKeyUsage(ctx, key, 10)
		}()
	}
	wg.Wait()

	updated, err := svc.Kit.DB().Use[model.APIKey]().Where("ID", key.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if updated.UsedTokens != 200 {
		t.Fatalf("UsedTokens = %d, want 200 (lost update detected)", updated.UsedTokens)
	}

	// Record usage under an overridden end-user UID (simulating X-Aula-User-Id / OpenAI user)
	// and clear in-memory rpm cache (simulating process restart).
	caller := aula.Caller{
		Kind:  aula.CallerUser,
		UID:   "end-user-99",
		Extra: map[string]any{"api_key_id": key.ID},
	}
	if err := svc.RecordUsage(ctx, model.Usage{
		OwnerID:          caller.UID,
		ModelName:        "gpt-5",
		Source:           "external_api",
		Status:           "success",
		PromptTokens:     80,
		CompletionTokens: 30,
		TotalTokens:      110,
	}, caller); err != nil {
		t.Fatal(err)
	}
	svc.rpm = newRPMLimiter()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	req.Header.Set("X-Aula-User-Id", "end-user-99")
	if _, err := svc.ResolveExternalAuth(ctx, req, "openai"); err == nil || !strings.Contains(err.Error(), "daily token quota") {
		t.Fatalf("expected daily_quota_exceeded error even with X-Aula-User-Id, got %v", err)
	}
}

func TestParseSkillArchiveEntryCap(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := range 4097 {
		w, err := zw.Create(fmt.Sprintf("file-%d.md", i))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("hi"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSkillArchive(bytes.NewReader(buf.Bytes()), ""); err == nil || !strings.Contains(err.Error(), "too many entries") {
		t.Fatalf("expected too many entries error, got %v", err)
	}
}

func TestPublicSkillHTTPClientSingleton(t *testing.T) {
	prev := skillHTTPClient
	skillHTTPClient = nil
	t.Cleanup(func() { skillHTTPClient = prev })
	if publicSkillHTTPClient() != publicSkillHTTPClient() {
		t.Fatal("expected publicSkillHTTPClient to return singleton client")
	}
}

func TestLazyFailoverInitializationAndRecentGlobalUsage(t *testing.T) {
	ctx := context.Background()
	svc := setupAIRegressionService(t)

	var builtModels []string
	var buildMu sync.Mutex
	if err := svc.Models.RegisterDriver(benchStubDriver{
		name: "lazy_stub",
		fn: func(_ context.Context, cfg runaai.ModelConfig) (einomodel.ToolCallingChatModel, error) {
			buildMu.Lock()
			if cfg.APIKey != "sk-lazy-key" {
				t.Error("missing provider credential")
			}
			builtModels = append(builtModels, cfg.Model)
			buildMu.Unlock()
			return benchStubChatModel{}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	encKey := "sk-lazy-key"
	prov, err := svc.Kit.DB().Use[model.Provider]().Create(ctx, &model.Provider{
		Name:             "LazyProv",
		Protocol:         "lazy_stub",
		BaseURL:          "https://api.example.com/v1",
		APIKeyCiphertext: encKey,
		Enabled:          true,
	})
	if err != nil {
		t.Fatal(err)
	}
	m1, err := svc.Kit.DB().Use[model.Model]().Create(ctx, &model.Model{ProviderID: prov.ID, Name: "Primary", ModelName: "primary-m", Kind: "chat", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	m2, err := svc.Kit.DB().Use[model.Model]().Create(ctx, &model.Model{ProviderID: prov.ID, Name: "Backup1", ModelName: "backup-1", Kind: "chat", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	m3, err := svc.Kit.DB().Use[model.Model]().Create(ctx, &model.Model{ProviderID: prov.ID, Name: "Backup2", ModelName: "backup-2", Kind: "chat", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	asst, err := svc.Kit.DB().Use[model.Assistant]().Create(ctx, &model.Assistant{Name: "Lazy Agent", ModelStrategy: StrategyFailover, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	for i, mid := range []uint64{m1.ID, m2.ID, m3.ID} {
		if _, err := svc.Kit.DB().Use[model.AssistantModel]().Create(ctx, &model.AssistantModel{
			AssistantID: asst.ID,
			ModelID:     mid,
			Sort:        i,
			Weight:      1,
			Enabled:     true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	candidates, err := svc.ResolveModelRoutes(ctx, asst, 0)
	if err != nil {
		t.Fatalf("ResolveModelRoutes: %v", err)
	}
	if len(candidates) != 3 {
		t.Fatalf("got %d candidates, want 3", len(candidates))
	}
	if candidates[0].ChatModel == nil {
		t.Fatal("primary candidate ChatModel should be initialized")
	}
	if candidates[1].ChatModel != nil || candidates[2].ChatModel != nil {
		t.Fatal("backup candidates must not be initialized upfront")
	}
	if candidates[1].Model == nil || candidates[1].Provider == nil {
		t.Fatal("backup candidate metadata must be resolved upfront")
	}
	buildMu.Lock()
	if len(builtModels) != 1 || builtModels[0] != "primary-m" {
		t.Fatalf("expected only primary-m built upfront, got %v", builtModels)
	}
	buildMu.Unlock()

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.EnsureCandidateChatModel(canceled, &candidates[1]); err != context.Canceled {
		t.Fatalf("canceled candidate: %v", err)
	}
	if _, err := svc.ResolveModelRoutes(canceled, asst, 0); err != context.Canceled {
		t.Fatalf("canceled route: %v", err)
	}
	svc.RecordModelFailure(canceled, m1.ID)
	if len(svc.router.health) != 0 {
		t.Fatalf("canceled model marked unhealthy: %+v", svc.router.health)
	}
	for _, candidate := range candidates {
		if candidate.Provider.APIKeyCiphertext != "" {
			t.Fatal("credentials retained on candidate metadata")
		}
	}
	// Lazily initialize backup-1 on failover.
	cm, err := svc.EnsureCandidateChatModel(ctx, &candidates[1])
	if err != nil || cm == nil {
		t.Fatalf("EnsureCandidateChatModel backup-1: cm=%v err=%v", cm, err)
	}
	buildMu.Lock()
	if len(builtModels) != 2 || builtModels[1] != "backup-1" {
		t.Fatalf("expected backup-1 built on demand, got %v", builtModels)
	}
	buildMu.Unlock()

	// Verify recentGlobalUsage SQL aggregation.
	if _, err := svc.Kit.DB().Use[model.Usage]().Create(ctx, &model.Usage{ModelID: m1.ID, TotalTokens: 500, Source: "admin_chat", Status: "success"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Kit.DB().Use[model.Usage]().Create(ctx, &model.Usage{ModelID: m1.ID, PromptTokens: 120, CompletionTokens: 80, Source: "admin_chat", Status: "success"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Kit.DB().Use[model.Usage]().Create(ctx, &model.Usage{ModelID: m2.ID, TotalTokens: 0, PromptTokens: 0, CompletionTokens: 0, Source: "admin_chat", Status: "success"}); err != nil {
		t.Fatal(err)
	}
	counts := svc.recentGlobalUsage(ctx)
	if counts[m1.ID] != 700 || counts[m2.ID] != 1 {
		t.Fatalf("unexpected recentGlobalUsage counts: %v (want m1=700, m2=1)", counts)
	}
}

func TestAssistantMetaCacheAndInvalidation(t *testing.T) {
	ctx := context.Background()
	svc := setupAIRegressionService(t)

	var kbCalls atomic.Int64
	if err := aula.Handle(svc.Kit, knowledgeContract.BasesList, func(_ context.Context, in knowledgeContract.BasesListInput) ([]knowledgeContract.BaseSummary, error) {
		n := kbCalls.Add(1)
		return []knowledgeContract.BaseSummary{{ID: in.IDs[0], Name: fmt.Sprintf("KB-%d", n), Enabled: true}}, nil
	}); err != nil {
		t.Fatal(err)
	}

	sk, err := svc.Kit.DB().Use[model.Skill]().Create(ctx, &model.Skill{
		Slug:        "meta-skill",
		Name:        "Skill V1",
		Description: "v1",
		Content:     "body",
		InjectMode:  "on_demand",
		Enabled:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := svc.Kit.DB().Use[model.MCPServer]().Create(ctx, &model.MCPServer{
		Name:      "MCP V1",
		Transport: "streamable_http",
		Endpoint:  "https://mcp.example.com/v1",
		Enabled:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Kit.DB().Use[model.MCPTool]().Create(ctx, &model.MCPTool{
		ServerID:    srv.ID,
		Name:        "search",
		Description: "desc-v1",
		InputSchema: `{"type":"object"}`,
		Risk:        "read",
		Enabled:     true,
	}); err != nil {
		t.Fatal(err)
	}

	asst := &model.Assistant{
		SkillIDs: fmt.Sprintf("[%d]", sk.ID),
	}
	boundMCP := []string{fmt.Sprintf("%d:search", srv.ID)}

	// Prime caches.
	skills1, err := svc.loadAssistantSkillsCached(ctx, asst)
	if err != nil || len(skills1) != 1 || skills1[0].Name != "Skill V1" {
		t.Fatalf("initial skills: %+v err=%v", skills1, err)
	}
	bases1, err := svc.loadAssistantKnowledgeBasesCached(ctx, []uint64{42})
	if err != nil || len(bases1) != 1 || bases1[0].Name != "KB-1" {
		t.Fatalf("initial bases: %+v err=%v", bases1, err)
	}
	mcp1, err := svc.loadBoundMCPToolsCached(ctx, boundMCP)
	if err != nil || len(mcp1) != 1 || mcp1[0].description != "desc-v1" {
		t.Fatalf("initial mcp: %+v err=%v", mcp1, err)
	}

	// Mutate underlying DB records without invalidation -> cache hit returns cached values.
	if _, err := svc.Kit.DB().Use[model.Skill]().Where("ID", sk.ID).Update(ctx, oro.Map{"Name": "Skill V2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Kit.DB().Use[model.MCPTool]().Where("ServerID", srv.ID).Update(ctx, oro.Map{"Description": "desc-v2"}); err != nil {
		t.Fatal(err)
	}
	skillsCached, _ := svc.loadAssistantSkillsCached(ctx, asst)
	basesCached, _ := svc.loadAssistantKnowledgeBasesCached(ctx, []uint64{42})
	mcpCached, _ := svc.loadBoundMCPToolsCached(ctx, boundMCP)
	if skillsCached[0].Name != "Skill V1" || basesCached[0].Name != "KB-1" || mcpCached[0].description != "desc-v1" || kbCalls.Load() != 1 {
		t.Fatalf("expected cache hits before invalidation: skill=%q kb=%q mcp=%q kbCalls=%d", skillsCached[0].Name, basesCached[0].Name, mcpCached[0].description, kbCalls.Load())
	}

	// Synchronously invalidate cache -> fresh values loaded.
	svc.InvalidateAssistantMetaCache()
	skills2, _ := svc.loadAssistantSkillsCached(ctx, asst)
	bases2, _ := svc.loadAssistantKnowledgeBasesCached(ctx, []uint64{42})
	mcp2, _ := svc.loadBoundMCPToolsCached(ctx, boundMCP)
	if skills2[0].Name != "Skill V2" || bases2[0].Name != "KB-2" || mcp2[0].description != "desc-v2" || kbCalls.Load() != 2 {
		t.Fatalf("expected fresh reads after invalidation: skill=%q kb=%q mcp=%q kbCalls=%d", skills2[0].Name, bases2[0].Name, mcp2[0].description, kbCalls.Load())
	}
}

func TestSkillSaveRollsBackWithFiles(t *testing.T) {
	svc := setupAIRegressionService(t)
	db := svc.Kit.DB()
	ctx := t.Context()
	sqlDB, err := db.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx, "CREATE TRIGGER fail_skill_file BEFORE INSERT ON ai_skill_files WHEN NEW.content='reject' BEGIN SELECT RAISE(ABORT, 'rejected'); END"); err != nil {
		t.Fatal(err)
	}
	in := aula.SkillInstallInput{Slug: "article", Name: "Article", Content: "Original", Files: []aula.SkillFileInput{{Path: "ref.md", Content: "reject"}}}
	if _, err := svc.SaveSkillPackage(ctx, in); err == nil {
		t.Fatal("expected insert failure")
	}
	if n, err := db.Use[model.Skill]().Count(ctx); err != nil || n != 0 {
		t.Fatalf("count after rollback: %d, %v", n, err)
	}
	in.Files[0].Content = "Original file"
	saved, err := svc.SaveSkillPackage(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Content = "Modified"
	in.Overwrite = true
	in.Files[0].Content = "reject"
	if _, err := svc.SaveSkillPackage(ctx, in); err == nil {
		t.Fatal("expected update failure")
	}
	row, err := db.Use[model.Skill]().Where("ID", saved.ID).First(ctx)
	if err != nil || row == nil || row.Content != "Original" {
		t.Fatalf("unexpected skill after rollback: %v, %v", row, err)
	}
	files, err := svc.LoadSkillFiles(ctx, saved.ID)
	if err != nil || len(files) != 1 || files[0].Content != "Original file" {
		t.Fatalf("unexpected files after rollback: %v, %v", files, err)
	}
}

func TestSkillImportRejectsChangedSlug(t *testing.T) {
	svc := setupAIRegressionService(t)
	if err := aula.Handle(svc.Kit, aula.SkillsImportURLRequest, svc.ImportMarketSkill); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "---\nname: Changed\nslug: changed\n---\nChanged content")
	}))
	defer server.Close()
	old := skillHTTPClient
	skillHTTPClient = server.Client()
	defer func() { skillHTTPClient = old }()
	_, err := aula.Request(t.Context(), svc.Kit, aula.SkillsImportURLRequest, aula.SkillURLImportInput{ExpectedSlug: "original", URL: server.URL + "/SKILL.md", Overwrite: true})
	if err == nil || !strings.Contains(err.Error(), "slug differs") {
		t.Fatalf("expected slug mismatch, got %v", err)
	}
}

func TestChatOutcomeDistinguishesModelFailureFromCancellation(t *testing.T) {
	svc := setupAIRegressionService(t)
	failure := fmt.Errorf("provider unavailable")
	svc.recordChatOutcome(t.Context(), 1, nil, failure)
	svc.recordChatOutcome(t.Context(), 2, context.Canceled, failure)
	svc.recordChatOutcome(t.Context(), 3, nil, context.Canceled)
	if len(svc.router.health) != 1 || svc.router.health[1] == nil || svc.router.health[1].cooldownUntil.IsZero() {
		t.Fatalf("unexpected model cooldowns: %v", svc.router.health)
	}
}

func TestKnowledgeToolReceivesAssistantSelection(t *testing.T) {
	svc := setupAIRegressionService(t)
	if err := svc.Kit.RegisterTool(tool.Define[struct{}, []uint64]{
		Name: "knowledge.search", Description: "Test knowledge selection", Permission: "knowledge.search",
		Handler: func(ctx context.Context, _ struct{}) ([]uint64, error) {
			if aula.CallerUID(ctx) != "customer" {
				t.Fatal("missing caller")
			}
			selection, ok := knowledgeContract.BaseSelection(ctx)
			if !ok {
				t.Fatal("missing knowledge base selection")
			}
			return selection, nil
		},
	}, aula.ToolMeta{Audience: aula.ToolAudienceBoth}); err != nil {
		t.Fatal(err)
	}
	reg, err := svc.BuildToolRegistry(t.Context(), &model.Assistant{Type: "user", KnowledgeBaseIDs: "[4,5,4]"}, nil, aula.Caller{UID: "customer"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := reg.Get("knowledge.search")
	if err != nil {
		t.Fatal(err)
	}
	got, err := info.Invoke(knowledgeContract.WithBaseSelection(t.Context(), []uint64{5, 6}), []byte("{}"))
	if err != nil || string(got) != "[5]" {
		t.Fatalf("selection=%s, %v", got, err)
	}
}

func TestStopCatalogRefreshCancelsBackgroundRequest(t *testing.T) {
	started := make(chan struct{})
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		close(started)
		<-req.Context().Done()
		close(done)
	}))
	defer server.Close()
	svc := &Service{HTTPTransport: server.Client().Transport, CatalogURL: server.URL}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if !svc.MaybeRefreshCatalog(ctx) {
		t.Fatal("refresh not started")
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("request never started")
	}
	if err := svc.StopCatalogRefresh(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("request did not stop")
	}
	if svc.MaybeRefreshCatalog(ctx) {
		t.Fatal("refresh restarted after shutdown")
	}
}
