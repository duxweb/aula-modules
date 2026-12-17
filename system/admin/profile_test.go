package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
)

func TestProfileForReaderWithoutManagementPermissions(t *testing.T) {
	fixture := newUploadTest(t)
	response := fixture.request(http.MethodGet, "/admin/manifest.json", nil, "", "denied")
	fixture.expect(response, http.StatusOK)
	var manifest struct {
		App    struct{ Profile string }
		Routes []struct {
			Path   string
			Page   struct{ Module string }
			Access any
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.App.Profile != "/system/profile" {
		t.Fatalf("profile path = %q", manifest.App.Profile)
	}
	for _, route := range manifest.Routes {
		if route.Path == manifest.App.Profile && route.Page.Module == "/admin/assets/system/pages/profile.js" && route.Access == nil {
			return
		}
	}
	t.Fatal("profile must resolve to the reader's own page without a management permission")
}

func TestProfileUsesSignedInAccountAndKeepsCurrentSession(t *testing.T) {
	f := newUploadTest(t, &systemAuthOverrideModule{})
	ctx := context.Background()
	svc := service.Service{DB: f.db}
	hash, err := service.HashPassword("original-example")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"reader", "other"} {
		if _, err := f.db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: name, Name: name, PasswordHash: hash, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	signIn := func(name, password string) string {
		login, err := svc.Login(ctx, name, password, false)
		if err != nil {
			t.Fatal(err)
		}
		return login.Token
	}
	const url = "/me/profile"
	current := signIn("reader", "original-example")
	old := signIn("reader", "original-example")
	other := signIn("other", "original-example")
	f.expect(f.request("GET", url, nil, "", ""), 401)
	f.expect(f.json("PUT", url, map[string]any{"name": "My profile", "id": 2, "superuser": true}, current), 200)
	w := f.request("GET", url, nil, "", current)
	f.expect(w, 200)
	if !strings.Contains(w.Body.String(), "My profile") || strings.Contains(w.Body.String(), hash) || strings.Contains(w.Body.String(), service.TokenHash(current)) || strings.Contains(w.Body.String(), `"superuser":true`) {
		t.Fatal("Unexpected profile data")
	}
	for i := range 10 {
		if _, err := f.db.Use[model.Session]().Create(ctx, &model.Session{AdminID: 1, TokenHash: service.TokenHash(string(rune('a' + i))), Expires: time.Now().Add(time.Hour).Unix()}); err != nil {
			t.Fatal(err)
		}
	}
	for page, want := range map[string]int{"1": 11, "2": 2} {
		w = f.request("GET", url+"?devicePage="+page, nil, "", current)
		f.expect(w, 200)
		var profile struct {
			Data struct{ Devices []struct{ Current bool } }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &profile); err != nil || len(profile.Data.Devices) != want || !profile.Data.Devices[0].Current {
			t.Fatalf("Unexpected device page %s: %s", page, w.Body)
		}
	}
	f.expect(f.json("POST", url+"/sign-out-others", map[string]any{}, current), 200)
	f.expect(f.request("GET", url, nil, "", old), 401)
	next := signIn("reader", "original-example")
	change := func(password string, status int) {
		f.expect(f.json("PUT", url+"/password", map[string]string{"current": password, "password": "updated-example"}, current), status)
	}
	change("wrong", 422)
	f.expect(f.request("GET", url, nil, "", next), 200)
	change("original-example", 200)
	f.expect(f.request("GET", url, nil, "", next), 401)
	f.expect(f.request("GET", url, nil, "", current), 200)
	w = f.request("GET", url, nil, "", other)
	f.expect(w, 200)
	if strings.Contains(w.Body.String(), "My profile") {
		t.Fatal("Another account was updated")
	}
	signIn("reader", "updated-example")
}
