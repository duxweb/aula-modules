package admin_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
)

func realPrivateWebM(t *testing.T) fileMediaSample {
	t.Helper()
	// https://github.com/mathiasbynens/small/blob/master/webm.webm
	data, err := base64.StdEncoding.DecodeString("GkXfo0AgQoaBAUL3gQFC8oEEQvOBCEKCQAR3ZWJtQoeBAkKFgQIYU4BnQI0VSalmQCgq17FAAw9CQE2AQAZ3aGFtbXlXQUAGd2hhbW15RIlACECPQAAAAAAAFlSua0AxrkAu14EBY8WBAZyBACK1nEADdW5khkAFVl9WUDglhohAA1ZQOIOBAeBABrCBCLqBCB9DtnVAIueBAKNAHIEAAIAwAQCdASoIAAgAAUAmJaQAA3AA/vz0AAA=")
	if err != nil {
		t.Fatal(err)
	}
	return fileMediaSample{"real.webm", "video/webm", "video", data, false}
}

func TestProtectedFileMediaRealWebMAndOrigins(t *testing.T) {
	test := newFileTest(t, nil)
	permissions := append(slices.Clone(fileActions), workOrderResource+".show", workOrderResource+".edit")
	fileScope := service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}
	parentScope := service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}
	owner := test.actor("owner", 0, permissions, fileScope, parentScope)
	test.actor("other", 0, permissions, fileScope, parentScope)
	test.actor("parent-reader", 0, []string{workOrderResource + ".show"}, service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeAll, Write: aula.ScopeNone})
	parent := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	sample := realPrivateWebM(t)
	w := test.multipart("/files", sample.name, "text/html", sample.data, "owner")
	test.expect(w, 201)
	library := readFileData[fileMediaView](t, w)
	checkFileMediaMetadata(t, library, sample)
	w = test.multipart(parent, sample.name, "application/octet-stream", sample.data, "owner")
	test.expect(w, 201)
	exclusive := readFileData[fileMediaView](t, w)
	checkFileMediaMetadata(t, exclusive, sample)
	w = test.request("PUT", parent+"/"+library.ID, nil, "", "owner")
	test.expect(w, 200)
	checkFileMediaMetadata(t, readFileData[fileMediaView](t, w), sample)
	for _, target := range []struct {
		path         string
		parentStatus int
	}{
		{"/files/" + library.ID + "/download", 403},
		{parent + "/" + exclusive.ID + "/download", 200},
		{parent + "/" + library.ID + "/download", 403},
	} {
		for _, origin := range []string{"https://admin.example.test", "http://localhost:5173", "null", "https://untrusted.example.test"} {
			request := func(token, query string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, "/api/admin"+target.path+query, nil)
				r.Header.Set("Origin", origin)
				if token != "" {
					r.Header.Set("Authorization", "Bearer "+token)
				}
				response := httptest.NewRecorder()
				test.app.Kit().RouteRegistry().Handler().ServeHTTP(response, r)
				return response
			}
			for _, force := range []string{"", "?download=true"} {
				w := request("owner", force)
				disposition := "inline"
				if force != "" {
					disposition = "attachment"
				}
				checkFileMediaDownload(t, w, sample.data, sample.contentType, disposition)
				if policy := w.Header().Get("Content-Security-Policy"); policy != "default-src 'none'; sandbox" {
					t.Fatalf("unsafe response policy for origin %q: %q", origin, policy)
				}
			}
			test.expect(request("", "?token=owner"), 401)
			test.expect(request("other", ""), 404)
			test.expect(request("parent-reader", ""), target.parentStatus)
		}
	}
}

func TestProtectedFileMediaContainerSpoofs(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	parent := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{}))
	webm := realPrivateWebM(t).data
	unknownSize := slices.Clone(webm)
	unknownSize[4] = 0xff
	wrongDocType := bytes.Replace(webm, []byte("webm"), []byte("html"), 1)
	mp3 := fileMediaSamples(t)[7].data
	for _, sample := range []struct {
		name, declared string
		data           []byte
	}{
		{"unknown-size.bin", "video/webm", unknownSize},
		{"wrong-doctype.bin", "video/webm", wrongDocType},
		{"truncated-header.bin", "video/webm", webm[:37]},
		{"zero-size-vint.bin", "video/webm", []byte("\x1a\x45\xdf\xa3\x00webm")},
		{"embedded-doctype.bin", "video/webm", []byte("\x1a\x45\xdf\xa3\x88\x42\x86\x85webm!")},
		{"forged-tag.bin", "audio/mpeg", []byte("ID3\x03\x00\x00\x00\x00\x00\x00<html>not audio</html>")},
		{"invalid-tag-size.bin", "audio/mpeg", append([]byte("ID3\x03\x00\x00\x80\x00\x00\x00"), mp3...)},
		{"truncated-frame.bin", "audio/mpeg", mp3[:len(mp3)-1]},
		{"truncated-wave.bin", "audio/wav", []byte("RIFF\x34\x00\x00\x00WAVEfmt ")},
		{"forged-wave.bin", "audio/wav", []byte("RIFF\x34\x00\x00\x00WAVE<html>not audio</html>")},
	} {
		t.Run(sample.name, func(t *testing.T) {
			for _, target := range []string{"/files", parent} {
				w := test.multipart(target, sample.name, sample.declared, sample.data, "root")
				test.expect(w, 201)
				file := readFileData[fileMediaView](t, w)
				if file.MediaKind != "" || file.Previewable || strings.Contains(w.Body.String(), "media_kind") {
					t.Fatalf("spoofed content was trusted: %s", w.Body)
				}
				checkFileMediaDownload(t, test.request("GET", target+"/"+file.ID+"/download", nil, "", "root"), sample.data, "application/octet-stream", "attachment")
			}
		})
	}
}

func TestProtectedFileMediaReadPrefixBoundary(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	wave := slices.Clone(fileMediaSamples(t)[8].data[:44])
	wave = append(wave, bytes.Repeat([]byte{128}, 96<<10)...)
	binary.LittleEndian.PutUint32(wave[4:8], uint32(len(wave)-8))
	binary.LittleEndian.PutUint32(wave[40:44], uint32(len(wave)-44))
	for _, sample := range []fileMediaSample{
		{"long.wav", "audio/wav", "audio", wave, false},
		{"long.bin", "application/octet-stream", "", bytes.Repeat([]byte("<html>not media</html>"), 6000), false},
	} {
		w := test.multipart("/files", sample.name, "application/octet-stream", sample.data, "root")
		test.expect(w, 201)
		file := readFileData[fileMediaView](t, w)
		checkFileMediaMetadata(t, file, sample)
		disposition := "inline"
		if sample.kind == "" {
			disposition = "attachment"
		}
		checkFileMediaDownload(t, test.request("GET", "/files/"+file.ID+"/download", nil, "", "root"), sample.data, sample.contentType, disposition)
	}
}
