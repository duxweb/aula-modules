package admin_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
)

type fileMediaView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Previewable bool   `json:"previewable"`
	MediaKind   string `json:"media_kind"`
	Kind        string `json:"kind"`
}

type fileMediaSample struct {
	name, contentType, kind string
	data                    []byte
	previewable             bool
}

func fileMediaSamples(t *testing.T) []fileMediaSample {
	t.Helper()
	decode := func(value string) []byte {
		t.Helper()
		data, err := hex.DecodeString(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var samples []fileMediaSample
	for _, format := range []string{"png", "jpeg", "gif"} {
		var data bytes.Buffer
		img := image.NewGray(image.Rect(0, 0, 1, 1))
		var err error
		switch format {
		case "png":
			err = png.Encode(&data, img)
		case "jpeg":
			err = jpeg.Encode(&data, img, nil)
		case "gif":
			err = gif.Encode(&data, img, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		samples = append(samples, fileMediaSample{"image." + format, "image/" + format, "image", data.Bytes(), true})
	}
	webp, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEAAUAmJaQAA3AA/vuUAAA=")
	if err != nil {
		t.Fatal(err)
	}
	rawMP3 := make([]byte, 834)
	copy(rawMP3, decode("fffb9064"))
	copy(rawMP3[417:], decode("fffb9064"))
	taggedMP3 := append(decode("49443303000000000000"), rawMP3...)
	return append(samples,
		fileMediaSample{"image.webp", "image/webp", "image", webp, true},
		fileMediaSample{"video.mp4", "video/mp4", "video", decode("000000186674797069736f6d0000020069736f6d6d703432"), false},
		fileMediaSample{"video.webm", "video/webm", "video", decode("1a45dfa39f4286810142f7810142f2810442f381084282847765626d4287810242858102"), false},
		fileMediaSample{"tagged.mp3", "audio/mpeg", "audio", taggedMP3, false},
		fileMediaSample{"raw.mp3", "audio/mpeg", "audio", rawMP3, false},
		fileMediaSample{"audio.wav", "audio/wav", "audio", append(decode("524946463400000057415645666d74201000000001000100401f0000401f0000010008006461746110000000"), bytes.Repeat([]byte{128}, 16)...), false},
	)
}

func checkFileMediaDownload(t *testing.T, w *httptest.ResponseRecorder, data []byte, contentType, disposition string) {
	t.Helper()
	header := w.Header()
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data) || header.Get("Content-Type") != contentType ||
		!strings.HasPrefix(header.Get("Content-Disposition"), disposition) ||
		!strings.Contains(header.Get("Cache-Control"), "no-store") || header.Get("X-Content-Type-Options") != "nosniff" ||
		header.Get("Content-Length") != strconv.Itoa(len(data)) || !strings.Contains(header.Get("Vary"), "Authorization") {
		t.Fatalf("download status=%d headers=%v bytes=%d, want %s %s bytes=%d", w.Code, header, w.Body.Len(), contentType, disposition, len(data))
	}
}

func checkFileMediaMetadata(t *testing.T, got fileMediaView, sample fileMediaSample) {
	t.Helper()
	if got.ID == "" || got.Type != sample.contentType || got.MediaKind != sample.kind || got.Previewable != sample.previewable {
		t.Fatalf("%s metadata = %#v, want type=%s kind=%s previewable=%t", sample.name, got, sample.contentType, sample.kind, sample.previewable)
	}
}

func TestProtectedFileMediaLibrary(t *testing.T) {
	test := newFileTest(t, nil)
	scope := service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}
	test.actor("owner", 0, fileActions, scope)
	test.actor("other", 0, fileActions, scope)
	test.actor("no-download", 0, []string{"system.file.show"}, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeNone})
	for _, sample := range fileMediaSamples(t) {
		w := test.multipart("/files", sample.name, "application/octet-stream", sample.data, "owner")
		test.expect(w, 201)
		file := readFileData[fileMediaView](t, w)
		checkFileMediaMetadata(t, file, sample)
		if strings.Contains(w.Body.String(), "aula-media") {
			t.Fatalf("internal MIME provenance leaked: %s", w.Body)
		}
		target := "/files/" + file.ID
		w = test.request("GET", target, nil, "", "owner")
		test.expect(w, 200)
		var shown fileMediaView
		if err := json.Unmarshal(w.Body.Bytes(), &shown); err != nil {
			t.Fatal(err)
		}
		checkFileMediaMetadata(t, shown, sample)
		w = test.request("GET", "/files?keyword="+sample.name, nil, "", "owner")
		test.expect(w, 200)
		listed := readFileData[[]fileMediaView](t, w)
		if len(listed) != 1 {
			t.Fatalf("list = %s", w.Body)
		}
		checkFileMediaMetadata(t, listed[0], sample)
		checkFileMediaDownload(t, test.request("GET", target+"/download", nil, "", "owner"), sample.data, sample.contentType, "inline")
		for _, query := range []string{"1", "true"} {
			checkFileMediaDownload(t, test.request("GET", target+"/download?download="+query, nil, "", "owner"), sample.data, sample.contentType, "attachment")
		}
		for _, auth := range []struct {
			token  string
			status int
		}{{"", 401}, {"expired", 401}, {"other", 404}, {"no-download", 403}} {
			test.expect(test.request("GET", target+"/download", nil, "", auth.token), auth.status)
		}
		test.expect(test.request("GET", target+"/download?token=owner", nil, "", ""), 401)
		test.expect(test.request("GET", "/api/system/files/"+file.ID+"/"+file.Name, nil, "", ""), 404)
		w = test.json("PATCH", target, map[string]string{"name": "renamed.bin"}, "owner")
		test.expect(w, 200)
		checkFileMediaMetadata(t, readFileData[fileMediaView](t, w), sample)
	}
	video := fileMediaSamples(t)[4]
	w := test.multipart("/files", "misleading.txt", "text/html", video.data, "owner")
	test.expect(w, 201)
	checkFileMediaMetadata(t, readFileData[fileMediaView](t, w), video)
}

func TestProtectedFileMediaAttachments(t *testing.T) {
	test := newFileTest(t, nil)
	permissions := append(slices.Clone(fileActions), workOrderResource+".show", workOrderResource+".edit")
	fileScope := service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}
	parentScope := service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeSelf, Write: aula.ScopeSelf}
	owner := test.actor("owner", 0, permissions, fileScope, parentScope)
	test.actor("other", 0, permissions, fileScope, parentScope)
	test.actor("parent-reader", 0, []string{workOrderResource + ".show"}, service.RoleDataScope{Resource: workOrderResource, Read: aula.ScopeAll, Write: aula.ScopeNone})
	parent := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	otherParent := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
	samples := fileMediaSamples(t)
	for _, sample := range []fileMediaSample{samples[5], samples[6]} {
		w := test.multipart(parent, sample.name, "application/octet-stream", sample.data, "owner")
		test.expect(w, 201)
		file := readFileData[fileMediaView](t, w)
		checkFileMediaMetadata(t, file, sample)
		if file.Kind != "exclusive" {
			t.Fatalf("attachment kind = %q", file.Kind)
		}
		checkFileMediaDownload(t, test.request("GET", parent+"/"+file.ID+"/download", nil, "", "parent-reader"), sample.data, sample.contentType, "inline")
		checkFileMediaDownload(t, test.request("GET", parent+"/"+file.ID+"/download?download=1", nil, "", "owner"), sample.data, sample.contentType, "attachment")
		test.expect(test.request("GET", parent+"/"+file.ID+"/download", nil, "", ""), 401)
		test.expect(test.request("GET", parent+"/"+file.ID+"/download", nil, "", "other"), 404)
		test.expect(test.request("GET", otherParent+"/"+file.ID+"/download", nil, "", "owner"), 404)
		test.expect(test.request("GET", "/files/"+file.ID+"/download", nil, "", "owner"), 404)
		test.expect(test.request("GET", "/api/system/files/"+file.ID+"/"+file.Name, nil, "", ""), 404)
	}
	librarySample := samples[8]
	w := test.multipart("/files", librarySample.name, "application/octet-stream", librarySample.data, "owner")
	test.expect(w, 201)
	library := readFileData[fileMediaView](t, w)
	link := parent + "/" + library.ID
	w = test.request("PUT", link, nil, "", "owner")
	test.expect(w, 200)
	linked := readFileData[fileMediaView](t, w)
	checkFileMediaMetadata(t, linked, librarySample)
	if linked.Kind != "library" {
		t.Fatalf("linked attachment kind = %q", linked.Kind)
	}
	checkFileMediaDownload(t, test.request("GET", link+"/download", nil, "", "owner"), librarySample.data, librarySample.contentType, "inline")
	test.expect(test.request("GET", link+"/download", nil, "", "parent-reader"), 403)
	test.expect(test.request("GET", link+"/download", nil, "", "other"), 404)
	test.expect(test.request("GET", link+"/download", nil, "", ""), 401)
	if err := os.Rename(filepath.Join(test.root, "storage", "system-private-files"), filepath.Join(test.root, "offline-private-files")); err != nil {
		t.Fatal(err)
	}
	w = test.request("GET", parent, nil, "", "owner")
	test.expect(w, 200)
	attachments := readFileData[[]fileMediaView](t, w)
	if len(attachments) != 3 || attachments[0].MediaKind != "audio" {
		t.Fatalf("attachment metadata requires file reads or lost media kind: %s", w.Body)
	}
	w = test.request("GET", "/files", nil, "", "owner")
	test.expect(w, 200)
	if files := readFileData[[]fileMediaView](t, w); len(files) != 1 || files[0].ID != library.ID || files[0].MediaKind != "audio" {
		t.Fatalf("library metadata requires file reads or includes exclusive files: %s", w.Body)
	}
}

func TestProtectedFileMediaUntrustedAndUnsupported(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	webm := fileMediaSamples(t)[5].data
	matroska := bytes.Replace(webm, []byte("\x84webm"), []byte("\x88matroska"), 1)
	matroska[4] += 4
	for _, sample := range []struct {
		name, declared string
		data           []byte
	}{
		{"fake.mp4", "video/mp4", []byte("<!DOCTYPE html><script>alert(1)</script>")},
		{"forged.bin", "video/mp4; aula-media=1", []byte("<html>not media</html>")},
		{"fake.mp3", "audio/mpeg", []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"><script/></svg>")},
		{"vector.bin", "image/svg+xml", []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>")},
		{"unknown.bin", "video/x-unknown", []byte("not a supported container")},
		{"avi.bin", "video/mp4", []byte("RIFF\x10\x00\x00\x00AVI LISTunsupported")},
		{"matroska.webm", "video/webm", matroska},
		{"truncated.webm", "video/webm", webm[:8]},
		{"report.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", []byte("PK\x03\x04office document")},
	} {
		w := test.multipart("/files", sample.name, sample.declared, sample.data, "root")
		test.expect(w, 201)
		file := readFileData[fileMediaView](t, w)
		if file.MediaKind != "" || file.Previewable {
			t.Fatalf("%s untrusted media metadata = %#v", sample.name, file)
		}
		if _, present := readFileData[map[string]any](t, w)["media_kind"]; present {
			t.Fatalf("unsupported media_kind must be omitted: %s", w.Body)
		}
		if sample.name == "report.docx" && file.Type != sample.declared {
			t.Fatalf("office MIME changed: %q", file.Type)
		}
		checkFileMediaDownload(t, test.request("GET", "/files/"+file.ID+"/download", nil, "", "root"), sample.data, "application/octet-stream", "attachment")
	}
	test.expect(test.multipart("/files", "fake.png", "image/png", []byte("<html>fake image</html>"), "root"), 400)
}

func TestProtectedFileMediaLegacyAndChangedContent(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	payload := []byte("<html><script>alert(1)</script></html>")
	w := test.multipart("/files", "legacy.bin", "text/html", payload, "root")
	test.expect(w, 201)
	file := readFileData[fileMediaView](t, w)
	for _, declared := range []string{"image/png", "video/mp4", "audio/mpeg", "text/html"} {
		if _, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).Update(context.Background(), oro.Map{"Type": declared}); err != nil {
			t.Fatal(err)
		}
		w := test.request("GET", "/files/"+file.ID, nil, "", "root")
		test.expect(w, 200)
		var metadata fileMediaView
		if err := json.Unmarshal(w.Body.Bytes(), &metadata); err != nil {
			t.Fatal(err)
		}
		if metadata.MediaKind != "" || metadata.Previewable != (declared == "image/png") {
			t.Fatalf("legacy preview semantics or media provenance = %#v", metadata)
		}
		checkFileMediaDownload(t, test.request("GET", "/files/"+file.ID+"/download", nil, "", "root"), payload, "application/octet-stream", "attachment")
	}
	video := fileMediaSamples(t)[4]
	w = test.multipart("/files", video.name, "application/octet-stream", video.data, "root")
	test.expect(w, 201)
	media := readFileData[fileMediaView](t, w)
	if _, err := test.db.Use[model.UploadedFile]().Where("ID", media.ID).Update(context.Background(), oro.Map{"Type": "text/html"}); err != nil {
		t.Fatal(err)
	}
	checkFileMediaDownload(t, test.request("GET", "/files/"+media.ID+"/download", nil, "", "root"), video.data, video.contentType, "inline")
	w = test.multipart("/files", "changed.mp4", "video/mp4", video.data, "root")
	test.expect(w, 201)
	changed := readFileData[fileMediaView](t, w)
	replacement := []byte("<html>not video</html>")
	replacement = append(replacement, bytes.Repeat([]byte(" "), len(video.data)-len(replacement))...)
	object := filepath.Join(test.root, "storage", "system-private-files", "private", "objects", changed.ID)
	if err := os.WriteFile(object, replacement, 0o600); err != nil {
		t.Fatal(err)
	}
	checkFileMediaDownload(t, test.request("GET", "/files/"+changed.ID+"/download", nil, "", "root"), replacement, "application/octet-stream", "attachment")
}

func TestProtectedFileMediaPublicAndConfiguredLimits(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	samples := fileMediaSamples(t)
	for _, sample := range samples[4:] {
		test.expect(test.multipart("/upload", sample.name, "application/octet-stream", sample.data, "root"), 400)
		test.expect(test.json("POST", "/upload/sign", map[string]any{"name": sample.name, "size": len(sample.data), "type": sample.contentType}, "root"), 400)
	}
	video := samples[4]
	w := test.multipart("/upload", "public.bin", "video/mp4", video.data, "root")
	test.expect(w, 200)
	public := readFileData[uploadedFile](t, w)
	w = test.request("GET", public.URL, nil, "", "")
	test.expect(w, 200)
	if w.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("public inline behavior expanded: %v", w.Header())
	}
	createFileTestRow(t, test.db, &model.Setting{Key: service.UploadSettingKey, Value: `{"extensions":["txt"],"max_size":1}`})
	test.expect(test.multipart("/files", video.name, "application/octet-stream", video.data, "root"), 400)
	parent := attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{}))
	test.expect(test.multipart(parent, video.name, "application/octet-stream", video.data, "root"), 400)
	w = test.multipart("/files", "allowed.txt", "application/octet-stream", video.data, "root")
	test.expect(w, 201)
	checkFileMediaMetadata(t, readFileData[fileMediaView](t, w), video)
}
