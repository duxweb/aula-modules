package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
)

type folderMenuRow struct {
	folderTestView
	CanCreate *bool `json:"can_create"`
	CanRename *bool `json:"can_rename"`
	CanDelete *bool `json:"can_delete"`
}

func TestFileFolderMutationCapabilitiesAndAuthorization(t *testing.T) {
	test := newFileTest(t, nil)
	foundSchema := false
	for _, route := range test.app.Kit().RouteRegistry().Routes() {
		if route.RouteName != "system.file.folderList" {
			continue
		}
		foundSchema = true
		item := route.SchemaDef.Response.Properties["data"].Items
		for _, field := range []string{"id", "parent_id", "name", "can_create", "can_rename", "can_delete"} {
			if item.Properties[field] == nil {
				t.Fatalf("folder children Schema omitted %s", field)
			}
		}
	}
	if !foundSchema {
		t.Fatal("folder children Schema is not registered")
	}
	owner := test.actor("owner", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("root", 0, []string{"*"})
	test.actor("hidden", 0, nil, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeAll})
	parent := test.createFolder(0, "Parent", "owner")
	child := test.createFolder(parent.ID, "Child", "owner")
	t.Logf("GET children JSON: %s", test.request("GET", "/file-folders", nil, "", "owner").Body)
	for _, tc := range []struct {
		token       string
		permissions []string
		write       aula.DataScope
		create      bool
		rename      bool
		remove      bool
	}{
		{"creator", []string{"system.file.list", "system.file.create"}, aula.ScopeAll, true, false, false},
		{"editor", []string{"system.file.list", "system.file.edit"}, aula.ScopeAll, false, true, false},
		{"deleter", []string{"system.file.list", "system.file.delete"}, aula.ScopeAll, false, false, true},
		{"list-only", []string{"system.file.list"}, aula.ScopeAll, false, false, false},
		{"reader", fileActions, aula.ScopeSelf, false, false, false},
	} {
		test.actor(tc.token, 0, tc.permissions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: tc.write})
		w := test.request("GET", "/file-folders", nil, "", tc.token)
		test.expect(w, 200)
		rows := readFileData[[]folderMenuRow](t, w)
		if len(rows) != 1 || rows[0].CanCreate == nil || rows[0].CanRename == nil || rows[0].CanDelete == nil ||
			*rows[0].CanCreate != tc.create || *rows[0].CanRename != tc.rename || *rows[0].CanDelete != tc.remove {
			t.Fatalf("%s children capabilities: %s", tc.token, w.Body)
		}
		status := 403
		if tc.rename {
			status = 200
		}
		test.expect(test.json("PATCH", fmt.Sprintf("/file-folders/%d", child.ID), map[string]string{"name": "Child"}, tc.token), status)
		status = 403
		if tc.remove {
			status = 409
		}
		test.expect(test.request("DELETE", fmt.Sprintf("/file-folders/%d", parent.ID), nil, "", tc.token), status)
	}
	for _, token := range []string{"owner", "root"} {
		test.expect(test.json("PATCH", "/file-folders/0", map[string]string{"name": "root"}, token), 403)
		test.expect(test.request("DELETE", "/file-folders/0", nil, "", token), 403)
	}
	for _, token := range []string{"owner", "hidden", "list-only"} {
		id := uint64(999999)
		if token == "hidden" {
			id = child.ID
		}
		path := fmt.Sprintf("/file-folders/%d", id)
		test.expect(test.json("PATCH", path, map[string]string{"name": ""}, token), 404)
		test.expect(test.request("DELETE", path, nil, "", token), 404)
	}
	for _, method := range []string{"PATCH", "DELETE"} {
		test.expect(test.json(method, fmt.Sprintf("/file-folders/%d", child.ID), map[string]string{"name": "Child"}, ""), 401)
	}
	isolated := test.actor("isolated", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	hiddenDescendant := createFileTestRow(t, test.db, &model.FileFolder{ParentID: parent.ID, Name: "Owned but unreachable", OwnerID: isolated})
	for _, id := range []uint64{parent.ID, hiddenDescendant.ID} {
		target := fmt.Sprintf("/file-folders/%d", id)
		test.expect(test.json("PATCH", target, map[string]string{"name": "hidden"}, "isolated"), 404)
		test.expect(test.request("DELETE", target, nil, "", "isolated"), 404)
	}
	blocked := createFileTestRow(t, test.db, &model.FileFolder{Name: "Read-only parent", OwnerID: owner + 1000})
	owned := createFileTestRow(t, test.db, &model.FileFolder{ParentID: blocked.ID, Name: "Owned child", OwnerID: owner})
	actor, err := test.db.Use[model.Administrator]().Where("ID", owner).First(context.Background())
	if err != nil || actor == nil {
		t.Fatalf("actor: %+v, %v", actor, err)
	}
	rules, _ := json.Marshal([]service.RoleDataScope{{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeSelf}})
	if _, err := test.db.Use[model.Role]().Where("ID", actor.RoleID).Update(context.Background(), oro.Map{"DataScopes": rules}); err != nil {
		t.Fatal(err)
	}
	w := test.request("GET", fmt.Sprintf("/file-folders?parent_id=%d", blocked.ID), nil, "", "owner")
	test.expect(w, 200)
	rows := readFileData[[]folderMenuRow](t, w)
	if len(rows) != 1 || *rows[0].CanCreate || *rows[0].CanRename || *rows[0].CanDelete {
		t.Fatalf("ancestor write restriction missing from menu: %s", w.Body)
	}
	target := fmt.Sprintf("/file-folders/%d", owned.ID)
	test.expect(test.json("PATCH", target, map[string]string{"name": "denied"}, "owner"), 403)
	test.expect(test.request("DELETE", target, nil, "", "owner"), 403)
	test.expect(test.json("POST", "/file-folders", map[string]any{"parent_id": owned.ID, "name": "denied"}, "owner"), 403)
	test.expect(test.multipart(fmt.Sprintf("/files?folder_id=%d", owned.ID), "denied.txt", "text/plain", []byte("data"), "owner"), 403)
	permissions := test.app.Kit().Permissions().Names()
	if permissions["system.file.folderRename"] || permissions["system.file.folderDelete"] {
		t.Fatal("folder mutations introduced independent action grants")
	}
}

func TestFileFolderRenameAndSoftDeletePreserveIdentity(t *testing.T) {
	test := newFileTest(t, nil)
	owner := test.actor("owner", 0, append(slices.Clone(fileActions), workOrderResource+".show", workOrderResource+".edit"),
		service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf},
		service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	parent := test.createFolder(0, "Parent", "owner")
	child := test.createFolder(parent.ID, "Child", "owner")
	leaf := test.createFolder(child.ID, "Leaf", "owner")
	file := test.createFile("stable.txt", "owner")
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": child.ID}, "owner"), 200)
	attachment := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	test.expect(test.request("PUT", attachment+"/"+file.ID, nil, "", "owner"), 200)
	before, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
	if err != nil || before == nil {
		t.Fatalf("file: %+v, %v", before, err)
	}
	refs, err := test.db.Use[model.FileReference]().Where("FileID", file.ID).Get(context.Background())
	if err != nil || len(refs) != 1 {
		t.Fatalf("references: %+v, %v", refs, err)
	}
	target := fmt.Sprintf("/file-folders/%d", child.ID)
	for _, name := range []string{"", " ", ".", "..", "../escape", `a\b`, "bad\x00name", strings.Repeat("x", 256)} {
		test.expect(test.json("PATCH", target, map[string]string{"name": name}, "owner"), 400)
	}
	for _, id := range []string{"-1", "+1", "1.2", "abc", "18446744073709551616"} {
		test.expect(test.json("PATCH", "/file-folders/"+id, map[string]string{"name": "valid"}, "owner"), 400)
		test.expect(test.request("DELETE", "/file-folders/"+id, nil, "", "owner"), 400)
	}
	w := test.json("PATCH", target, map[string]any{"name": " Renamed ", "id": 9999, "parent_id": 0, "owner_id": 9999, "department_id": 9999}, "owner")
	test.expect(w, 200)
	if renamed := readFileData[folderTestView](t, w); renamed.ID != child.ID || renamed.ParentID != parent.ID || renamed.Name != "Renamed" {
		t.Fatalf("rename response: %s", w.Body)
	}
	t.Logf("PATCH JSON: %s", w.Body)
	test.expect(test.json("PATCH", target, map[string]string{"name": "Renamed"}, "owner"), 200)
	page := test.folders(leaf.ID, "owner")
	if len(page.Extra.Breadcrumbs) != 3 || page.Extra.Breadcrumbs[1].ID != child.ID || page.Extra.Breadcrumbs[1].Name != "Renamed" {
		t.Fatalf("nested breadcrumbs did not follow rename: %+v", page)
	}
	test.expect(test.request("DELETE", target, nil, "", "owner"), 409)
	test.expect(test.request("DELETE", fmt.Sprintf("/file-folders/%d", leaf.ID), nil, "", "owner"), 200)
	test.expect(test.request("DELETE", target, nil, "", "owner"), 409)
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": parent.ID}, "owner"), 200)
	w = test.request("DELETE", target, nil, "", "owner")
	test.expect(w, 200)
	if strings.TrimSpace(w.Body.String()) != `{"data":{"ok":true}}` {
		t.Fatalf("delete JSON: %s", w.Body)
	}
	t.Logf("DELETE JSON: %s", w.Body)
	retired, err := test.db.Use[model.FileFolder]().Where("ID", child.ID).First(context.Background())
	if err != nil || retired == nil || !retired.Retired || retired.ParentID != parent.ID || retired.OwnerID != owner {
		t.Fatalf("folder was not safely tombstoned: %+v, %v", retired, err)
	}
	for _, method := range []string{"PATCH", "DELETE"} {
		test.expect(test.json(method, target, map[string]string{"name": "resurrect"}, "owner"), 404)
	}
	test.expect(test.request("GET", fmt.Sprintf("/file-folders?parent_id=%d", child.ID), nil, "", "owner"), 404)
	test.expect(test.request("GET", fmt.Sprintf("/files?folder_id=%d", child.ID), nil, "", "owner"), 404)
	test.expect(test.json("POST", "/file-folders", map[string]any{"parent_id": child.ID, "name": "orphan"}, "owner"), 404)
	test.expect(test.multipart(fmt.Sprintf("/files?folder_id=%d", child.ID), "orphan.txt", "text/plain", []byte("data"), "owner"), 404)
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": child.ID}, "owner"), 404)
	after, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
	want := *before
	want.FolderID = parent.ID
	if err != nil || after == nil || *after != want {
		t.Fatalf("folder mutations changed private metadata: %+v, want %+v (%v)", after, want, err)
	}
	afterRefs, err := test.db.Use[model.FileReference]().Where("FileID", file.ID).Get(context.Background())
	if err != nil || !reflect.DeepEqual(refs, afterRefs) {
		t.Fatalf("folder mutations rewrote references: %+v, %v", afterRefs, err)
	}
	bytes, err := os.ReadFile(filepath.Join(test.root, "storage", "system-private-files", "private", filepath.FromSlash(before.Path)))
	if err != nil || string(bytes) != "private content" {
		t.Fatalf("folder mutations changed private bytes: %q, %v", bytes, err)
	}
	for _, path := range []string{"/files/" + file.ID + "/download", attachment + "/" + file.ID + "/download"} {
		w := test.request("GET", path, nil, "", "owner")
		test.expect(w, 200)
		if w.Body.String() != "private content" {
			t.Fatalf("reference download broke: %s", w.Body)
		}
	}
	if rows := test.folders(parent.ID, "owner").Data; len(rows) != 0 {
		t.Fatalf("tombstones were listed: %+v", rows)
	}
	replacement := test.createFolder(parent.ID, "Renamed", "owner")
	if replacement.ID == child.ID {
		t.Fatal("new folder reused a retired private association ID")
	}
}

func TestFileFolderDeleteHiddenEntriesAndRetiredAssociations(t *testing.T) {
	test := newFileTest(t, nil)
	owner := test.actor("owner", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	other := test.actor("other", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	var conflict string
	for _, kind := range []string{"child", "hidden-child", "file", "hidden-file", "pending-file", "exclusive-file", "public-file"} {
		folder := test.createFolder(0, kind, "owner")
		if strings.Contains(kind, "child") {
			actor := owner
			if kind == "hidden-child" {
				actor = other
			}
			createFileTestRow(t, test.db, &model.FileFolder{ParentID: folder.ID, Name: "secret-child-name", OwnerID: actor})
		} else {
			actor := owner
			if kind == "hidden-file" {
				actor = other
			}
			createFileTestRow(t, test.db, &model.UploadedFile{ID: kind + "-secret-id", Name: "secret-file-name", Path: "objects/" + kind,
				FolderID: folder.ID, OwnerID: fmt.Sprint(actor), Private: kind != "public-file", Storage: storage.DiskPrivate,
				Completed: kind != "pending-file", Exclusive: kind == "exclusive-file"})
		}
		w := test.request("DELETE", fmt.Sprintf("/file-folders/%d", folder.ID), nil, "", "owner")
		test.expect(w, 409)
		if conflict == "" {
			conflict = w.Body.String()
			t.Logf("409 JSON: %s", w.Body)
		} else if conflict != w.Body.String() {
			t.Fatalf("non-empty error exposed entry details: %s, want %s", w.Body, conflict)
		}
		if strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "count") {
			t.Fatalf("hidden entry leaked: %s", w.Body)
		}
		row, err := test.db.Use[model.FileFolder]().Where("ID", folder.ID).First(context.Background())
		if err != nil || row == nil || row.Retired {
			t.Fatalf("nonempty folder changed: %+v, %v", row, err)
		}
	}
	folder := test.createFolder(0, "Retired associations", "owner")
	file := test.createFile("retired.txt", "owner")
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": folder.ID}, "owner"), 200)
	test.expect(test.request("DELETE", "/files/"+file.ID, nil, "", "owner"), 200)
	test.expect(test.request("DELETE", fmt.Sprintf("/file-folders/%d", folder.ID), nil, "", "owner"), 200)
	row, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
	if err != nil || row == nil || !row.Retired || row.FolderID != folder.ID {
		t.Fatalf("retired file association was destroyed: %+v, %v", row, err)
	}
}

func TestFileFolderConcurrentDeleteDoesNotOrphanWrites(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	for _, operation := range []string{"child", "upload", "move", "move-out"} {
		t.Run(operation, func(t *testing.T) {
			for attempt := 0; attempt < 12; attempt++ {
				parent := test.createFolder(0, fmt.Sprintf("%s-parent-%d", operation, attempt), "root")
				folder := test.createFolder(parent.ID, "Destination", "root")
				var file contract.File
				if operation == "move" || operation == "move-out" {
					file = test.createFile("move.txt", "root")
					if operation == "move-out" {
						test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": folder.ID}, "root"), 200)
					}
				}
				start := make(chan struct{})
				writer := make(chan *httptest.ResponseRecorder, 1)
				deleter := make(chan *httptest.ResponseRecorder, 1)
				go func() {
					<-start
					switch operation {
					case "child":
						writer <- test.json("POST", "/file-folders", map[string]any{"parent_id": folder.ID, "name": "Nested"}, "root")
					case "upload":
						writer <- test.multipart(fmt.Sprintf("/files?folder_id=%d", folder.ID), "upload.txt", "text/plain", []byte("concurrent bytes"), "root")
					case "move":
						writer <- test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": folder.ID}, "root")
					case "move-out":
						writer <- test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": parent.ID}, "root")
					}
				}()
				go func() {
					<-start
					deleter <- test.request("DELETE", fmt.Sprintf("/file-folders/%d", folder.ID), nil, "", "root")
				}()
				close(start)
				var write, remove *httptest.ResponseRecorder
				select {
				case write = <-writer:
				case <-time.After(15 * time.Second):
					t.Fatal("writer deadlocked")
				}
				select {
				case remove = <-deleter:
				case <-time.After(15 * time.Second):
					t.Fatal("deleter deadlocked")
				}
				valid := (remove.Code == 200 && write.Code == 404) || (remove.Code == 409 && (write.Code == 201 || write.Code == 200))
				if operation == "move-out" {
					valid = write.Code == 200 && (remove.Code == 200 || remove.Code == 409)
				}
				if !valid {
					t.Fatalf("attempt %d: writer=%d %s, deleter=%d %s", attempt, write.Code, write.Body, remove.Code, remove.Body)
				}
				assertNoActiveFolderOrphans(t, test)
			}
		})
	}
}

func assertNoActiveFolderOrphans(t *testing.T, test *fileTest) {
	t.Helper()
	folders, err := test.db.Use[model.FileFolder]().Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	active := map[uint64]bool{0: true}
	for _, row := range folders {
		active[row.ID] = !row.Retired
	}
	for _, row := range folders {
		if !row.Retired && !active[row.ParentID] {
			t.Fatalf("active child %d points to inactive parent %d", row.ID, row.ParentID)
		}
	}
	files, err := test.db.Use[model.UploadedFile]().Where("Retired", false).Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range files {
		if !active[row.FolderID] {
			t.Fatalf("active file %s points to inactive folder %d", row.ID, row.FolderID)
		}
	}
}

func TestFileFolderDeleteRejectsStaleWriteSnapshots(t *testing.T) {
	for _, operation := range []string{"child", "upload", "move", "rename"} {
		t.Run(operation, func(t *testing.T) {
			test := newFileTest(t, nil)
			test.actor("root", 0, []string{"*"})
			parent := test.createFolder(0, "Parent", "root")
			folder := test.createFolder(parent.ID, "Destination", "root")
			var file contract.File
			if operation == "move" {
				file = test.createFile("move.txt", "root")
			}
			gate := int32(2)
			if operation == "child" {
				gate = 1
			}
			var snapshots atomic.Int32
			held, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			t.Cleanup(test.db.On(oro.AfterFind, func(ctx context.Context, event *oro.Event) error {
				row, ok := event.Model.(*model.FileFolder)
				if !ok || row.ID != folder.ID || event.DB != test.db || snapshots.Add(1) != gate {
					return nil
				}
				close(held)
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(15 * time.Second):
					return fmt.Errorf("stale snapshot gate timed out")
				}
			}))
			t.Cleanup(unblock)
			writer := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				switch operation {
				case "child":
					writer <- test.json("POST", "/file-folders", map[string]any{"parent_id": folder.ID, "name": "Orphan"}, "root")
				case "upload":
					writer <- test.multipart(fmt.Sprintf("/files?folder_id=%d", folder.ID), "orphan.txt", "text/plain", []byte("unpublished bytes"), "root")
				case "move":
					writer <- test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": folder.ID}, "root")
				case "rename":
					writer <- test.json("PATCH", fmt.Sprintf("/file-folders/%d", folder.ID), map[string]string{"name": "Resurrected"}, "root")
				}
			}()
			select {
			case <-held:
			case <-time.After(15 * time.Second):
				t.Fatal("writer did not capture its preflight snapshot")
			}
			test.expect(test.request("DELETE", fmt.Sprintf("/file-folders/%d", folder.ID), nil, "", "root"), 200)
			unblock()
			select {
			case w := <-writer:
				test.expect(w, 404)
			case <-time.After(15 * time.Second):
				t.Fatal("stale writer did not complete")
			}
			assertNoActiveFolderOrphans(t, test)
			if operation == "upload" {
				entries, err := os.ReadDir(filepath.Join(test.root, "storage", "system-private-files", "private", "objects"))
				if err != nil || len(entries) != 0 {
					t.Fatalf("rejected stale upload left private objects: %v, %v", entries, err)
				}
			}
		})
	}
}
