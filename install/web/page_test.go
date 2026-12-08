package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/install"
	"github.com/duxweb/aula/assets"
)

func TestInstallPageUsesRegistryLocalesAndOverrides(t *testing.T) {
	app := aula.New().
		Setup(aula.SetupConfig{Root: t.TempDir()}).
		Frontend(aula.FrontendConfig{ID: "test", Title: "Test"}).
		Module(install.Module{})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(context.Background())

	app.Kit().AssetRegistry().SetLanguages(assets.Languages{
		Added: []string{"ja-JP"},
		Overrides: map[string]map[string]string{
			"ja-JP": {"install.database.title": "データベース接続"},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/install", nil)
	req.Header.Set("Accept-Language", "ja-JP,ja;q=0.9")
	rec := httptest.NewRecorder()
	app.Kit().RouteRegistry().Handler().ServeHTTP(rec, req)

	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, body)
	}
	for _, want := range []string{`"ja-JP"`, `"日本語"`, `"データベース接続"`, `"locale":"ja-JP"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("install page missing %s", want)
		}
	}
}
