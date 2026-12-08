package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula"
)

func newTestMarketService(t *testing.T) (*Service, map[string]string) {
	t.Helper()
	ctx := context.Background()
	app := aula.New()
	kit := app.Kit()
	var mu sync.RWMutex
	stored := map[string]string{}
	if err := aula.Handle(kit, aula.SettingsGet, func(_ context.Context, _ aula.SettingValuesInput) (map[string]string, error) {
		mu.RLock()
		defer mu.RUnlock()
		out := make(map[string]string, len(stored))
		for k, v := range stored {
			out[k] = v
		}
		return out, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := aula.Handle(kit, aula.SettingsSave, func(_ context.Context, in map[string]string) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		for k, v := range in {
			stored[k] = v
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	return New(kit), stored
}

func TestMarketIndexCacheHitCoalescingAndInvalidation(t *testing.T) {
	ctx := context.Background()
	var hits atomic.Int64
	gate := make(chan struct{})
	firstArrived := make(chan struct{}, 1)
	var gateActive atomic.Bool
	gateActive.Store(true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if gateActive.Load() {
			select {
			case firstArrived <- struct{}{}:
			default:
			}
			<-gate
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"skills": []map[string]any{
				{"slug": "cached-skill", "name": "Cached Skill", "version": "1.0.0", "url": "https://example.com/skill.md"},
			},
			"mcp_servers": []map[string]any{
				{"name": "Cached MCP", "transport": "streamable_http", "endpoint": "https://mcp.example.com/rpc"},
			},
			"hits": n,
		})
	}))
	defer srv.Close()

	prevClient := MarketHTTPClient
	MarketHTTPClient = srv.Client()
	t.Cleanup(func() { MarketHTTPClient = prevClient })

	svc, _ := newTestMarketService(t)
	if _, err := svc.SaveSources(ctx, []Source{
		{Name: "Team", Kind: "all", URL: srv.URL + "/index.json", Token: "plain-token", Enabled: true},
	}); err != nil {
		t.Fatalf("SaveSources: %v", err)
	}

	// 1. Singleflight coalescing: 8 concurrent callers share 1 upstream HTTP request.
	const callers = 8
	var wg sync.WaitGroup
	wg.Add(callers)
	results := make([]int, callers)
	for i := range callers {
		go func(idx int) {
			defer wg.Done()
			items, errs := svc.FetchSkills(ctx)
			if len(errs) != 0 {
				t.Errorf("caller %d unexpected errs: %v", idx, errs)
			}
			results[idx] = len(items)
		}(i)
	}
	select {
	case <-firstArrived:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for upstream request")
	}
	// Give sibling goroutines time to join the singleflight group.
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()
	gateActive.Store(false)

	for i, count := range results {
		if count != 1 {
			t.Fatalf("caller %d got %d items, want 1", i, count)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("singleflight coalescing failed: got %d HTTP hits, want 1", got)
	}

	// 2. Cache hit across FetchSkills and FetchMCP (same index URL).
	if items, errs := svc.FetchSkills(ctx); len(errs) != 0 || len(items) != 1 {
		t.Fatalf("cached FetchSkills failed: items=%d errs=%v", len(items), errs)
	}
	if items, errs := svc.FetchMCP(ctx); len(errs) != 0 || len(items) != 1 {
		t.Fatalf("cached FetchMCP failed: items=%d errs=%v", len(items), errs)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected cache hit with 1 total HTTP hit, got %d", got)
	}

	// 3. Explicit refresh bypasses cache and updates it.
	if items, errs := svc.FetchSkills(WithMarketRefresh(ctx)); len(errs) != 0 || len(items) != 1 {
		t.Fatalf("refresh FetchSkills failed: items=%d errs=%v", len(items), errs)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("expected refresh to hit upstream (2 total), got %d", got)
	}

	// 4. Source mutation invalidates cache and preserves masked token in plaintext storage.
	if _, err := svc.SaveSources(ctx, []Source{
		{Name: "Team Renamed", Kind: "all", URL: srv.URL + "/index.json", Token: maskedTokenValue, Enabled: true},
	}); err != nil {
		t.Fatalf("SaveSources update: %v", err)
	}
	rawSources, err := svc.RawSources(ctx)
	if err != nil || len(rawSources) != 1 || rawSources[0].Token != "plain-token" {
		t.Fatalf("expected plaintext token preserved, got %+v err=%v", rawSources, err)
	}
	if items, errs := svc.FetchSkills(ctx); len(errs) != 0 || len(items) != 1 {
		t.Fatalf("post-invalidation FetchSkills failed: items=%d errs=%v", len(items), errs)
	}
	if got := hits.Load(); got != 3 {
		t.Fatalf("expected source mutation to invalidate cache (3 total hits), got %d", got)
	}
}

func TestMarketCacheConcurrentInit(t *testing.T) {
	svc := &Service{}
	const goroutines = 32
	results := make([]*marketIndexCache, goroutines)
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := range goroutines {
		go func(idx int) {
			defer wg.Done()
			results[idx] = svc.marketCache()
		}(i)
	}
	wg.Wait()

	first := results[0]
	if first == nil {
		t.Fatal("expected non-nil marketIndexCache")
	}
	for i, c := range results {
		if c != first {
			t.Fatalf("goroutine %d got different cache pointer", i)
		}
	}
}
