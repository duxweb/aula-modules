package admin_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/openapi"
	"github.com/duxweb/runa/storage"
)

func TestFileKindsScopedPages(t *testing.T) {
	test := newFileTest(t, nil)
	dept := createFileTestRow(t, test.db, &model.Department{Name: "Files"}).ID
	owner := test.actor("owner", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	peer := test.actor("peer", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeDepartment, Write: aula.ScopeSelf})
	outside := test.actor("outside", dept+1, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	test.actor("no-actions", dept, nil, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeAll})
	test.actor("no-scope", dept, fileActions)
	folder := test.createFolder(0, "Chosen", "owner")
	child := test.createFolder(folder.ID, "Child", "owner")
	sibling := test.createFolder(0, "Sibling", "owner")
	hidden := test.createFolder(0, "Hidden", "outside")
	var stamp int64
	add := func(id, name, mime string, folderID, actor, department uint64, change ...func(*model.UploadedFile)) {
		stamp++
		row := &model.UploadedFile{ID: id, Path: "objects/" + id, Name: name, Type: mime, FolderID: folderID, OwnerID: fmt.Sprint(actor), DepartmentID: department,
			Storage: storage.DiskPrivate, Private: true, Completed: true, UploadedAt: stamp}
		for _, mutate := range change {
			mutate(row)
		}
		createFileTestRow(t, test.db, row)
	}
	add("root-image", "report.svg", "image/svg+xml", 0, owner, dept)
	add("root-document", "report.pdf", "application/pdf", 0, owner, dept)
	add("chosen-image", "report.svg", "image/svg+xml", folder.ID, owner, dept)
	add("chosen-document", "report.pdf", "application/pdf", folder.ID, owner, dept)
	add("chosen-legacy", "report.PdF", "application/octet-stream", folder.ID, owner, dept)
	add("chosen-blanktype", "report.XLSX", "", folder.ID, owner, dept)
	add("chosen-other", "report.pdf.exe", "application/octet-stream", folder.ID, owner, dept)
	add("chosen-video", "report.mp4", "video/mp4", folder.ID, owner, dept)
	add("chosen-audio", "report.mp3", "audio/mpeg", folder.ID, owner, dept)
	add("chosen-notes", "notes.txt", "text/plain", folder.ID, owner, dept)
	add("child-document", "report.txt", "text/plain", child.ID, owner, dept)
	add("sibling-image", "report.png", "image/png", sibling.ID, owner, dept)
	add("peer-document", "report.doc", "application/msword", folder.ID, peer, dept)
	add("peer-image", "report.png", "image/png", folder.ID, peer, dept)
	for _, tc := range []struct{ kind, mime string }{{"image", "image/png"}, {"document", "application/pdf"}} {
		add("outside-"+tc.kind, "report", tc.mime, folder.ID, outside, dept+1)
		add("hidden-"+tc.kind, "report", tc.mime, hidden.ID, owner, dept)
		for _, excluded := range []struct {
			name   string
			change func(*model.UploadedFile)
		}{
			{"exclusive", func(row *model.UploadedFile) { row.Exclusive = true }},
			{"incomplete", func(row *model.UploadedFile) { row.Completed = false }},
			{"retired", func(row *model.UploadedFile) { row.Retired = true }},
			{"public", func(row *model.UploadedFile) { row.Private = false }},
			{"storage", func(row *model.UploadedFile) { row.Storage = storage.DiskPublic }},
		} {
			add(excluded.name+"-"+tc.kind, "report", tc.mime, folder.ID, owner, dept, excluded.change)
		}
	}
	chosen := fmt.Sprintf("folder_id=%d&", folder.ID)
	for _, tc := range []struct {
		token, query string
		total        int
		ids          []string
	}{
		{"owner", "kinds=image,document", 9, []string{"sibling-image", "child-document", "chosen-notes", "chosen-blanktype", "chosen-legacy", "chosen-document", "chosen-image", "root-document", "root-image"}},
		{"owner", "kinds=image,document&keyword=report&pageSize=3&page=1", 8, []string{"sibling-image", "child-document", "chosen-blanktype"}},
		{"owner", "kinds=image,document&keyword=report&pageSize=3&page=2", 8, []string{"chosen-legacy", "chosen-document", "chosen-image"}},
		{"owner", "kinds=image,document&keyword=report&pageSize=3&page=3", 8, []string{"root-document", "root-image"}},
		{"owner", "kinds=image,document&keyword=report&pageSize=3&page=4", 8, nil},
		{"owner", chosen + "kinds=image,document&keyword=report&pageSize=2&page=1", 4, []string{"chosen-blanktype", "chosen-legacy"}},
		{"owner", chosen + "kinds=image,document&keyword=report&pageSize=2&page=2", 4, []string{"chosen-document", "chosen-image"}},
		{"owner", chosen + "kinds=image,document&keyword=report&pageSize=2&page=3", 4, nil},
		{"owner", chosen + "kinds=image,document&kind=document&keyword=report", 3, []string{"chosen-blanktype", "chosen-legacy", "chosen-document"}},
		{"owner", chosen + "kinds=document,image&kind=image&keyword=report", 1, []string{"chosen-image"}},
		{"owner", chosen + "kinds=image,document&kind=audio", 0, nil},
		{"owner", chosen + "kinds=image,document&keyword=absent", 0, nil},
		{"owner", "folder_id=0&kinds=image,document", 2, []string{"root-document", "root-image"}},
		{"owner", fmt.Sprintf("folder_id=%d&kinds=image,document", child.ID), 1, []string{"child-document"}},
		{"owner", chosen + "kinds=video,audio,other&keyword=report", 3, []string{"chosen-audio", "chosen-video", "chosen-other"}},
		{"peer", chosen + "kinds=image,document&keyword=report", 6, []string{"peer-image", "peer-document", "chosen-blanktype", "chosen-legacy", "chosen-document", "chosen-image"}},
		{"no-scope", "kinds=image,document", 0, nil},
	} {
		t.Run(tc.token+"/"+tc.query, func(t *testing.T) {
			page := filterPage(t, test, tc.token, tc.query)
			var ids []string
			for _, file := range page.Data {
				ids = append(ids, file.ID)
			}
			if page.Meta.Total != tc.total || !slices.Equal(ids, tc.ids) {
				t.Errorf("total=%d ids=%v, want %d %v", page.Meta.Total, ids, tc.total, tc.ids)
			}
			if tc.token == "owner" && (page.Extra.CanUpload == nil || !*page.Extra.CanUpload) {
				t.Errorf("a display filter changed upload permission: %+v", page.Extra)
			}
		})
	}
	for _, kind := range []string{"image", "document", "video", "audio", "other"} {
		old := filterPage(t, test, "owner", "kind="+kind)
		current := filterPage(t, test, "owner", "kinds="+kind)
		if old.Meta.Total != current.Meta.Total || !slices.Equal(old.Data, current.Data) {
			t.Errorf("kinds=%s differs from kind: old=%+v new=%+v", kind, old, current)
		}
	}
	old := filterPage(t, test, "owner", "")
	all := filterPage(t, test, "owner", "kinds=image,document,video,audio,other")
	if old.Meta.Total != 12 || old.Meta.Total != all.Meta.Total || !slices.Equal(old.Data, all.Data) {
		t.Errorf("all kinds differ from the unfiltered library: old=%+v new=%+v", old, all)
	}
	test.expect(test.request("GET", "/files?kinds=image,document", nil, "", ""), 401)
	test.expect(test.request("GET", "/files?kinds=image,document", nil, "", "no-actions"), 403)
	test.expect(test.request("GET", fmt.Sprintf("/files?folder_id=%d&kinds=image,document", hidden.ID), nil, "", "owner"), 404)
	test.expect(test.request("GET", "/files/chosen-audio?kinds=image,document", nil, "", "owner"), 200)
	test.expect(test.request("GET", "/files/chosen-audio?kinds=invalid&kinds=", nil, "", "owner"), 200)
	test.expect(test.request("GET", "/files/exclusive-image?kinds=image,document", nil, "", "owner"), 404)
}

func TestFileKindsQueryValidation(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	for _, query := range []string{
		"kinds", "kinds=", "kinds=unknown", "kinds=all", "kinds=IMAGE", "kinds=image,document,unknown",
		"kinds=,image", "kinds=image,", "kinds=image,,document", "kinds=image,image", "kinds=image,document,image",
		"kinds=image&kinds=document", "kinds=image&kinds=image", "kinds=image,document&kinds=image,document", "kinds=image&kinds=",
		"kinds=%20image", "kinds=image,%20document", "kinds=document%20", "kinds=image%09",
		"kind=&kinds=image,document", "kind=invalid&kinds=image,document", "kind=image&kind=image&kinds=image,document", "kind=image,document&kinds=image,document",
	} {
		t.Run(query, func(t *testing.T) {
			w := test.request("GET", "/files?"+query, nil, "", "root")
			if w.Code != 400 {
				t.Fatalf("response=%d %s, want 400", w.Code, w.Body)
			}
			name := "kinds"
			if strings.HasPrefix(query, "kind=") {
				name = "kind"
			}
			if !strings.Contains(w.Body.String(), name) {
				t.Errorf("validation error does not identify %s: %s", name, w.Body)
			}
		})
	}
}

func TestFileKindsMalformedQuery(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	for _, query := range []string{"kinds=image;document", "kinds=image&kinds=document;audio", "kinds=%zz", "kinds=image&kinds=%zz"} {
		t.Run(query, func(t *testing.T) {
			w := test.request("GET", "/files?"+query, nil, "", "root")
			if w.Code != 400 {
				t.Fatalf("malformed query was silently dropped: response=%d %s, want 400", w.Code, w.Body)
			}
		})
	}
}

func TestFileKindsOpenAPISchema(t *testing.T) {
	test := newFileTest(t, nil)
	doc := openapi.Generate(openapi.Config{Name: "admin"}, test.app.Kit().RouteRegistry().Routes())
	list, ok := doc.Paths["/api/admin/files"]["get"]
	if !ok {
		t.Fatal("missing file list OpenAPI operation")
	}
	for _, name := range []string{"kind", "kinds", "folder_id", "page", "pageSize"} {
		var found []openapi.Parameter
		for _, parameter := range list.Parameters {
			if parameter.Name == name {
				found = append(found, parameter)
			}
		}
		if len(found) != 1 {
			t.Errorf("expected one %s parameter, got %+v", name, found)
			continue
		}
		parameter := found[0]
		if parameter.In != "query" || parameter.Required || parameter.Schema == nil {
			t.Errorf("expected optional %s query parameter, got %+v", name, parameter)
			continue
		}
		if name == "kind" || name == "kinds" {
			if parameter.Schema.Type != "string" || parameter.Schema.Items != nil {
				t.Errorf("%s must be a single string, got %+v", name, parameter.Schema)
			}
		}
		if name == "kinds" {
			for _, detail := range []string{"image", "document", "video", "audio", "other", "single", "comma-separated", "OR", "AND", "rejected"} {
				if !strings.Contains(parameter.Description, detail) {
					t.Errorf("kinds description must document %q: %s", detail, parameter.Description)
				}
			}
		}
	}
	show, ok := doc.Paths["/api/admin/files/{id}"]["get"]
	if !ok {
		t.Fatal("missing file show OpenAPI operation")
	}
	for _, parameter := range show.Parameters {
		if parameter.Name == "kinds" {
			t.Error("kinds is a list-only query parameter")
		}
	}
}
