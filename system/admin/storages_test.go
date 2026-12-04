package admin_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/storage"
)

type uploadIdentityModule struct{}

func (uploadIdentityModule) Name() string      { return "upload_identity" }
func (uploadIdentityModule) Depends() []string { return []string{"system"} }
func (uploadIdentityModule) Register(_ context.Context, kit *aula.Kit) error {
	kit.Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		header := value.(auth.Context).Request().Header.Get("Authorization")
		if header == "" {
			return nil, fmt.Errorf("authentication required")
		}
		owner := "1"
		if header == "Bearer other" {
			owner = "2"
		}
		permissions := []string{"*"}
		if header == "Bearer denied" {
			permissions = nil
		}
		return &auth.Info{Data: map[string]any{"id": owner, "permissions": permissions}}, nil
	}))
	return nil
}

type uploadTest struct {
	t    *testing.T
	app  *aula.App
	db   *oro.DB
	root string
}

func newUploadTest(t *testing.T, extra ...aula.Module) *uploadTest {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "system.db")})
	if err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db).Frontend(aula.FrontendConfig{}).Use(append([]aula.Module{system.Module{}, uploadIdentityModule{}}, extra...)...)
	app.Kit().RouteRegistry().OnError(func(_ *route.Context, err error) error { t.Logf("route error: %v", err); return err })
	app.Kit().Storage().RegisterDriver("local", storage.LocalDriver(storage.Root(filepath.Join(root, "storage"))))
	if err := app.Freeze(ctx); err != nil {
		db.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx); _ = db.Close(ctx) })
	return &uploadTest{t: t, app: app, db: db, root: root}
}

func (test *uploadTest) request(method, target string, body io.Reader, contentType, owner string) *httptest.ResponseRecorder {
	test.t.Helper()
	if !strings.HasPrefix(target, "/api/") && !strings.HasPrefix(target, "/admin/") {
		target = "/api/admin" + target
	}
	r := httptest.NewRequest(method, target, body)
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	if owner != "" {
		r.Header.Set("Authorization", "Bearer "+owner)
	}
	w := httptest.NewRecorder()
	test.app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
	return w
}

func (test *uploadTest) json(method, target string, body any, owner string) *httptest.ResponseRecorder {
	test.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		test.t.Fatal(err)
	}
	return test.request(method, target, bytes.NewReader(data), "application/json", owner)
}

func (test *uploadTest) expect(w *httptest.ResponseRecorder, statuses ...int) {
	test.t.Helper()
	for _, status := range statuses {
		if w.Code == status {
			return
		}
	}
	test.t.Fatalf("response=%d %s", w.Code, w.Body)
}

func (test *uploadTest) storage(input map[string]any) uint64 {
	test.t.Helper()
	w := test.json("POST", "/storages", input, "valid")
	test.expect(w, 200, 201)
	var result struct{ Data model.Storage }
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		test.t.Fatal(err)
	}
	if result.Data.ID == 0 {
		test.t.Fatal("storage identifier missing")
	}
	return result.Data.ID
}

func (test *uploadTest) settings(storage, mode string) *httptest.ResponseRecorder {
	return test.json("PUT", "/system/config", map[string]any{"storage": storage, "mode": mode, "max_size": 1, "extensions": "txt,png,bin"}, "valid")
}

func (test *uploadTest) ticket(name string, size int64, contentType string) uploadTicket {
	test.t.Helper()
	w := test.json("POST", "/upload/sign", uploadInput{Name: name, Size: size, Type: contentType}, "valid")
	test.expect(w, 200, 201)
	var result struct{ Data uploadTicket }
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		test.t.Fatal(err)
	}
	if result.Data.Complete["ticket"] == "" || result.Data.URL == "" {
		test.t.Fatal("Lumi upload ticket is incomplete")
	}
	return result.Data
}

func TestLocalStorageDefaultsAndLumiTicketLifecycle(t *testing.T) {
	test := newUploadTest(t)
	first := test.storage(map[string]any{"title": "First local", "name": "first", "driver": "local", "root": filepath.Join(test.root, "first")})
	test.storage(map[string]any{"title": "Second local", "name": "second", "driver": "local", "root": filepath.Join(test.root, "second")})
	test.expect(test.settings("first", "direct"), 400)
	test.expect(test.settings("missing", "backend"), 400)
	test.expect(test.settings("first", "backend"), 200)
	ticket := test.ticket("hello.txt", 5, "text/plain")
	test.expect(test.request("PUT", ticket.URL, strings.NewReader("too long"), "application/octet-stream", ""), 400)
	test.expect(test.request("PUT", ticket.URL, strings.NewReader("hello"), "application/octet-stream", ""), 204)
	test.expect(test.json("POST", "/upload/complete", ticket.Complete, "other"), 404)
	done := test.json("POST", "/upload/complete", ticket.Complete, "valid")
	test.expect(done, 200)
	var result struct{ Data uploadedFile }
	if err := json.Unmarshal(done.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data.Storage != "first" {
		t.Fatal("upload ignored the selected default storage")
	}
	test.expect(test.settings("second", "backend"), 200)
	read := test.request("GET", result.Data.URL, nil, "", "")
	test.expect(read, 200)
	if read.Body.String() != "hello" {
		t.Fatal("changing the default broke an existing upload")
	}
	test.expect(test.request("PUT", ticket.URL, strings.NewReader("other"), "application/octet-stream", ""), 404)
	test.expect(test.json("POST", "/upload/complete", ticket.Complete, "valid"), 200)
	test.expect(test.json("DELETE", fmt.Sprintf("/storages/%d", first), nil, "valid"), 400)
	test.expect(test.json("POST", "/upload/sign", uploadInput{Name: "hello.txt", Size: 5}, "denied"), 403)
	test.expect(test.json("POST", "/upload/sign", uploadInput{Name: "hello.exe", Size: 5}, "valid"), 400)
	test.expect(test.json("POST", "/upload/sign", uploadInput{Name: "hello.txt", Size: 2 << 20}, "valid"), 400)
	image := test.ticket("image.png", 5, "image/png")
	test.expect(test.request("PUT", image.URL, strings.NewReader("hello"), "image/png", ""), 400)
	expired := test.ticket("expired.txt", 5, "text/plain")
	_, err := test.db.Use[model.UploadedFile]().Where("ID", expired.Complete["ticket"]).Update(context.Background(), oro.Map{"ExpiresAt": time.Now().Add(-time.Minute).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	test.expect(test.request("PUT", expired.URL, strings.NewReader("hello"), "application/octet-stream", ""), 404)
	setting, err := test.db.Use[model.Setting]().Where("Key", "system.upload").First(context.Background())
	if err != nil || setting == nil {
		t.Fatal("upload settings were not persisted")
	}
	test.expect(test.json("PUT", fmt.Sprintf("/settings/%d", setting.ID), map[string]any{"key": "renamed", "value": "{}"}, "valid"), 400)
	test.expect(test.json("PUT", "/storages/invalid", map[string]any{}, "valid"), 400)
}

type s3Object struct {
	data        []byte
	contentType string
	etag        string
}
type s3Fixture struct {
	server            *httptest.Server
	mu                sync.Mutex
	objects           map[string]s3Object
	conditionalCopies int
	mutate            bool
}

func objectETag(data []byte) string { sum := md5.Sum(data); return hex.EncodeToString(sum[:]) }
func newS3Fixture(t *testing.T) *s3Fixture {
	fixture := &s3Fixture{objects: map[string]s3Object{}}
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "PUT,GET,HEAD,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.Header().Set("Access-Control-Expose-Headers", "ETag")
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
		key := r.URL.Path
		switch r.Method {
		case "PUT":
			if source := r.Header.Get("X-Amz-Copy-Source"); source != "" {
				source, _ = url.PathUnescape(source)
				object, ok := fixture.objects["/"+strings.TrimLeft(source, "/")]
				if !ok {
					w.WriteHeader(404)
					return
				}
				if match := r.Header.Get("X-Amz-Copy-Source-If-Match"); strings.Trim(match, `"`) != object.etag {
					w.WriteHeader(412)
					return
				}
				fixture.conditionalCopies++
				fixture.objects[key] = object
				w.Header().Set("Content-Type", "application/xml")
				fmt.Fprintf(w, `<CopyObjectResult><ETag>"%s"</ETag><LastModified>2026-11-17T00:00:00Z</LastModified></CopyObjectResult>`, object.etag)
				return
			}
			data, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(500)
				return
			}
			object := s3Object{data: data, contentType: r.Header.Get("Content-Type"), etag: objectETag(data)}
			fixture.objects[key] = object
			w.Header().Set("ETag", `"`+object.etag+`"`)
		case "GET", "HEAD":
			object, ok := fixture.objects[key]
			if !ok {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(object.data)))
			w.Header().Set("Content-Type", object.contentType)
			w.Header().Set("ETag", `"`+object.etag+`"`)
			if r.Method == "GET" {
				_, _ = w.Write(object.data)
				if fixture.mutate {
					object.data = []byte("changed")
					object.etag = objectETag(object.data)
					fixture.objects[key] = object
					fixture.mutate = false
				}
			}
		case "DELETE":
			delete(fixture.objects, key)
			w.WriteHeader(204)
		default:
			w.WriteHeader(405)
		}
	}))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func TestS3ProxyAndDirectUploadsUseRunaDriverAndVerifyTickets(t *testing.T) {
	test := newUploadTest(t)
	fixture := newS3Fixture(t)
	configuration := map[string]any{"title": "Object storage", "name": "objects", "driver": "s3", "bucket": "bucket", "region": "us-east-1", "endpoint": fixture.server.URL, "path_style": true, "prefix": "media", "access_key": "test-access-key", "secret_key": "test-secret-key"}
	id := test.storage(configuration)
	original, err := test.db.Use[model.Storage]().Where("ID", id).First(context.Background())
	if err != nil || original == nil || original.SecretKey != "test-secret-key" || original.AccessKey != "test-access-key" {
		t.Fatal("storage credentials were not stored as entered")
	}
	for _, target := range []string{"/storages", fmt.Sprintf("/storages/%d", id)} {
		w := test.json("GET", target, nil, "valid")
		test.expect(w, 200)
		if !strings.Contains(w.Body.String(), "test-secret-key") || !strings.Contains(w.Body.String(), "test-access-key") {
			t.Fatal("authorized storage reads did not return the original credentials")
		}
	}
	test.expect(test.json("PUT", fmt.Sprintf("/storages/%d", id), configuration, "valid"), 200)
	test.expect(test.settings("objects", "backend"), 200)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", "proxy.txt")
	_, _ = part.Write([]byte("proxy"))
	_ = form.Close()
	proxy := test.request("POST", "/upload", &body, form.FormDataContentType(), "valid")
	test.expect(proxy, 200)
	test.expect(test.settings("objects", "direct"), 200)
	configuration["enabled"] = false
	test.expect(test.json("PUT", fmt.Sprintf("/storages/%d", id), configuration, "valid"), 400)
	test.expect(test.json("DELETE", fmt.Sprintf("/storages/%d", id), nil, "valid"), 400)
	put := func(ticket uploadTicket, data string) {
		t.Helper()
		r, _ := http.NewRequest(ticket.Method, ticket.URL, strings.NewReader(data))
		for key, value := range ticket.Headers {
			r.Header.Set(key, value)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			t.Fatalf("S3 PUT=%d", response.StatusCode)
		}
	}
	ticket := test.ticket("direct.txt", 6, "text/plain")
	if !strings.HasPrefix(ticket.URL, fixture.server.URL+"/bucket/media/pending/") || !strings.Contains(ticket.URL, "X-Amz-Signature=") {
		t.Fatal("ticket is not a Runa S3 presigned upload")
	}
	put(ticket, "direct")
	test.expect(test.json("POST", "/upload/complete", ticket.Complete, "other"), 404)
	done := test.json("POST", "/upload/complete", ticket.Complete, "valid")
	test.expect(done, 200)
	var result struct{ Data uploadedFile }
	_ = json.Unmarshal(done.Body.Bytes(), &result)
	read := test.request("GET", result.Data.URL, nil, "", "")
	test.expect(read, 200)
	if read.Body.String() != "direct" {
		t.Fatal("completed S3 object is incorrect")
	}
	put(ticket, "replay")
	read = test.request("GET", result.Data.URL, nil, "", "")
	test.expect(read, 200)
	if read.Body.String() != "direct" {
		t.Fatal("replaying the presigned PUT replaced a published object")
	}
	wrong := test.ticket("wrong.txt", 3, "text/plain")
	put(wrong, "too big")
	test.expect(test.json("POST", "/upload/complete", wrong.Complete, "valid"), 400)
	changed := test.ticket("changed.txt", 5, "text/plain")
	put(changed, "hello")
	fixture.mu.Lock()
	fixture.mutate = true
	fixture.mu.Unlock()
	refused := test.json("POST", "/upload/complete", changed.Complete, "valid")
	if refused.Code == 200 {
		t.Fatal("an object changed after verification was published")
	}
	fixture.mu.Lock()
	copies := fixture.conditionalCopies
	fixture.mu.Unlock()
	if copies == 0 {
		t.Fatal("completion did not conditionally copy the verified S3 object")
	}
}

func TestStorageCRUDIsAudited(t *testing.T) {
	test := newUploadTest(t)
	ctx := context.Background()
	id := test.storage(map[string]any{"name": "local-audit", "title": "Local Audit", "driver": "local", "enabled": true})
	test.expect(test.json("PUT", fmt.Sprintf("/storages/%d", id), map[string]any{"name": "local-audit", "title": "Updated", "driver": "local", "enabled": true}, "valid"), 200)
	test.expect(test.request("DELETE", fmt.Sprintf("/storages/%d", id), nil, "", "valid"), 200)
	for _, action := range []string{"system.storage.create", "system.storage.edit", "system.storage.delete"} {
		if count, err := test.db.Use[model.Log]().Where("Kind", "operation").Where("Action", action).Where("Success", true).Count(ctx); err != nil || count == 0 {
			t.Fatalf("missing audit log for %s: count=%d err=%v", action, count, err)
		}
	}
}

type uploadInput struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Type    string `json:"type"`
	Storage string `json:"storage"`
	Ticket  string `json:"ticket"`
}

type uploadTicket struct {
	URL      string            `json:"url"`
	Method   string            `json:"method"`
	Headers  map[string]string `json:"headers"`
	Complete map[string]string `json:"complete"`
}

type uploadedFile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	Storage     string `json:"storage"`
	URL         string `json:"url"`
	Size        int64  `json:"size"`
	Type        string `json:"type"`
	ContentType string `json:"content_type"`
}
