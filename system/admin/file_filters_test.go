package admin_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/storage"
)

type fileFilterPage struct {
	Data []contract.File `json:"data"`
	Meta struct {
		Total int `json:"total"`
	} `json:"meta"`
	Extra struct {
		CanUpload *bool `json:"can_upload"`
	} `json:"extra"`
}

func filterPage(t *testing.T, test *fileTest, token, query string) fileFilterPage {
	t.Helper()
	w := test.request("GET", "/files?"+query, nil, "", token)
	test.expect(w, 200)
	var page fileFilterPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func TestFileFilterScopedPages(t *testing.T) {
	test := newFileTest(t, nil)
	dept := createFileTestRow(t, test.db, &model.Department{Name: "Files"}).ID
	owner := test.actor("owner", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf})
	peer := test.actor("peer", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeDepartment, Write: aula.ScopeSelf})
	var stamp int64
	add := func(id, name, mime string, actor, department uint64, exclusive bool) {
		stamp++
		createFileTestRow(t, test.db, &model.UploadedFile{ID: id, Path: "objects/" + id, Storage: storage.DiskPrivate, Private: true, Completed: true, Exclusive: exclusive,
			UploadedAt: stamp, Name: name, Type: mime, OwnerID: fmt.Sprint(actor), DepartmentID: department})
	}
	add("pdf", "report.pdf", "application/pdf", owner, dept, false)
	add("audio", "report.pdf", "audio/mpeg", owner, dept, false)
	add("svg", "report.svg", "image/svg+xml", owner, dept, false)
	add("csv", "report.csv", "text/csv", owner, dept, false)
	add("notes", "notes.txt", "text/plain", owner, dept, false)
	add("empty", "old-file", "", owner, dept, false)
	add("legacy", "legacy.PdF", "application/octet-stream", owner, dept, false)
	add("blanktype", "sheet.XlSx", "", owner, dept, false)
	add("doubleext", "legacy.pdf.exe", "application/octet-stream", owner, dept, false)
	add("colleague", "report", "application/pdf", peer, dept, false)
	add("outside", "report", "application/pdf", peer, dept+1, false)
	add("exclusive", "report", "application/pdf", owner, dept, true)
	for _, tc := range []struct {
		token, query string
		total        int
		ids          []string
	}{
		{"owner", "", 9, []string{"doubleext", "blanktype", "legacy", "empty", "notes", "csv", "svg", "audio", "pdf"}},
		{"owner", "kind=document&keyword=report&pageSize=1&page=1", 2, []string{"csv"}},
		{"owner", "kind=document&keyword=report&pageSize=1&page=2", 2, []string{"pdf"}},
		{"owner", "kind=document&keyword=report&pageSize=1&page=3", 2, nil},
		{"peer", "kind=document&keyword=report", 3, []string{"colleague", "csv", "pdf"}},
		{"owner", "kind=image", 1, []string{"svg"}},
		{"owner", "kind=other", 2, []string{"doubleext", "empty"}},
		{"owner", "kind=audio", 1, []string{"audio"}},
		{"owner", "kind=video", 0, nil},
		{"owner", "kind=document", 5, []string{"blanktype", "legacy", "notes", "csv", "pdf"}},
		{"owner", "kind=image&keyword=notes", 0, nil},
	} {
		page := filterPage(t, test, tc.token, tc.query)
		var ids []string
		for _, file := range page.Data {
			ids = append(ids, file.ID)
		}
		if page.Meta.Total != tc.total || !slices.Equal(ids, tc.ids) {
			t.Errorf("%s %q: total=%d ids=%v, want %d %v", tc.token, tc.query, page.Meta.Total, ids, tc.total, tc.ids)
		}
	}
	for _, query := range []string{"kind=", "kind=unsupported", "kind=IMAGE", "kind=image&kind=other"} {
		test.expect(test.request("GET", "/files?"+query, nil, "", "owner"), 400)
	}
	test.expect(test.request("GET", "/files/pdf?kind=invalid", nil, "", "owner"), 200)
	test.expect(test.request("GET", "/files/exclusive?kind=document", nil, "", "owner"), 404)
}

func TestFileFilterUploadedFormats(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	want := map[string][]string{}
	for i, tc := range []struct{ mime, kind string }{
		{"application/pdf", "document"}, {"text/plain; charset=utf-8", "document"}, {"application/msword", "document"}, {"application/vnd.ms-excel", "document"},
		{"application/vnd.ms-powerpoint", "document"}, {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document"},
		{"application/vnd.oasis.opendocument.spreadsheet", "document"}, {"application/vnd.ms-excel.sheet.macroEnabled.12", "document"},
		{"image/avif", "image"}, {"application/zip", "other"}, {"application/octet-stream", "other"}, {"application/pdf-fake", "other"},
	} {
		name := fmt.Sprintf("file-%02d.bin", i)
		w := test.multipart("/files", name, tc.mime, []byte("not an inline image"), "root")
		test.expect(w, 201)
		row := readFileData[contract.File](t, w)
		if row.Previewable {
			t.Fatalf("unexpected inline preview for %s", tc.mime)
		}
		if tc.mime == "text/plain; charset=utf-8" && row.Type != "text/plain" {
			t.Fatalf("type = %q, want normalized text/plain", row.Type)
		}
		want[tc.kind] = append(want[tc.kind], row.ID)
	}
	for _, tc := range []struct{ name, kind string }{{"untyped.PdF", "document"}, {"untyped.png", "other"}} {
		w := test.multipart("/files", tc.name, "", []byte("unrecognized content"), "root")
		test.expect(w, 201)
		row := readFileData[contract.File](t, w)
		if row.Type != "application/octet-stream" || row.Previewable {
			t.Fatalf("filename must not change MIME or preview eligibility: %+v", row)
		}
		want[tc.kind] = append(want[tc.kind], row.ID)
	}
	test.expect(test.multipart("/files", "fake.png", "image/png", []byte("not an image"), "root"), 400)
	for kind, ids := range want {
		page := filterPage(t, test, "root", "kind="+kind)
		var got []string
		for _, row := range page.Data {
			got = append(got, row.ID)
		}
		slices.Sort(ids)
		slices.Sort(got)
		if page.Meta.Total != len(ids) || !slices.Equal(got, ids) {
			t.Errorf("%s: total=%d ids=%v, want %v", kind, page.Meta.Total, got, ids)
		}
	}
}

func TestFileFilterEmptyLibraryCanUpload(t *testing.T) {
	test := newFileTest(t, nil)
	for _, tc := range []struct {
		token       string
		permissions []string
		write       aula.DataScope
		want        bool
	}{
		{"writer", fileActions, aula.ScopeSelf, true},
		{"no-write", fileActions, aula.ScopeNone, false},
		{"no-create", []string{"system.file.list"}, aula.ScopeSelf, false},
	} {
		test.actor(tc.token, 0, tc.permissions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: tc.write})
		page := filterPage(t, test, tc.token, "kind=document")
		if len(page.Data) != 0 || page.Meta.Total != 0 || page.Extra.CanUpload == nil || *page.Extra.CanUpload != tc.want {
			t.Errorf("%s: empty list must include extra.can_upload=%t, got %+v", tc.token, tc.want, page)
		}
	}
}
