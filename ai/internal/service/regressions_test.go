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
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula/setup"
)

func setupAIRegressionService(t *testing.T) *Service {
	t.Helper()
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "test-encryption-key-for-regressions-32b")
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
	if err := db.Register(&model.SearchEngine{}, &model.APIKey{}, &model.Usage{}); err != nil {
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

	enc, err := svc.Secrets.Encrypt("sk-secret-search-key")
	if err != nil {
		t.Fatal(err)
	}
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
