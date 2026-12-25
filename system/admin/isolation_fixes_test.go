package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
)

func TestOpsAndAPIAppRoutesEnforcePermissions(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("noperm", 0, []string{})
	test.actor("scheduler", 0, []string{"system.schedule.list"})
	test.actor("apiuser", 0, []string{"system.api-app.list"})

	endpoints := []string{
		"/system/schedules/tasks",
		"/system/schedules/preview?cron_expr=0+3+*+*+*",
		"/system/schedules/1/logs",
		"/system/queues/overview",
		"/system/queues/jobs/1",
		"/api-apps/routes",
	}
	for _, ep := range endpoints {
		if w := test.request(http.MethodGet, ep, nil, "", "noperm"); w.Code != http.StatusForbidden {
			t.Fatalf("GET %s as noperm = %d, want 403 (%s)", ep, w.Code, w.Body.String())
		}
	}

	// Backward compatibility: schedule viewer can still load /queues/overview for the queue dropdown.
	if w := test.request(http.MethodGet, "/system/queues/overview", nil, "", "scheduler"); w.Code != http.StatusOK {
		t.Fatalf("GET /system/queues/overview as scheduler = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	if w := test.request(http.MethodGet, "/system/schedules/tasks", nil, "", "scheduler"); w.Code != http.StatusOK {
		t.Fatalf("GET /system/schedules/tasks as scheduler = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	if w := test.request(http.MethodGet, "/system/queues/jobs/1", nil, "", "scheduler"); w.Code != http.StatusForbidden {
		t.Fatalf("GET /system/queues/jobs/1 as scheduler = %d, want 403", w.Code)
	}
	if w := test.request(http.MethodGet, "/api-apps/routes", nil, "", "apiuser"); w.Code != http.StatusOK {
		t.Fatalf("GET /api-apps/routes as apiuser = %d, want 200 (%s)", w.Code, w.Body.String())
	}
}

func TestDownloadRejectsRetiredAndPrivateAndReceiveValidatesBeforeLock(t *testing.T) {
	test := newFileTest(t, nil)
	ctx := context.Background()

	// Retired public file must return 404.
	if _, err := test.db.Use[model.UploadedFile]().Create(ctx, &model.UploadedFile{
		ID: "retired1", Name: "old.txt", Path: "uploads/old.txt", Storage: "public",
		Size: 3, Type: "text/plain", Completed: true, Private: false, Retired: true,
	}); err != nil {
		t.Fatal(err)
	}
	if w := test.request(http.MethodGet, "/api/system/files/retired1/old.txt", nil, "", ""); w.Code != http.StatusNotFound {
		t.Fatalf("GET retired file = %d, want 404", w.Code)
	}

	// Private storage record must return 404 even if Private flag is false.
	if _, err := test.db.Use[model.UploadedFile]().Create(ctx, &model.UploadedFile{
		ID: "privdisk1", Name: "sec.txt", Path: "objects/sec.txt", Storage: "private",
		Size: 3, Type: "text/plain", Completed: true, Private: false, Retired: false,
	}); err != nil {
		t.Fatal(err)
	}
	if w := test.request(http.MethodGet, "/api/system/files/privdisk1/sec.txt", nil, "", ""); w.Code != http.StatusNotFound {
		t.Fatalf("GET private-disk file = %d, want 404", w.Code)
	}

	// receiveUpload on unknown ticket returns 404 without locking.
	req := httptest.NewRequest(http.MethodPut, "/api/system/uploads/nonexistent-ticket", strings.NewReader("abc"))
	w := httptest.NewRecorder()
	test.app.Kit().RouteRegistry().Handler().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("PUT unknown ticket = %d, want 404", w.Code)
	}

	// completeUpload on empty ticket returns 404 before locking.
	test.actor("uploader", 0, []string{"system.upload.complete"})
	if w := test.json(http.MethodPost, "/upload/complete", map[string]any{"ticket": "   "}, "uploader"); w.Code != http.StatusNotFound {
		t.Fatalf("POST /upload/complete empty ticket = %d, want 404 (%s)", w.Code, w.Body.String())
	}
}

func TestLogoutAndPartitionFallbackFromAulaKit(t *testing.T) {
	f := newRealAuthTest(t)
	ctx := context.Background()

	// Register partition on aula.Kit; kit.Partition must return the active partition.
	type pKey struct{}
	f.kit.SetPartition(func(c context.Context) string {
		v, _ := c.Value(pKey{}).(string)
		return v
	})
	if got := f.kit.Partition(context.WithValue(ctx, pKey{}, "t-9")); got != "t-9" {
		t.Fatalf("kit.Partition = %q, want t-9", got)
	}

	owner, err := aula.Request(ctx, f.kit, contract.EnsureOwner, contract.EnsureOwnerInput{
		Username: "root",
		Name:     "Root",
		Password: "password123",
	})
	if err != nil {
		t.Fatal(err)
	}
	issued, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{
		AdminID: owner.ID,
		TTL:     time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if w := f.do(http.MethodPost, "/logout", nil, "", issued.Token); w.Code != http.StatusOK {
		t.Fatalf("POST /logout = %d: %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodGet, "/me", nil, "", issued.Token); w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /me after logout = %d, want 401", w.Code)
	}
}
