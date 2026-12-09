package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data"
	datacontract "github.com/duxweb/aula-modules/data/contract"
	"github.com/duxweb/aula/aulatest"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/queue"
)

type fixture struct {
	app         *aula.App
	handler     http.Handler
	notices     chan aula.Notice
	submissions chan datacontract.CMSEntryEventPayload
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	ctx := context.Background()
	db, e := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "cms.db")})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db).Use(data.Module{}).Frontend(aula.FrontendConfig{})
	k := app.Kit()
	f := &fixture{app: app, notices: make(chan aula.Notice, 4), submissions: make(chan datacontract.CMSEntryEventPayload, 4)}
	k.Auth().Auth("default", auth.AuthFunc(func(v any) (*auth.Info, error) {
		if v.(auth.Context).Request().Header.Get("Authorization") != "Bearer test" {
			return nil, auth.ErrNoCredentials{}
		}
		return &auth.Info{Data: core.Map{"id": uint64(1), "department_id": 7, "permissions": []string{"*"}}}, nil
	}))
	if e = aula.Handle(k, aula.NoticeSend, func(ctx context.Context, n aula.Notice) (bool, error) { f.notices <- n; return true, nil }); e != nil {
		t.Fatal(e)
	}
	if e = aula.Handle(k, aula.NoticeRoleRecipients, func(context.Context, []uint64) ([]uint64, error) { return []uint64{3}, nil }); e != nil {
		t.Fatal(e)
	}
	k.Events().On(datacontract.CMSFormSubmittedEvent, func(ctx context.Context, ev *event.EventOf[*datacontract.CMSEntryEventPayload]) error {
		f.submissions <- *ev.Payload
		return nil
	})
	if e = app.Freeze(ctx); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	f.handler = k.RouteRegistry().Handler()
	return f
}
func (f *fixture) call(t *testing.T, method, path string, body any, status int) []byte {
	t.Helper()
	j, e := json.Marshal(body)
	if e != nil {
		t.Fatal(e)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(j))
	req.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(path, "/api/admin/") || path == "/admin/manifest.json" {
		req.Header.Set("Authorization", "Bearer test")
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("%s %s: expected %d, got %d: %s", method, path, status, w.Code, w.Body)
	}
	return w.Body.Bytes()
}
func obj(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var o map[string]any
	if e := json.Unmarshal(b, &o); e != nil {
		t.Fatal(e)
	}
	return o
}
func (f *fixture) testWorker(t *testing.T) {
	worker := queue.NewUnit(f.app.Kit().Queues(), "data")
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })
}

func TestModulePages(t *testing.T) {
	root, e := filepath.Abs("..")
	if e != nil {
		t.Fatal(e)
	}
	f := newFixture(t)
	aulatest.CheckModule(t, root, os.DirFS(root), []string{"en-US", "zh-CN"}, aulatest.Options{Kit: f.app.Kit(), Module: "data"})
}

func TestPublishedContentWorkflow(t *testing.T) {
	f := newFixture(t)
	const base = "/api/admin/data"
	def := map[string]any{"name": "客户线索", "slug": "leads", "kind": "collection", "title_field": "name", "publish": map[string]any{"enabled": true, "menu_parent": "data.models"}, "fields": []map[string]any{
		{"key": "name", "label": "姓名", "type": "text", "required": true, "public": true}, {"key": "phone", "label": "电话", "type": "text", "unique": true, "filterable": true}, {"key": "amount", "label": "金额", "type": "money", "indexed": true, "public": true},
	}}
	col := obj(t, f.call(t, "POST", base+"/collections", def, 200))
	id := int(col["id"].(float64))
	manifest := f.call(t, "GET", "/admin/manifest.json", nil, 200)
	if !bytes.Contains(manifest, []byte("/data/v/leads")) {
		t.Fatal(string(manifest))
	}
	if b := f.call(t, "GET", base+"/specs/leads/list.json", nil, 200); !bytes.Contains(b, []byte("ListPage")) {
		t.Fatal(string(b))
	}
	if b := f.call(t, "POST", base+"/preview-spec", map[string]any{"mode": "list", "collection": def}, 200); !bytes.Contains(b, []byte("mockRows")) {
		t.Fatal(string(b))
	}
	f.call(t, "GET", "/api/data/leads", nil, 404)
	record := obj(t, f.call(t, "POST", base+"/leads/entries", map[string]any{"name": "王一", "phone": "12345", "amount": 12.3, "status": "published"}, 200))
	path := fmt.Sprintf("%s/leads/entries/%.0f", base, record["id"])
	duplicate := f.call(t, "POST", base+"/leads/entries", map[string]any{"name": "重复", "phone": "12345"}, 422)
	if !bytes.Contains(duplicate, []byte("phone")) {
		t.Fatal(string(duplicate))
	}
	f.call(t, "PUT", path, map[string]any{"data": map[string]any{"name": "王二", "phone": "54321", "amount": 19.5}}, 200)
	if raw := f.call(t, "GET", base+"/leads/entries?phone=54321&sort=-amount", nil, 200); !bytes.Contains(raw, []byte("王二")) {
		t.Fatal(string(raw))
	}
	def["access"] = map[string]any{"public_read": true}
	f.call(t, "PUT", fmt.Sprintf("%s/collections/%d", base, id), def, 200)
	published := f.call(t, "GET", "/api/data/leads", nil, 200)
	if !bytes.Contains(published, []byte("王二")) || bytes.Contains(published, []byte("54321")) || bytes.Contains(published, []byte("owner_id")) {
		t.Fatal(string(published))
	}
	f.call(t, "POST", fmt.Sprintf("%s/collections/%d/reindex", base, id), nil, 202)
	f.call(t, "DELETE", path, nil, 204)
	f.call(t, "DELETE", fmt.Sprintf("%s/collections/%d", base, id), nil, 204)
	if b := f.call(t, "GET", "/admin/manifest.json", nil, 200); bytes.Contains(b, []byte("/data/v/leads")) {
		t.Fatal(string(b))
	}
}

func TestPublicFormSubmissionAndAttachments(t *testing.T) {
	f := newFixture(t)
	f.testWorker(t)
	const public = "/api/data/signup"
	def := map[string]any{"name": "活动报名", "slug": "signup", "kind": "form", "fields": []map[string]any{
		{"key": "name", "label": "姓名", "type": "text", "public": true, "required": true}, {"key": "note", "label": "备注", "type": "text"}, {"key": "letter", "label": "附件", "type": "file", "accept": ".txt", "public": true},
	}, "access": map[string]any{"public_submit": true, "rate_limit_per_min": 2}, "hooks": map[string]any{"notify_role_ids": []int{2}, "notify_admin_ids": []int{1}}}
	c := obj(t, f.call(t, "POST", "/api/admin/data/collections", def, 200))
	raw := f.call(t, "GET", public+"/form.json", nil, 200)
	if bytes.Contains(raw, []byte("备注")) || !bytes.Contains(raw, []byte("姓名")) {
		t.Fatal(string(raw))
	}
	if b := f.call(t, "GET", "/data/forms/signup", nil, 200); !bytes.Contains(b, []byte("lumi-admin.js")) {
		t.Fatal(string(b))
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	file, e := mw.CreateFormFile("file", "letter.txt")
	if e != nil {
		t.Fatal(e)
	}
	file.Write([]byte("registration attachment"))
	mw.Close()
	req := httptest.NewRequest("POST", public+"/uploads/letter", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	ref := obj(t, w.Body.Bytes())["url"].(string)
	if !strings.HasPrefix(ref, public+"/files/letter/") {
		t.Fatal(ref)
	}
	f.call(t, "POST", public+"/submit", map[string]any{"letter": ref}, 422)
	response := obj(t, f.call(t, "POST", public+"/submit", map[string]any{"name": "林", "note": "private-injection", "letter": ref}, 200))
	id := int(response["data"].(map[string]any)["id"].(float64))
	f.call(t, "POST", public+"/submit", map[string]any{"name": "again"}, 429)
	select {
	case p := <-f.submissions:
		if p.Status != "pending" || p.Data["note"] != nil {
			t.Fatal(p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no submission event")
	}
	select {
	case n := <-f.notices:
		if len(n.Recipients) != 2 {
			t.Fatal(n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no submission notice")
	}
	record := obj(t, f.call(t, "GET", fmt.Sprintf("/api/admin/data/signup/entries/%d", id), nil, 200))
	if record["note"] != nil || record["status"] != "pending" {
		t.Fatal(record)
	}
	link := record["letter"].(string)
	if b := f.call(t, "GET", link, nil, 200); string(b) != "registration attachment" {
		t.Fatal(string(b))
	}
	f.call(t, "GET", fmt.Sprintf("%s?entry_id=%d", ref, id), nil, 404)
	def["slug"] = "registrations"
	f.call(t, "PUT", fmt.Sprintf("/api/admin/data/collections/%.0f", c["id"]), def, 200)
	renamed := obj(t, f.call(t, "GET", fmt.Sprintf("/api/admin/data/registrations/entries/%d", id), nil, 200))
	download := renamed["letter"].(string)
	if !strings.Contains(download, "/registrations/files/") || string(f.call(t, "GET", download, nil, 200)) != "registration attachment" {
		t.Fatal(renamed)
	}

}

func TestToolsAndPublicRelationPicker(t *testing.T) {
	f := newFixture(t)
	k := f.app.Kit()
	admin := auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": uint64(1), "permissions": []string{"*"}}})
	denied := auth.WithInfo(context.Background(), &auth.Info{Data: core.Map{"id": uint64(2), "permissions": []string{}}})
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		tool, err := k.Tools().Get(name)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if _, e := tool.Invoke(denied, b); e == nil {
			t.Fatalf("unauthorized invocation: %s", name)
		}
		out, err := tool.Invoke(admin, b)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return obj(t, out)
	}
	for _, name := range []string{"data.collections", "data.collection.save", "data.entries.query", "data.entries.save"} {
		meta := k.ToolMeta(name)
		if meta.Group != "data" || meta.Audience != aula.ToolAudienceAdmin || meta.RequireApproval != strings.HasSuffix(name, ".save") {
			t.Fatalf("invalid tool metadata: %+v", meta)
		}
	}
	model := map[string]any{"slug": "venues", "name": "Venues", "title_field": "label", "fields": []map[string]any{{"key": "label", "label": "Venue name", "type": "text", "public": true, "required": true}, {"key": "private_owner", "label": "Private owner", "type": "text"}}, "access": map[string]any{"public_read": true}}
	call("data.collection.save", map[string]any{"collection": model})
	catalog := call("data.collections", map[string]any{})
	if catalog["total"] != float64(1) {
		t.Fatal(catalog)
	}
	for _, label := range []string{"North", "South"} {
		call("data.entries.save", map[string]any{"slug": "venues", "data": map[string]any{"label": label, "private_owner": "private owner value"}})
	}
	result := call("data.entries.query", map[string]any{"slug": "venues", "keyword": "North"})
	if result["total"] != float64(1) {
		t.Fatal(result)
	}
	list := f.call(t, "GET", "/api/data/venues?ids%5B%5D=1", nil, 200)
	if !bytes.Contains(list, []byte("North")) || bytes.Contains(list, []byte("South")) || bytes.Contains(list, []byte("private owner value")) {
		t.Fatal(string(list))
	}
	list = f.call(t, "GET", "/api/data/venues?keyword%5Blike%5D=South", nil, 200)
	if !bytes.Contains(list, []byte("South")) || bytes.Contains(list, []byte("North")) {
		t.Fatal(string(list))
	}
	form := map[string]any{"name": "Venue form", "kind": "form", "slug": "venue-form", "fields": []map[string]any{{"key": "venue", "label": "Venue", "type": "relation", "public": true, "relation": map[string]any{"collection": "venues", "label_field": "private_owner"}}}, "access": map[string]any{"public_submit": true}}
	f.call(t, "POST", "/api/admin/data/collections", form, 200)
	spec := f.call(t, "GET", "/api/data/venue-form/form.json", nil, 200)
	if !bytes.Contains(spec, []byte(`"resource":"venues"`)) || !bytes.Contains(spec, []byte(`"labelField":"id"`)) || bytes.Contains(spec, []byte("private_owner")) {
		t.Fatal(string(spec))
	}
}
