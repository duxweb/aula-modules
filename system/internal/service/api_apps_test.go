package service

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/runtime"
)

func TestAPIAppServiceCacheBoundedUnderUnknownKeys(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "api_apps_cache.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if err := db.Register(&model.APIApp{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	app := aula.New(runtime.BasePath(t.TempDir())).
		Setup(aula.SetupConfig{Root: root}).
		Database(db)
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)

	if err := app.Kit().Config().Set("app.system.local_auth_cache", true); err != nil {
		t.Fatal(err)
	}
	svc, err := NewAPIApps(app.Kit())
	if err != nil {
		t.Fatal(err)
	}

	created, err := svc.Create(ctx, APIAppInput{Name: "Known App"})
	if err != nil {
		t.Fatal(err)
	}
	known, err := svc.ResolveApp(ctx, created.AppKey)
	if err != nil {
		t.Fatal(err)
	}
	if known == nil || known.AppKey != created.AppKey {
		t.Fatalf("expected known app %q, got %#v", created.AppKey, known)
	}

	for i := 0; i < 2000; i++ {
		key := fmt.Sprintf("unknown-random-key-%04d", i)
		resolved, err := svc.ResolveApp(ctx, key)
		if err != nil {
			t.Fatalf("ResolveApp(%q) error = %v", key, err)
		}
		if resolved != nil {
			t.Fatalf("expected nil for unknown key %q", key)
		}
	}

	svc.mu.RLock()
	cacheLen := len(svc.cache)
	_, knownStillCached := svc.cache[apiAppCacheKey{appKey: created.AppKey}]
	svc.mu.RUnlock()

	if cacheLen > apiAppCacheMaxEntries {
		t.Fatalf("cache grew beyond cap: got %d, want <= %d", cacheLen, apiAppCacheMaxEntries)
	}
	if !knownStillCached {
		t.Fatalf("expected valid cached app %q to be retained while evicting negative entries", created.AppKey)
	}
}

func TestAPIAppCacheIsolatesCallersAndRejectsStaleFills(t *testing.T) {
	kit := aula.New(runtime.BasePath(t.TempDir())).Kit()
	if err := kit.Config().Set("app.system.local_auth_cache", true); err != nil {
		t.Fatal(err)
	}
	svc, err := NewAPIApps(kit)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	expiry := now.Add(time.Hour)
	app := &aula.APIApp{Scopes: []string{"read"}, AllowedOrigins: []string{"https://example.com"}, AllowedIPs: []string{"127.0.0.1"}, ExpiresAt: &expiry}
	copy := cloneAPIApp(app)
	copy.Scopes[0] = "write"
	copy.AllowedIPs[0] = "*"
	copy.AllowedOrigins[0] = "*"
	*copy.ExpiresAt = now
	if app.Scopes[0] != "read" || app.AllowedOrigins[0] == "*" || app.AllowedIPs[0] == "*" || !app.ExpiresAt.After(now) {
		t.Fatal("caller mutated shared credentials")
	}
	generation := svc.generation
	svc.Invalidate("revoked")
	svc.putCache(apiAppCacheKey{appKey: "revoked"}, cachedAPIApp{app: app, expiresAt: expiry}, now, generation)
	if len(svc.cache) != 0 {
		t.Fatal("stale read restored revoked app")
	}
}
