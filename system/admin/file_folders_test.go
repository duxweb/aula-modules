package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
)

type folderTestView struct {
	ID       uint64 `json:"id"`
	ParentID uint64 `json:"parent_id"`
	Name     string `json:"name"`
}

type folderTestPage struct {
	Data  []folderTestView `json:"data"`
	Extra struct {
		Breadcrumbs []folderTestView `json:"breadcrumbs"`
		CanCreate   *bool            `json:"can_create"`
		CanUpload   *bool            `json:"can_upload"`
		CanMoveIn   *bool            `json:"can_move_in"`
	} `json:"extra"`
}

func (test *fileTest) createFolder(parent uint64, name, token string) folderTestView {
	test.t.Helper()
	w := test.json("POST", "/file-folders", map[string]any{"parent_id": parent, "name": name, "owner_id": 9999, "department_id": 9999}, token)
	test.expect(w, 201)
	return readFileData[folderTestView](test.t, w)
}

func (test *fileTest) folders(parent uint64, token string) folderTestPage {
	test.t.Helper()
	w := test.request("GET", fmt.Sprintf("/file-folders?parent_id=%d", parent), nil, "", token)
	test.expect(w, 200)
	var result folderTestPage
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		test.t.Fatal(err)
	}
	if result.Data == nil || result.Extra.Breadcrumbs == nil || result.Extra.CanCreate == nil || result.Extra.CanUpload == nil || result.Extra.CanMoveIn == nil {
		test.t.Fatalf("incomplete folder contract: %s", w.Body)
	}
	return result
}

func assertFolderFileIDs(t *testing.T, test *fileTest, token, query string, want ...string) {
	t.Helper()
	page := filterPage(t, test, token, query)
	got := make([]string, 0, len(page.Data))
	for _, file := range page.Data {
		got = append(got, file.ID)
	}
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if page.Meta.Total != len(want) || !slices.Equal(got, want) {
		t.Fatalf("%s %q: total=%d ids=%v, want %v", token, query, page.Meta.Total, got, want)
	}
}

func TestFileFolderRegistrationAndCapabilities(t *testing.T) {
	test := newFileTest(t, nil)
	dept := createFileTestRow(t, test.db, &model.Department{Name: "Files"}).ID
	owner := test.actor("owner", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	for _, tc := range []struct {
		token       string
		permissions []string
		write       aula.DataScope
		create      bool
		move        bool
	}{
		{"editor", []string{"system.file.list", "system.file.edit"}, aula.ScopeAll, false, true},
		{"creator", []string{"system.file.list", "system.file.create"}, aula.ScopeAll, true, false},
		{"reader", fileActions, aula.ScopeNone, false, false},
		{"list-only", []string{"system.file.list"}, aula.ScopeAll, false, false},
	} {
		test.actor(tc.token, dept, tc.permissions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: tc.write})
		page := test.folders(0, tc.token)
		if len(page.Data) != 0 || len(page.Extra.Breadcrumbs) != 0 || *page.Extra.CanCreate != tc.create || *page.Extra.CanUpload != tc.create || *page.Extra.CanMoveIn != tc.move {
			t.Fatalf("%s root capabilities = %+v", tc.token, page)
		}
		w := test.request("GET", "/files?folder_id=0", nil, "", tc.token)
		test.expect(w, 200)
		var response struct{ Extra map[string]bool }
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Extra["can_create"] != tc.create || response.Extra["can_upload"] != tc.create || response.Extra["can_move_in"] != tc.move {
			t.Fatalf("%s file-list capabilities: %s (%v)", tc.token, w.Body, err)
		}
	}
	test.actor("no-actions", dept, nil, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeAll})
	test.actor("no-read", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeNone, Write: aula.ScopeAll})
	test.expect(test.request("GET", "/file-folders", nil, "", ""), 401)
	test.expect(test.request("GET", "/file-folders", nil, "", "no-actions"), 403)
	test.expect(test.json("POST", "/file-folders", map[string]string{"name": "denied"}, "no-actions"), 403)
	test.expect(test.json("POST", "/file-folders", map[string]string{"name": "denied"}, "editor"), 403)
	test.expect(test.json("POST", "/file-folders", map[string]string{"name": "denied"}, "reader"), 403)
	test.expect(test.json("POST", "/file-folders", map[string]string{"name": "denied"}, "no-read"), 403)
	page := test.folders(0, "no-read")
	if *page.Extra.CanCreate || *page.Extra.CanUpload || *page.Extra.CanMoveIn || len(page.Data) != 0 {
		t.Fatalf("write scope bypassed read scope: %+v", page)
	}
	w := test.json("POST", "/file-folders", map[string]string{"name": " Documents "}, "owner")
	test.expect(w, 201)
	parent := readFileData[folderTestView](t, w)
	if parent.ID == 0 || parent.ParentID != 0 || parent.Name != "Documents" {
		t.Fatalf("root folder = %+v", parent)
	}
	child := test.createFolder(parent.ID, "Evidence", "owner")
	row, err := test.db.Use[model.FileFolder]().Where("ID", child.ID).First(context.Background())
	if err != nil || row == nil || row.OwnerID != owner || row.DepartmentID != dept {
		t.Fatalf("folder ownership was not server stamped: %+v, %v", row, err)
	}
	page = test.folders(0, "owner")
	if !reflect.DeepEqual(page.Data, []folderTestView{parent}) || len(page.Extra.Breadcrumbs) != 0 {
		t.Fatalf("root listing = %+v", page)
	}
	page = test.folders(parent.ID, "owner")
	if !reflect.DeepEqual(page.Data, []folderTestView{child}) || len(page.Extra.Breadcrumbs) != 1 || page.Extra.Breadcrumbs[0].ID != parent.ID {
		t.Fatalf("child listing = %+v", page)
	}
	page = test.folders(child.ID, "owner")
	if len(page.Data) != 0 || len(page.Extra.Breadcrumbs) != 2 || page.Extra.Breadcrumbs[0].ID != parent.ID || page.Extra.Breadcrumbs[1].ID != child.ID {
		t.Fatalf("breadcrumbs = %+v", page)
	}
	permissions := test.app.Kit().Permissions().Names()
	if permissions["system.file.folderList"] || permissions["system.file.folderCreate"] {
		t.Fatal("folder helper routes introduced new action grants")
	}
}

func TestFileFolderFiltersAreAnIntersection(t *testing.T) {
	test := newFileTest(t, nil)
	owner := test.actor("owner", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	other := test.actor("other", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	folder := test.createFolder(0, "Chosen", "owner")
	child := test.createFolder(folder.ID, "Child", "owner")
	sibling := test.createFolder(0, "Sibling", "owner")
	hidden := test.createFolder(0, "Private", "other")
	var stamp int64
	add := func(id, name, mime string, folderID, actor uint64, exclusive bool) {
		stamp++
		createFileTestRow(t, test.db, &model.UploadedFile{ID: id, Path: "objects/" + id, Name: name, Type: mime, OwnerID: fmt.Sprint(actor), FolderID: folderID,
			Storage: storage.DiskPrivate, Private: true, Completed: true, UploadedAt: stamp, Exclusive: exclusive})
	}
	var all []string
	for _, tc := range []struct{ kind, mime string }{{"image", "image/png"}, {"document", "application/pdf"}, {"video", "video/mp4"}, {"audio", "audio/mpeg"}, {"other", "application/zip"}} {
		id := "chosen-" + tc.kind
		add(id, "report-"+tc.kind, tc.mime, folder.ID, owner, false)
		add("root-"+tc.kind, "report-"+tc.kind, tc.mime, 0, owner, false)
		add("sibling-"+tc.kind, "report-"+tc.kind, tc.mime, sibling.ID, owner, false)
		add("child-"+tc.kind, "report-"+tc.kind, tc.mime, child.ID, owner, false)
		add("nonkeyword-"+tc.kind, "unrelated", tc.mime, folder.ID, owner, false)
		add("outside-"+tc.kind, "report-"+tc.kind, tc.mime, folder.ID, other, false)
		add("hidden-"+tc.kind, "report-"+tc.kind, tc.mime, hidden.ID, owner, false)
		add("exclusive-"+tc.kind, "report-"+tc.kind, tc.mime, folder.ID, owner, true)
		query := fmt.Sprintf("folder_id=%d&kind=%s&keyword=report&pageSize=1", folder.ID, tc.kind)
		assertFolderFileIDs(t, test, "owner", query, id)
		page := filterPage(t, test, "owner", query+"&page=2")
		if page.Meta.Total != 1 || len(page.Data) != 0 {
			t.Fatalf("folder/kind/keyword pagination = %+v", page)
		}
		all = append(all, id, "root-"+tc.kind, "sibling-"+tc.kind, "child-"+tc.kind, "nonkeyword-"+tc.kind)
	}
	assertFolderFileIDs(t, test, "owner", "pageSize=100", all...)
	assertFolderFileIDs(t, test, "owner", "folder_id=0", "root-image", "root-document", "root-video", "root-audio", "root-other")
	assertFolderFileIDs(t, test, "owner", fmt.Sprintf("folder_id=%d&keyword=absent", folder.ID))
	w := test.request("GET", "/files/chosen-video?folder_id=invalid&kind=invalid", nil, "", "owner")
	test.expect(w, 200)
	var shown contract.File
	if err := json.Unmarshal(w.Body.Bytes(), &shown); err != nil || shown.ID != "chosen-video" || shown.FolderID != folder.ID {
		t.Fatalf("show lost folder association: %s (%v)", w.Body, err)
	}
}

func TestFileFolderInputValidation(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	for _, raw := range []string{"", "-1", "+1", "1.2", "abc", "18446744073709551616", "0&folder_id=1"} {
		test.expect(test.request("GET", "/files?folder_id="+raw, nil, "", "root"), 400)
		test.expect(test.multipart("/files?folder_id="+raw, "invalid.txt", "text/plain", []byte("data"), "root"), 400)
		parent := strings.ReplaceAll(raw, "folder_id", "parent_id")
		test.expect(test.request("GET", "/file-folders?parent_id="+parent, nil, "", "root"), 400)
	}
	for _, name := range []string{"", " ", ".", "..", "../escape", `a\b`, "bad\x00name", strings.Repeat("x", 256)} {
		test.expect(test.json("POST", "/file-folders", map[string]any{"name": name}, "root"), 400)
	}
	for _, body := range []any{map[string]any{"name": "invalid", "parent_id": -1}, map[string]any{"name": "invalid", "parent_id": "1"}} {
		test.expect(test.json("POST", "/file-folders", body, "root"), 400, 422)
	}
	for _, path := range []string{"/files?folder_id=999999", "/file-folders?parent_id=999999"} {
		test.expect(test.request("GET", path, nil, "", "root"), 404)
	}
	test.expect(test.json("POST", "/file-folders", map[string]any{"name": "missing", "parent_id": 999999}, "root"), 404)
	test.expect(test.multipart("/files?folder_id=999999", "missing.txt", "text/plain", []byte("data"), "root"), 404)
	file := test.createFile("root.txt", "root")
	if file.FolderID != 0 {
		t.Fatalf("upload without folder_id did not default to root: %+v", file)
	}
	for _, body := range []any{map[string]any{}, map[string]any{"name": nil, "folder_id": nil}, map[string]any{"name": ""}, map[string]any{"folder_id": -1}, map[string]any{"folder_id": "1"}} {
		test.expect(test.json("PATCH", "/files/"+file.ID, body, "root"), 400, 422)
	}
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"name": "must-not-change.txt", "folder_id": 999999}, "root"), 404)
	row, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
	if err != nil || row == nil || row.Name != file.Name || row.FolderID != 0 {
		t.Fatalf("failed move partially renamed file: %+v, %v", row, err)
	}
}

func TestFileFolderAncestryAndWriteScopes(t *testing.T) {
	test := newFileTest(t, nil)
	owner := test.actor("owner", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("peer", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("reader", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeSelf})
	visible := test.createFolder(0, "Visible", "owner")
	hidden := test.createFolder(0, "Hidden parent", "peer")
	blockedChild := createFileTestRow(t, test.db, &model.FileFolder{ParentID: hidden.ID, Name: "Owned child", OwnerID: owner})
	orphan := createFileTestRow(t, test.db, &model.FileFolder{ParentID: 999999, Name: "Orphan", OwnerID: owner})
	cycle := createFileTestRow(t, test.db, &model.FileFolder{Name: "Cycle", OwnerID: owner})
	cycleChild := createFileTestRow(t, test.db, &model.FileFolder{ParentID: cycle.ID, Name: "Cycle child", OwnerID: owner})
	if _, err := test.db.Use[model.FileFolder]().Where("ID", cycle.ID).Update(context.Background(), oro.Map{"ParentID": cycleChild.ID}); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []uint64{hidden.ID, blockedChild.ID, orphan.ID, cycle.ID, cycleChild.ID} {
		test.expect(test.request("GET", fmt.Sprintf("/file-folders?parent_id=%d", folder), nil, "", "owner"), 404)
		test.expect(test.request("GET", fmt.Sprintf("/files?folder_id=%d", folder), nil, "", "owner"), 404)
		test.expect(test.json("POST", "/file-folders", map[string]any{"name": "denied", "parent_id": folder}, "owner"), 404)
		test.expect(test.multipart(fmt.Sprintf("/files?folder_id=%d", folder), "denied.txt", "text/plain", []byte("data"), "owner"), 404)
	}
	page := test.folders(0, "owner")
	if !reflect.DeepEqual(page.Data, []folderTestView{visible}) {
		t.Fatalf("unreachable folders escaped ancestor filtering: %+v", page.Data)
	}
	file := test.createFile("owned.txt", "owner")
	for _, folder := range []uint64{hidden.ID, blockedChild.ID, orphan.ID, cycle.ID} {
		test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": folder}, "owner"), 404)
	}
	page = test.folders(visible.ID, "reader")
	if *page.Extra.CanCreate || *page.Extra.CanUpload || *page.Extra.CanMoveIn {
		t.Fatalf("readable-only target advertised writes: %+v", page)
	}
	test.expect(test.json("POST", "/file-folders", map[string]any{"name": "denied", "parent_id": visible.ID}, "reader"), 403)
	test.expect(test.multipart(fmt.Sprintf("/files?folder_id=%d", visible.ID), "denied.txt", "text/plain", []byte("data"), "reader"), 403)
	readersFile := test.createFile("reader.txt", "reader")
	test.expect(test.json("PATCH", "/files/"+readersFile.ID, map[string]any{"folder_id": visible.ID}, "reader"), 403)
	if _, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).Update(context.Background(), oro.Map{"FolderID": hidden.ID}); err != nil {
		t.Fatal(err)
	}
	assertFolderFileIDs(t, test, "owner", "")
	for _, method := range []string{"GET", "DELETE"} {
		test.expect(test.request(method, "/files/"+file.ID, nil, "", "owner"), 404)
	}
	test.expect(test.request("GET", "/files/"+file.ID+"/download", nil, "", "owner"), 404)
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": 0}, "owner"), 404)
	if _, err := test.db.Use[model.UploadedFile]().Where("ID", readersFile.ID).Update(context.Background(), oro.Map{"FolderID": visible.ID}); err != nil {
		t.Fatal(err)
	}
	w := test.request("GET", "/files/"+readersFile.ID, nil, "", "reader")
	test.expect(w, 200)
	var shown struct{ Writable *bool }
	if err := json.Unmarshal(w.Body.Bytes(), &shown); err != nil || shown.Writable == nil || *shown.Writable {
		t.Fatalf("file write hint ignored source directory write scope: %s (%v)", w.Body, err)
	}
	test.expect(test.json("PATCH", "/files/"+readersFile.ID, map[string]any{"name": "denied.txt"}, "reader"), 403)
	test.expect(test.request("DELETE", "/files/"+readersFile.ID, nil, "", "reader"), 403)
}

func TestFileFolderDepartmentTreeScope(t *testing.T) {
	test := newFileTest(t, nil)
	dept := createFileTestRow(t, test.db, &model.Department{Name: "Parent"}).ID
	child := createFileTestRow(t, test.db, &model.Department{ParentID: dept, Name: "Child"}).ID
	outside := createFileTestRow(t, test.db, &model.Department{Name: "Outside"}).ID
	owner := test.actor("owner", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeDepartmentTree, Write: aula.ScopeDepartment})
	writable := createFileTestRow(t, test.db, &model.FileFolder{Name: "Writable", OwnerID: owner + 100, DepartmentID: dept})
	readOnly := createFileTestRow(t, test.db, &model.FileFolder{ParentID: writable.ID, Name: "Read only", OwnerID: owner, DepartmentID: child})
	hidden := createFileTestRow(t, test.db, &model.FileFolder{Name: "Outside", OwnerID: owner, DepartmentID: outside})
	page := test.folders(writable.ID, "owner")
	if len(page.Data) != 1 || page.Data[0].ID != readOnly.ID || !*page.Extra.CanUpload || !*page.Extra.CanMoveIn {
		t.Fatalf("department write scope = %+v", page)
	}
	page = test.folders(readOnly.ID, "owner")
	if len(page.Extra.Breadcrumbs) != 2 || *page.Extra.CanCreate || *page.Extra.CanUpload || *page.Extra.CanMoveIn {
		t.Fatalf("department-tree read intersected with department write = %+v", page)
	}
	test.expect(test.request("GET", fmt.Sprintf("/file-folders?parent_id=%d", hidden.ID), nil, "", "owner"), 404)
	file := test.createFile("root.txt", "owner")
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": readOnly.ID}, "owner"), 403)
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": writable.ID}, "owner"), 200)
}

func TestFileFolderMovePreservesFileIdentityAndReferences(t *testing.T) {
	test := newFileTest(t, nil)
	permissions := append(slices.Clone(fileActions), workOrderResource+".show", workOrderResource+".edit")
	owner := test.actor("owner", 0, permissions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}, service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("editor", 0, []string{"system.file.list", "system.file.show", "system.file.edit", "system.file.download"}, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeAll})
	folder := test.createFolder(0, "Destination", "owner")
	w := test.multipart(fmt.Sprintf("/files?folder_id=%d", folder.ID), "inside.txt", "text/plain", []byte("folder bytes"), "owner")
	test.expect(w, 201)
	inside := readFileData[contract.File](t, w)
	if inside.FolderID != folder.ID {
		t.Fatalf("upload ignored actual folder_id: %+v", inside)
	}
	file := test.createFile("shared.txt", "owner")
	parent := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	test.expect(test.request("PUT", parent+"/"+file.ID, nil, "", "owner"), 200)
	before, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
	if err != nil || before == nil {
		t.Fatalf("before move: %+v, %v", before, err)
	}
	references, err := test.db.Use[model.FileReference]().Where("FileID", file.ID).Get(context.Background())
	if err != nil || len(references) != 1 {
		t.Fatalf("before references: %+v, %v", references, err)
	}
	w = test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": folder.ID, "name": "renamed.txt", "id": "replace", "path": "replace", "storage": "public", "owner_id": "999", "department_id": 999}, "editor")
	test.expect(w, 200)
	moved := readFileData[contract.File](t, w)
	if moved.ID != file.ID || moved.Name != "renamed.txt" || moved.FolderID != folder.ID {
		t.Fatalf("move response = %+v", moved)
	}
	after, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
	want := *before
	want.Name, want.FolderID = "renamed.txt", folder.ID
	if err != nil || after == nil || *after != want {
		t.Fatalf("move changed metadata beyond name/folder: %+v, want %+v (%v)", after, want, err)
	}
	afterReferences, err := test.db.Use[model.FileReference]().Where("FileID", file.ID).Get(context.Background())
	if err != nil || !reflect.DeepEqual(references, afterReferences) {
		t.Fatalf("move rewrote attachments: %+v, want %+v (%v)", afterReferences, references, err)
	}
	bytes, err := os.ReadFile(filepath.Join(test.root, "storage", "system-private-files", "private", filepath.FromSlash(before.Path)))
	if err != nil || string(bytes) != "private content" {
		t.Fatalf("move touched file bytes/path: %q, %v", bytes, err)
	}
	for _, path := range []string{"/files/" + file.ID + "/download", parent + "/" + file.ID + "/download"} {
		w := test.request("GET", path, nil, "", "owner")
		test.expect(w, 200)
		if w.Body.String() != "private content" {
			t.Fatalf("move broke download: %s", w.Body)
		}
	}
	assertFolderFileIDs(t, test, "owner", "folder_id=0")
	assertFolderFileIDs(t, test, "owner", fmt.Sprintf("folder_id=%d", folder.ID), file.ID, inside.ID)
	test.expect(test.multipart(fmt.Sprintf("/files?folder_id=%d", folder.ID), "no-create.txt", "text/plain", []byte("data"), "editor"), 403)
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"name": "name-only.txt"}, "editor"), 200)
	w = test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": 0}, "editor")
	test.expect(w, 200)
	if root := readFileData[contract.File](t, w); root.FolderID != 0 || root.Name != "name-only.txt" {
		t.Fatalf("move-only back to root = %+v", root)
	}
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"folder_id": 0}, "editor"), 200)
}

func TestFileFolderHiddenLibraryLinksAndExclusiveAttachments(t *testing.T) {
	test := newFileTest(t, nil)
	permissions := append(slices.Clone(fileActions), workOrderResource+".show", workOrderResource+".edit")
	owner := test.actor("owner", 0, permissions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}, service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("peer", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("parent-reader", 0, []string{workOrderResource + ".show"}, service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeAll, Write: aula.ScopeNone})
	hidden := test.createFolder(0, "Hidden", "peer")
	child := createFileTestRow(t, test.db, &model.FileFolder{ParentID: hidden.ID, OwnerID: owner, Name: "Blocked descendant"})
	parent := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	second := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	library := test.createFile("shared.txt", "owner")
	test.expect(test.request("PUT", parent+"/"+library.ID, nil, "", "owner"), 200)
	if _, err := test.db.Use[model.UploadedFile]().Where("ID", library.ID).Update(context.Background(), oro.Map{"FolderID": child.ID}); err != nil {
		t.Fatal(err)
	}
	w := test.multipart(fmt.Sprintf("%s?folder_id=%d", parent, child.ID), "exclusive.txt", "text/plain", []byte("exclusive bytes"), "owner")
	test.expect(w, 201)
	exclusive := readFileData[contract.FileAttachment](t, w)
	if exclusive.Kind != "exclusive" || exclusive.FolderID != 0 {
		t.Fatalf("exclusive upload gained a library folder association: %+v", exclusive)
	}
	for _, token := range []string{"owner", "parent-reader"} {
		w := test.request("GET", parent, nil, "", token)
		test.expect(w, 200)
		if items := readFileData[[]contract.FileAttachment](t, w); len(items) != 1 || items[0].ID != exclusive.ID {
			t.Fatalf("%s saw hidden library links or lost exclusive access: %s", token, w.Body)
		}
		w = test.request("GET", parent+"/"+exclusive.ID+"/download", nil, "", token)
		test.expect(w, 200)
		if w.Body.String() != "exclusive bytes" {
			t.Fatalf("parent-only exclusive download changed: %s", w.Body)
		}
	}
	assertFolderFileIDs(t, test, "owner", "")
	for _, file := range []string{library.ID, exclusive.ID} {
		test.expect(test.request("GET", "/files/"+file, nil, "", "owner"), 404)
		test.expect(test.request("GET", "/files/"+file+"/download", nil, "", "owner"), 404)
		test.expect(test.json("PATCH", "/files/"+file, map[string]any{"folder_id": 0}, "owner"), 404)
		test.expect(test.request("PUT", second+"/"+file, nil, "", "owner"), 404)
	}
	test.expect(test.request("GET", parent+"/"+library.ID+"/download", nil, "", "owner"), 404)
	count, err := test.db.Use[model.FileReference]().Where("FileID", library.ID).Count(context.Background())
	if err != nil || count != 1 {
		t.Fatalf("hidden link was destructively removed: %d, %v", count, err)
	}
}

func TestFileFolderMutationRejectsChangedAssociationAtWrite(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("owner", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("peer", 0, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	hidden := test.createFolder(0, "Hidden", "peer")
	destination := test.createFolder(0, "Destination", "owner")
	file := test.createFile("unchanged.txt", "owner")
	injected := false
	t.Cleanup(test.db.On(oro.BeforeUpdate, func(ctx context.Context, event *oro.Event) error {
		if _, updates := event.Values["FolderID"]; event.ModelName != "UploadedFile" || !updates {
			return nil
		}
		injected = true
		_, err := event.DB.Use[model.UploadedFile]().Where("ID", file.ID).SkipEvents().Update(ctx, oro.Map{"FolderID": hidden.ID})
		return err
	}))
	test.expect(test.json("PATCH", "/files/"+file.ID, map[string]any{"name": "changed.txt", "folder_id": destination.ID}, "owner"), 404)
	row, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
	if err != nil || !injected || row == nil || row.FolderID != hidden.ID || row.Name != file.Name {
		t.Fatalf("move ignored concurrent source association change: %+v, %v", row, err)
	}
}
