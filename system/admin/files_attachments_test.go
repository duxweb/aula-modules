package admin_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/service"
)

func attachmentPath(order *fileTestWorkOrder) string {
	return fmt.Sprintf("/file-attachments/%s/%d", workOrderResource, order.ID)
}

func TestWorkOrderAttachments(t *testing.T) {
	test := newFileTest(t, nil)
	ownerPermissions := append(slices.Clone(fileActions), workOrderResource+".show", workOrderResource+".edit")
	fileScope := service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}
	parentScope := service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}
	owner := test.actor("owner", 0, ownerPermissions, fileScope, parentScope)
	other := test.actor("other", 0, ownerPermissions, fileScope, parentScope)
	test.actor("root", 0, []string{"*"})
	test.actor("no-parent-action", 0, fileActions, fileScope, service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeAll, Write: aula.ScopeAll})
	test.actor("parent-reader", 0, []string{workOrderResource + ".show"}, service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeAll, Write: aula.ScopeNone})
	test.actor("file-outside-scope", 0, ownerPermissions, fileScope, service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeAll, Write: aula.ScopeAll})

	first := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	second := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	outside := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: other}))
	test.expect(test.request("GET", first, nil, "", ""), 401)
	test.expect(test.request("GET", first, nil, "", "no-parent-action"), 403)
	test.expect(test.request("GET", outside, nil, "", "owner"), 404)
	test.expect(test.request("GET", strings.Replace(first, workOrderResource, "example.scoped_without_attachments", 1), nil, "", "root"), 404)
	payload := []byte("exclusive attachment")
	test.expect(test.multipart(first, "no-edit.txt", "text/plain", payload, "parent-reader"), 403)
	test.expect(test.multipart(outside, "out.txt", "text/plain", payload, "owner"), 404)
	w := test.multipart(first, "evidence.txt", "text/plain", payload, "owner")
	test.expect(w, 201)
	exclusive := readFileData[contract.FileAttachment](t, w)
	if _, exists := readFileData[map[string]any](t, w)["writable"]; exists {
		t.Fatalf("attachment response must not carry a file-library scope hint: %s", w.Body)
	}
	if exclusive.Kind != "exclusive" || exclusive.Name != "evidence.txt" || exclusive.ID == "" {
		t.Fatalf("exclusive result = %#v", exclusive)
	}
	w = test.request("GET", "/files", nil, "", "root")
	test.expect(w, 200)
	if data := readFileData[[]contract.File](t, w); len(data) != 0 {
		t.Fatalf("exclusive attachment entered the file picker: %v", data)
	}
	test.expect(test.request("GET", "/files/"+exclusive.ID, nil, "", "root"), 404)
	test.expect(test.request("GET", "/files/"+exclusive.ID+"/download", nil, "", "root"), 404)
	test.expect(test.request("DELETE", "/files/"+exclusive.ID, nil, "", "root"), 404)
	test.expect(test.request("GET", "/api/system/files/"+exclusive.ID+"/"+exclusive.Name, nil, "", ""), 404)
	test.expect(test.request("GET", second+"/"+exclusive.ID+"/download", nil, "", "owner"), 404)
	otherResource := strings.Replace(first, workOrderResource, "example.other_attachment_parent", 1)
	test.expect(test.request("GET", otherResource, nil, "", "root"), 200)
	test.expect(test.request("GET", otherResource+"/"+exclusive.ID+"/download", nil, "", "root"), 404)
	w = test.request("GET", first+"/"+exclusive.ID+"/download", nil, "", "parent-reader")
	test.expect(w, 200)
	if w.Body.String() != string(payload) || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("parent-authorized download: headers=%v body=%q", w.Header(), w.Body.String())
	}

	library := test.createFile("shared.txt", "owner")
	filePath := "/files/" + library.ID
	firstLink, secondLink := first+"/"+library.ID, second+"/"+library.ID
	test.expect(test.request("PUT", firstLink, nil, "", "file-outside-scope"), 404)
	test.expect(test.request("PUT", second+"/"+exclusive.ID, nil, "", "root"), 404)
	for _, target := range []string{firstLink, firstLink, secondLink} {
		w = test.request("PUT", target, nil, "", "owner")
		test.expect(w, 200)
		if attached := readFileData[contract.FileAttachment](t, w); attached.Kind != "library" || attached.ID != library.ID {
			t.Fatalf("reused response = %#v", attached)
		}
	}
	w = test.request("GET", first, nil, "", "owner")
	test.expect(w, 200)
	if items := readFileData[[]contract.FileAttachment](t, w); len(items) != 2 {
		t.Fatalf("duplicate or missing reference: %#v", items)
	}
	for _, bearer := range []string{"parent-reader", "file-outside-scope"} {
		w = test.request("GET", first, nil, "", bearer)
		test.expect(w, 200)
		if items := readFileData[[]contract.FileAttachment](t, w); len(items) != 1 || items[0].ID != exclusive.ID {
			t.Fatalf("exclusive and library visibility are not separated: %#v", items)
		}
	}
	test.expect(test.request("GET", firstLink+"/download", nil, "", "parent-reader"), 403)
	test.expect(test.request("GET", firstLink+"/download", nil, "", "file-outside-scope"), 404)
	test.expect(test.request("GET", firstLink+"/download", nil, "", "owner"), 200)
	test.expect(test.request("DELETE", filePath, nil, "", "owner"), 409)
	test.expect(test.request("DELETE", firstLink, nil, "", "owner"), 200)
	test.expect(test.request("DELETE", filePath, nil, "", "owner"), 409)
	test.expect(test.request("DELETE", secondLink, nil, "", "owner"), 200)
	test.expect(test.request("DELETE", filePath, nil, "", "owner"), 200)
	test.expect(test.request("PUT", firstLink, nil, "", "owner"), 404)
	test.expect(test.request("DELETE", first+"/"+exclusive.ID, nil, "", "owner"), 200)
	test.expect(test.request("GET", first+"/"+exclusive.ID+"/download", nil, "", "owner"), 404)
}

func TestFileArchiveAndAttachmentLinkAreMutuallyExclusive(t *testing.T) {
	test := newFileTest(t, nil)
	owner := test.actor("root", 0, []string{"*"})
	parentPath := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	for n := 0; n < 5; n++ {
		file := test.createFile("concurrent.txt", "root")
		start := make(chan struct{})
		link, archive := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
		go func() {
			<-start
			link <- test.request(http.MethodPut, parentPath+"/"+file.ID, nil, "", "root")
		}()
		go func() {
			<-start
			archive <- test.request(http.MethodDelete, "/files/"+file.ID, nil, "", "root")
		}()
		close(start)
		linked, retired := <-link, <-archive
		if linked.Code == 200 && retired.Code == 409 || linked.Code == 404 && retired.Code == 200 {
			continue
		}
		t.Fatalf("link/archive did not serialize: link %d %s; archive %d %s", linked.Code, linked.Body, retired.Code, retired.Body)
	}
}
