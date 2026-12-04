package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/storage"
)

const workOrderResource = "example.work_order"

var fileActions = []string{"system.file.list", "system.file.show", "system.file.create", "system.file.edit", "system.file.delete", "system.file.download"}

type fileTestWorkOrder struct {
	oro.Model
	OwnerID      uint64
	DepartmentID uint64
}

func (fileTestWorkOrder) Define(s *oro.SchemaBuilder) { s.Table("test_work_orders") }

type fileTestExample struct{}

func (fileTestExample) Name() string      { return "example" }
func (fileTestExample) Depends() []string { return []string{"system"} }
func (fileTestExample) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.Models(fileTestWorkOrder{}); err != nil {
		return err
	}
	for _, resource := range []struct {
		name, path  string
		attachments bool
	}{
		{workOrderResource, "/work-orders", true},
		{"example.other_attachment_parent", "/other-attachment-parents", true},
		{"example.scoped_without_attachments", "/other-work-orders", false},
	} {
		if err := aula.Resource[fileTestWorkOrder](kit, resource.name, resource.path).Label("Work orders", "").
			DataScope(aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}).
			CRUD(func(builder *crud.Builder[fileTestWorkOrder, *oro.ModelQuery[fileTestWorkOrder]]) {
				builder.Actions(crud.ShowAction, crud.EditAction)
			}).Register(); err != nil {
			return err
		}
		if resource.attachments {
			if err := contract.RegisterFileParent(kit, resource.name); err != nil {
				return err
			}
		}
	}
	return nil
}

type fileTest struct{ *uploadTest }

func newFileTest(t *testing.T, prepareLegacy func(*oro.DB, string)) *fileTest {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	config := setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "system.db")}
	open := func() *oro.DB {
		db, err := aula.OpenDatabase(ctx, root, config)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	if prepareLegacy != nil {
		old := open()
		prepareLegacy(old, root)
		if err := old.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	db := open()
	app := aula.New().Setup(aula.SetupConfig{Root: root}).Database(db).Frontend(aula.FrontendConfig{}).Use(system.Module{}, fileTestExample{})
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx); _ = db.Close(ctx) })
	manager := app.Kit().Setup()
	if err := manager.Configure(ctx, config, func(context.Context, setup.DatabaseConfig) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := manager.Complete(ctx, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	return &fileTest{&uploadTest{t: t, app: app, db: db, root: root}}
}

func createFileTestRow[T any](t *testing.T, db *oro.DB, row *T) *T {
	t.Helper()
	created, err := db.Use[T]().Create(context.Background(), row)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func (test *fileTest) actor(token string, dept uint64, permissions []string, scopes ...service.RoleDataScope) uint64 {
	test.t.Helper()
	perms, err := json.Marshal(permissions)
	if err != nil {
		test.t.Fatal(err)
	}
	rules, err := json.Marshal(scopes)
	if err != nil {
		test.t.Fatal(err)
	}
	role := createFileTestRow(test.t, test.db, &model.Role{Name: token, Permissions: string(perms), DataScopes: rules})
	actor := createFileTestRow(test.t, test.db, &model.Administrator{Username: token, RoleID: role.ID, DepartmentID: dept, Enabled: true, Superuser: slices.Contains(permissions, "*")})
	createFileTestRow(test.t, test.db, &model.Session{TokenHash: service.TokenHash(token), AdminID: actor.ID, Expires: time.Now().Add(time.Hour).Unix()})
	return actor.ID
}

func (test *fileTest) multipart(target, name, mimeType string, data []byte, bearer string) *httptest.ResponseRecorder {
	test.t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range map[string]string{"storage": "public", "department_id": "900", "owner_id": "900"} {
		if err := writer.WriteField(key, value); err != nil {
			test.t.Fatal(err)
		}
	}
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="file"; filename="%s"`, name)},
		"Content-Type":        {mimeType},
	})
	if err != nil {
		test.t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		test.t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		test.t.Fatal(err)
	}
	return test.request(http.MethodPost, target, &body, writer.FormDataContentType(), bearer)
}

func readFileData[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var response struct{ Data T }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("invalid response %d %s: %v", w.Code, w.Body, err)
	}
	return response.Data
}

func (test *fileTest) createFile(name, bearer string) contract.File {
	test.t.Helper()
	w := test.multipart("/files", name, "text/plain", []byte("private content"), bearer)
	test.expect(w, 201)
	return readFileData[contract.File](test.t, w)
}

func TestPrivateFileLibrary(t *testing.T) {
	test := newFileTest(t, nil)
	page, registered := test.app.Kit().PageRegistry().Get("system.file.list")
	if !registered || page.Path != "/system/files" || page.Module != "pages/files.js" {
		t.Fatalf("file library page registration = %#v", page)
	}
	test.expect(test.request("GET", "/admin/assets/system/pages/files.js", nil, "", ""), 200)
	dept := createFileTestRow(t, test.db, &model.Department{Name: "Files department"}).ID
	actor := test.actor("owner", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("other", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("department", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeDepartment, Write: aula.ScopeSelf})
	test.actor("no-actions", dept, nil, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeAll})
	test.actor("no-scope", dept, fileActions)
	test.actor("read-actions", dept, []string{"system.file.list", "system.file.show"}, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeAll})

	payload := []byte("private content")
	w := test.multipart("/files", "report-a.txt", "text/plain", payload, "owner")
	test.expect(w, 201)
	file := readFileData[contract.File](t, w)
	fields := readFileData[map[string]any](t, w)
	for _, key := range []string{"path", "storage", "owner_id", "url", "access_key", "secret_key"} {
		if _, ok := fields[key]; ok {
			t.Fatalf("private metadata exposes %q: %s", key, w.Body)
		}
	}
	if file.ID == "" || file.DepartmentID != dept || file.Name != "report-a.txt" || file.Size != int64(len(payload)) || file.CreatedAt.IsZero() || file.Previewable {
		t.Fatalf("private metadata = %#v", file)
	}
	row, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
	if err != nil || row == nil || row.OwnerID != fmt.Sprint(actor) || !row.Private || row.Storage != storage.DiskPrivate {
		t.Fatalf("private storage or ownership metadata is incorrect: %v, %v", row, err)
	}
	test.createFile("report-b.txt", "owner")
	outside := test.createFile("report-other.txt", "other")
	test.createFile("ignore.csv", "owner")
	target := "/files/" + file.ID
	type fileWithWritable struct {
		contract.File
		Writable *bool `json:"writable"`
	}
	for _, page := range []int{1, 2} {
		w = test.request("GET", fmt.Sprintf("/files?keyword=report&page=%d&pageSize=1", page), nil, "", "owner")
		test.expect(w, 200)
		var list struct {
			Data []fileWithWritable
			Meta struct{ Total int }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Data) != 1 || list.Meta.Total != 2 || list.Data[0].ID == outside.ID || list.Data[0].Writable == nil || !*list.Data[0].Writable {
			t.Fatalf("scope/search/page = %s (%v)", w.Body, err)
		}
	}
	test.expect(test.request("GET", target, nil, "", "other"), 404)
	for _, tc := range []struct {
		bearer   string
		writable bool
	}{
		{"department", false},
		{"read-actions", true},
	} {
		w = test.request("GET", target, nil, "", tc.bearer)
		test.expect(w, 200)
		var row fileWithWritable
		if err := json.Unmarshal(w.Body.Bytes(), &row); err != nil || row.ID != file.ID || row.Writable == nil || *row.Writable != tc.writable {
			t.Fatalf("%s must see writable=%t independently of action permission: %s (%v)", tc.bearer, tc.writable, w.Body, err)
		}
	}
	test.expect(test.json("PATCH", target, map[string]string{"name": "no-action"}, "read-actions"), 403)
	test.expect(test.json("PATCH", target, map[string]string{"name": "not-writable"}, "department"), 404)
	test.expect(test.request("DELETE", target, nil, "", "department"), 404)
	test.expect(test.request("GET", target, nil, "", "no-actions"), 403)
	test.expect(test.request("GET", target, nil, "", "no-scope"), 404)
	test.expect(test.request("GET", target+"/download", nil, "", "no-actions"), 403)
	test.expect(test.request("GET", target+"/download", nil, "", "other"), 404)
	test.expect(test.request("GET", target+"/download", nil, "", ""), 401)
	test.expect(test.multipart("/files", "denied.txt", "text/plain", payload, "no-scope"), 403)
	test.expect(test.multipart("/files", "denied.txt", "text/plain", payload, "no-actions"), 403)
	test.expect(test.multipart("/files", "bad.exe", "text/plain", payload, "owner"), 400)
	test.expect(test.multipart("/files", "fake.png", "image/png", payload, "owner"), 400)

	w = test.request("GET", target+"/download", nil, "", "owner")
	test.expect(w, 200)
	if !bytes.Equal(w.Body.Bytes(), payload) || w.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("private download headers=%v body=%q", w.Header(), w.Body.Bytes())
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	w = test.multipart("/files", "photo.png", "application/octet-stream", encoded.Bytes(), "owner")
	test.expect(w, 201)
	photo := readFileData[contract.File](t, w)
	w = test.request("GET", "/files/"+photo.ID+"/download", nil, "", "owner")
	test.expect(w, 200)
	if !photo.Previewable || !bytes.Equal(w.Body.Bytes(), encoded.Bytes()) || w.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("private preview headers=%v row=%#v", w.Header(), photo)
	}
	w = test.request("GET", "/files/"+photo.ID+"/download?download=1", nil, "", "owner")
	test.expect(w, 200)
	if !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("forced download headers=%v", w.Header())
	}
	test.expect(test.request("GET", "/api/system/files/"+file.ID+"/"+file.Name, nil, "", ""), 404)
	test.expect(test.request("GET", "/admin/uploads/"+row.Path, nil, "", ""), 404)
	test.expect(test.json("PATCH", target, map[string]any{"name": "../unsafe.txt"}, "owner"), 400)
	w = test.json("PATCH", target, map[string]any{"name": "renamed.txt", "department_id": 900}, "owner")
	test.expect(w, 200)
	if changed := readFileData[contract.File](t, w); changed.Name != "renamed.txt" || changed.DepartmentID != dept {
		t.Fatalf("edit changed protected metadata: %#v", changed)
	}
	test.expect(test.json("PUT", target, map[string]string{"name": "again.txt"}, "owner"), 200)
	test.expect(test.request("DELETE", target, nil, "", "owner"), 200)
	test.expect(test.request("GET", target, nil, "", "owner"), 404)
	test.expect(test.request("GET", target+"/download", nil, "", "owner"), 404)
	stored, err := os.ReadFile(filepath.Join(test.root, "storage", "system-private-files", "private", filepath.FromSlash(row.Path)))
	if err != nil || !bytes.Equal(stored, payload) {
		t.Fatalf("archive removed the private object: %v", err)
	}
	for _, action := range []string{"create", "download", "edit", "delete"} {
		count, err := test.db.Use[model.Log]().Where("AdminID", actor).Where("Kind", "operation").Where("Action", "system.file."+action).Where("Success", true).Count(context.Background())
		if err != nil || count == 0 {
			t.Fatalf("missing file operation %q in the audit log: %v", action, err)
		}
	}
}

type UploadedFile struct {
	ID, Storage, Path, Name, Type, OwnerID string
	Size, ExpiresAt                        int64
	Completed, Backend                     bool
}

func (UploadedFile) Define(s *oro.SchemaBuilder) {
	s.Table("system_uploaded_files")
	s.Field("ID").String().Size(32).Primary()
	s.Field("Storage").String().Size(64).Index()
	s.Field("Path").String().Size(512).Unique()
	s.Field("Name").String().Size(255)
	s.Field("Size").BigInt()
	s.Field("Type").String().Size(128)
	s.Field("OwnerID").String().Size(128).Index()
	s.Field("ExpiresAt").BigInt().Index()
	s.Field("Completed").Bool().Default(false)
	s.Field("Backend").Bool().Default(false)
}

func TestLegacyPublicFilesAfterMigration(t *testing.T) {
	ctx := context.Background()
	old := UploadedFile{ID: strings.Repeat("a", 32), Storage: "public", Path: "uploads/2026/01/legacy.txt", Name: "legacy.txt", Type: "application/octet-stream", OwnerID: "1", Size: 6, Completed: true, Backend: true}
	test := newFileTest(t, func(db *oro.DB, root string) {
		if err := db.Register(UploadedFile{}); err != nil {
			t.Fatal(err)
		}
		if err := db.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		createFileTestRow(t, db, &old)
		disk := storage.New(storage.Root(filepath.Join(root, "storage"))).MustOf(storage.DiskPublic)
		if err := disk.PutString(ctx, old.Path, "legacy"); err != nil {
			t.Fatal(err)
		}
	})
	test.actor("root", 0, []string{"*"})
	for _, target := range []string{"/api/system/files/" + old.ID + "/" + old.Name, "/admin/" + old.Path} {
		w := test.request("GET", target, nil, "", "")
		test.expect(w, 200)
		if w.Body.String() != "legacy" || !strings.Contains(w.Header().Get("Cache-Control"), "public") {
			t.Fatalf("legacy file changed: headers=%v body=%q", w.Header(), w.Body.String())
		}
	}
	test.expect(test.request("DELETE", "/files/"+old.ID, nil, "", "root"), 404)
	test.expect(test.request("GET", "/files/"+old.ID+"/download", nil, "", "root"), 404)
	legacy := test.multipart("/upload", "new-public.txt", "text/plain", []byte("legacy upload"), "root")
	test.expect(legacy, 200)
	public := readFileData[uploadedFile](t, legacy)
	w := test.request("GET", public.URL, nil, "", "")
	test.expect(w, 200)
	if w.Body.String() != "legacy upload" {
		t.Fatalf("existing multipart upload no longer serves bytes: %s", w.Body)
	}
}
