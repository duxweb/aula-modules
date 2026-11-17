package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/duxweb/aula-modules/system/internal/model"
)

func TestPreferencesRequireTitleAndSaveTheGroupAtomically(t *testing.T) {
	test := newUploadTest(t)
	response := test.json(http.MethodPut, "/system/preferences/site", map[string]any{"title": "Original site", "copyright": "Original copyright"}, "valid")
	test.expect(response, http.StatusOK)
	response = test.json(http.MethodPut, "/system/preferences/site", map[string]any{"title": "Original site", "copyright": "Original copyright"}, "valid")
	test.expect(response, http.StatusOK)
	response = test.json(http.MethodPut, "/system/preferences/site", map[string]any{"title": "  ", "copyright": "Changed copyright"}, "valid")
	test.expect(response, http.StatusUnprocessableEntity)
	var invalid struct {
		Errors []struct{ Path, Message string } `json:"errors"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &invalid); err != nil || len(invalid.Errors) != 1 || invalid.Errors[0].Path != "title" || invalid.Errors[0].Message == "" {
		t.Fatalf("missing title field error: %s, %v", response.Body, err)
	}
	sqlDB, err := test.db.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqlDB.ExecContext(context.Background(), `CREATE TRIGGER reject_preference BEFORE INSERT ON system_settings WHEN NEW.key = 'site.copyright' AND NEW.value = 'reject' BEGIN SELECT RAISE(ABORT, 'test grouped save failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	response = test.json(http.MethodPut, "/system/preferences/site", map[string]any{"title": "Must roll back", "copyright": "reject"}, "valid")
	test.expect(response, http.StatusInternalServerError)
	for key, expected := range map[string]string{"site.title": "Original site", "site.copyright": "Original copyright"} {
		row, err := test.db.Use[model.Setting]().Where("Key", key).First(context.Background())
		if err != nil || row == nil || row.Value != expected {
			t.Fatalf("group save changed %s after failure: %#v, %v", key, row, err)
		}
	}
}

func TestBrandingRefreshesAfterGroupedAndCRUDSettingsCommits(t *testing.T) {
	fixture := newUploadTest(t)
	title := func() string {
		w := fixture.request("GET", "/admin/config.json", nil, "", "valid")
		fixture.expect(w, 200)
		var config struct {
			Panels struct{ Login struct{ Title string } }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &config); err != nil {
			t.Fatal(err)
		}
		return config.Panels.Login.Title
	}
	_ = title()
	fixture.expect(fixture.json("PUT", "/system/preferences/site", map[string]string{"title": "Grouped title"}, "valid"), 200)
	if title() != "Grouped title" {
		t.Fatal("group save did not invalidate branding")
	}
	row, err := fixture.db.Use[model.Setting]().Where("Key", "site.title").First(context.Background())
	if err != nil || row == nil {
		t.Fatalf("site setting missing: %v", err)
	}
	target := fmt.Sprintf("/settings/%d", row.ID)
	fixture.expect(fixture.json("PUT", target, map[string]string{"key": "site.title", "value": "CRUD title"}, "valid"), 200)
	if title() != "CRUD title" {
		t.Fatal("CRUD commit did not invalidate branding")
	}
	fixture.expect(fixture.json("DELETE", target, nil, "valid"), 200)
	if title() != "Aula" {
		t.Fatal("CRUD deletion left stale branding")
	}
}
