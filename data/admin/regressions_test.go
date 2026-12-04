package admin_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicPreviewTicketsAndDynamicConfigAndUploadRateLimit(t *testing.T) {
	f := newFixture(t)
	f.testWorker(t)
	const public = "/api/data/gallery"
	def := map[string]any{
		"name": "Gallery", "slug": "gallery", "kind": "form",
		"fields": []map[string]any{
			{"key": "title", "label": "Title", "type": "text", "public": true, "required": true},
			{"key": "doc", "label": "Doc", "type": "file", "accept": ".txt", "public": true},
		},
		"access": map[string]any{"public_submit": true, "rate_limit_per_min": 2},
	}
	f.call(t, "POST", "/api/admin/data/collections", def, 200)

	// 1. Dynamic locales in /data/forms/config.json match kit.Locales().
	cfg := obj(t, f.call(t, "GET", "/data/forms/config.json", nil, 200))
	i18n := cfg["i18n"].(map[string]any)
	translations := i18n["translations"].(map[string]any)
	for _, loc := range f.app.Kit().Locales() {
		if _, ok := translations[loc]; !ok {
			t.Fatalf("missing enabled locale %q in config.json: %+v", loc, translations)
		}
	}

	// 2. Multiple uploads do not consume the submission rate-limit bucket, and pre-submit preview URL returns 200.
	upload := func(content string) string {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, err := mw.CreateFormFile("file", "note.txt")
		if err != nil {
			t.Fatal(err)
		}
		part.Write([]byte(content))
		mw.Close()
		req := httptest.NewRequest("POST", public+"/uploads/doc", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("upload failed: %d %s", w.Code, w.Body.String())
		}
		return obj(t, w.Body.Bytes())["url"].(string)
	}
	_ = upload("first")
	_ = upload("second")
	ref := upload("third-preview")

	// Pre-submit preview URL works without auth.
	req := httptest.NewRequest("GET", ref, nil)
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	if w.Code != 200 || w.Body.String() != "third-preview" {
		t.Fatalf("pre-submit preview failed: %d %q", w.Code, w.Body.String())
	}

	// Submit still succeeds despite 3 prior uploads (separate rate-limit bucket).
	resp := obj(t, f.call(t, "POST", public+"/submit", map[string]any{"title": "Post 1", "doc": ref}, 200))
	id := int(resp["data"].(map[string]any)["id"].(float64))

	// Pre-submit preview ticket is revoked after submission.
	req = httptest.NewRequest("GET", ref, nil)
	w = httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	if w.Code != 404 {
		t.Fatalf("expected revoked pre-submit ticket to 404, got %d", w.Code)
	}

	// Pending public entry without ticket stays 404.
	canonical, _, _ := strings.Cut(ref, "?")
	req = httptest.NewRequest("GET", fmt.Sprintf("%s?entry_id=%d", canonical, id), nil)
	w = httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	if w.Code != 404 {
		t.Fatalf("expected pending public file without ticket to 404, got %d", w.Code)
	}

	// Admin entry returns a ticketed URL readable by <img> / browser download WITHOUT Bearer header.
	record := obj(t, f.call(t, "GET", fmt.Sprintf("/api/admin/data/gallery/entries/%d", id), nil, 200))
	adminLink := record["doc"].(string)
	req = httptest.NewRequest("GET", adminLink, nil)
	w = httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	if w.Code != 200 || w.Body.String() != "third-preview" {
		b, _ := json.Marshal(record)
		t.Fatalf("admin ticketed file link failed without auth: %d %q (record=%s)", w.Code, w.Body.String(), b)
	}
}
