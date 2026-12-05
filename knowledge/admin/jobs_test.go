package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/storage"
)

func TestKnowledgeAsyncQueueJobs(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "knowledge_jobs.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	app := aula.New().Database(db).Use(knowledge.Module{IndexPath: ":memory:"})
	app.Kit().Storage().RegisterDriver("local", storage.LocalDriver(storage.Root(filepath.Join(root, "storage"))))
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) {
		return &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{"*"}}}, nil
	}))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	worker := queue.NewUnit(app.Kit().Queues(), service.QueueKnowledge)
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = worker.Stop(ctx) })

	request := func(method, path string, body io.Reader, contentType string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/admin"+path, body)
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		w := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
		return w
	}

	waitDocStatus := func(docID uint64, want string) *model.Document {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			doc, err := db.Use[model.Document]().Where("ID", docID).First(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if doc != nil && doc.Status == want {
				return doc
			}
			if doc != nil && doc.Status == "failed" && want != "failed" {
				t.Fatalf("document %d failed unexpectedly: %s", docID, doc.Error)
			}
			if time.Now().After(deadline) {
				status := "<nil>"
				if doc != nil {
					status = doc.Status
				}
				t.Fatalf("timed out waiting for document %d status=%q, got %q", docID, want, status)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}

	// 1. Create a knowledge base.
	w := request("POST", "/knowledge-bases", strings.NewReader(`{"name":"Async KB","chunk_size":300,"chunk_overlap":30}`), "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("create base: status=%d body=%s", w.Code, w.Body.String())
	}
	var baseRes struct{ Data model.KnowledgeBase }
	if err := json.Unmarshal(w.Body.Bytes(), &baseRes); err != nil {
		t.Fatal(err)
	}
	baseID := baseRes.Data.ID

	// 2. Async file upload (?async=1) returns 202 Accepted with status="processing" and worker finishes it.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("knowledge_base_id", fmt.Sprintf("%d", baseID))
	part, err := mw.CreateFormFile("files", "guide.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("# Async Guide\n\nDurable background queue workers process heavy knowledge documents without blocking HTTP requests.\n\n## Details\n\nSecond paragraph with searchable keywords: quantum-pineapple."))
	_ = mw.Close()

	w = request("POST", "/knowledge/documents?async=1", &body, mw.FormDataContentType())
	if w.Code != http.StatusAccepted {
		t.Fatalf("async upload: status=%d want=202 body=%s", w.Code, w.Body.String())
	}
	var uploadRes struct {
		Data   model.Document `json:"data"`
		JobID  string         `json:"job_id"`
		Status string         `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &uploadRes); err != nil {
		t.Fatal(err)
	}
	if uploadRes.Status != "processing" || uploadRes.Data.Status != "processing" || uploadRes.JobID == "" {
		t.Fatalf("unexpected async upload response: %+v", uploadRes)
	}

	readyDoc := waitDocStatus(uploadRes.Data.ID, "ready")
	if readyDoc.ChunkCount == 0 {
		t.Fatalf("expected chunks to be created, got 0")
	}

	// 3. Async rechunk returns 202 Accepted and updates chunk config via worker.
	w = request("POST", fmt.Sprintf("/knowledge/documents/%d/rechunk", readyDoc.ID),
		strings.NewReader(`{"async":true,"chunk_strategy":"fixed","chunk_size":120,"chunk_overlap":10}`), "application/json")
	if w.Code != http.StatusAccepted {
		t.Fatalf("async rechunk: status=%d want=202 body=%s", w.Code, w.Body.String())
	}
	var rechunkRes struct {
		Data   model.Document `json:"data"`
		JobID  string         `json:"job_id"`
		Status string         `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rechunkRes); err != nil {
		t.Fatal(err)
	}
	if rechunkRes.Status != "processing" || rechunkRes.JobID == "" {
		t.Fatalf("unexpected async rechunk response: %+v", rechunkRes)
	}

	rechunked := waitDocStatus(readyDoc.ID, "ready")
	if !strings.Contains(string(rechunked.ChunkConfig), `"fixed"`) {
		t.Fatalf("expected updated chunk config to contain fixed, got %s", string(rechunked.ChunkConfig))
	}

	// 4. Async base rebuild returns 202 Accepted and succeeds in worker.
	w = request("POST", fmt.Sprintf("/knowledge-bases/%d/rebuild", baseID),
		strings.NewReader(`{"async":true}`), "application/json")
	if w.Code != http.StatusAccepted {
		t.Fatalf("async rebuild: status=%d want=202 body=%s", w.Code, w.Body.String())
	}
	var rebuildRes struct {
		Data struct {
			Status string `json:"status"`
			JobID  string `json:"job_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rebuildRes); err != nil {
		t.Fatal(err)
	}
	if rebuildRes.Data.Status != "processing" || rebuildRes.Data.JobID == "" {
		t.Fatalf("unexpected async rebuild response: %+v", rebuildRes)
	}

	// 5. RecoverStalledDocuments re-enqueues an old processing file document and worker completes it.
	svc, err := service.FromKit(app.Kit())
	if err != nil {
		t.Fatal(err)
	}
	staleTime := time.Now().Add(-30 * time.Minute)
	if _, err := db.Use[model.Document]().Where("ID", readyDoc.ID).Update(ctx, oro.Map{
		"Status":    "processing",
		"UpdatedAt": staleTime,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecoverStalledDocuments(ctx); err != nil {
		t.Fatalf("RecoverStalledDocuments failed: %v", err)
	}
	recovered := waitDocStatus(readyDoc.ID, "ready")
	if recovered.ChunkCount == 0 {
		t.Fatalf("expected recovered document to have chunks")
	}
}
