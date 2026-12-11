package service

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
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

	app := aula.New().
		Setup(aula.SetupConfig{Root: root}).
		Database(db)
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)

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
	_, knownStillCached := svc.cache[created.AppKey]
	svc.mu.RUnlock()

	if cacheLen > apiAppCacheMaxEntries {
		t.Fatalf("cache grew beyond cap: got %d, want <= %d", cacheLen, apiAppCacheMaxEntries)
	}
	if !knownStillCached {
		t.Fatalf("expected valid cached app %q to be retained while evicting negative entries", created.AppKey)
	}
}
