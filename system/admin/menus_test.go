package admin_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/duxweb/aula-modules/system/internal/model"
)

func TestMenuListKeepsDormantOverridesOutOfActiveNavigation(t *testing.T) {
	fixture := newUploadTest(t)
	ghost, err := fixture.db.Use[model.MenuOverride]().Create(context.Background(), &model.MenuOverride{Alias: "retired.form.create", Title: "Retired form"})
	if err != nil {
		t.Fatal(err)
	}
	w := fixture.request("GET", "/menus?pageSize=100", nil, "", "valid")
	fixture.expect(w, 200)
	var response struct {
		Data []struct {
			ID    uint64 `json:"id"`
			Alias string `json:"alias"`
			Label string `json:"label"`
			Depth int    `json:"depth"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) == 0 {
		t.Fatal("active menus are missing")
	}
	for _, item := range response.Data {
		if item.ID == ghost.ID || item.Alias == "retired.form.create" {
			t.Fatal("retired form remains in the active menu list")
		}
	}
	if count, err := fixture.db.Use[model.MenuOverride]().Where("ID", ghost.ID).Count(context.Background()); err != nil || count != 1 {
		t.Fatal("dormant override was deleted")
	}
}
