package admin_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/reportservice"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/storage"
	xlsx "github.com/xuri/excelize/v2"
)

type usageRow struct {
	oro.Model
	DepartmentID uint64
	OwnerID      uint64
	ModelName    string
	Prompt       int64
	Cached       int64
}

func (usageRow) Define(s *oro.SchemaBuilder) {
	s.Table("test_report_usage")
	for _, name := range []string{"DepartmentID", "OwnerID"} {
		s.Field(name).UnsignedBigInt()
	}
	s.Field("ModelName").String()
	s.Field("Prompt").BigInt()
	s.Field("Cached").BigInt()
}

type reportsFixture struct {
	app        *aula.App
	ctx        context.Context
	department atomic.Uint64
	notices    chan aula.Notice
}

func newReportsFixture(t *testing.T) *reportsFixture {
	t.Helper()
	f := &reportsFixture{ctx: context.Background(), notices: make(chan aula.Notice, 4)}
	f.department.Store(1)
	root := t.TempDir()
	t.Chdir(root)
	db, err := aula.OpenDatabase(f.ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "report.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	f.app = aula.New().Database(db).Use(data.Module{}).Frontend(aula.FrontendConfig{})
	k := f.app.Kit()
	k.Storage().RegisterDriver("test-private", storage.LocalDriver(storage.Root(root)))
	k.Storage().Disk(storage.DiskPrivate, storage.Use("test-private"), storage.Private())
	if err := k.Models(usageRow{}); err != nil {
		t.Fatal(err)
	}
	if err := k.Menus().Add(menu.Dir("analysis", "Analytics")); err != nil {
		t.Fatal(err)
	}
	k.Auth().Auth("default", auth.AuthFunc(func(c any) (*auth.Info, error) {
		permissions := []string{"*"}
		id := uint64(1)
		switch c.(auth.Context).Request().Header.Get("X-User") {
		case "reader":
			id = 2
			permissions = []string{"data.report.list"}
		case "peer":
			id = 3
		}
		return &auth.Info{Data: map[string]any{"id": id, "permissions": permissions}}, nil
	}))
	if err := aula.Handle(k, aula.ReportAdminIdentity, func(_ context.Context, id uint64) (*aula.ReportAdministrator, error) {
		if id != 1 {
			return nil, nil
		}
		return &aula.ReportAdministrator{ID: 1, Permissions: []string{"*"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := aula.Handle(k, aula.NoticeSend, func(_ context.Context, n aula.Notice) (bool, error) { f.notices <- n; return true, nil }); err != nil {
		t.Fatal(err)
	}
	if err := k.DeclareDataScope("example.work", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		t.Fatal(err)
	}
	if err := k.SetDataScopeResolver(func(ctx context.Context, _ string) (aula.DataScopeGrant, error) {
		a, err := k.ReportActor(ctx)
		return aula.DataScopeGrant{ActorID: a.ID, DepartmentID: f.department.Load(), Read: aula.ScopeDepartment, Write: aula.ScopeNone}, err
	}); err != nil {
		t.Fatal(err)
	}
	spec := aula.ReportDataset{Key: "test.usage", Label: "Usage", Permission: "usage.log.list", DataScopeResource: "example.work", Fields: []aula.ReportField{
		aula.ReportDimension("model", "ModelName", "Model", "string"), aula.ReportDimension("created_at", "CreatedAt", "Date", "datetime"),
		aula.ReportMeasure("prompt", "Prompt", "Prompt", "number", "sum"), aula.ReportMeasure("cached", "Cached", "Cached", "number", "sum"),
	}}
	if err := k.AddModelReportDataset[usageRow](spec); err != nil {
		t.Fatal(err)
	}
	if err := f.app.Freeze(f.ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.app.Runa().Shutdown(context.Background()) })
	for _, r := range []usageRow{{ModelName: "alpha", DepartmentID: 1, Prompt: 40, Cached: 10}, {ModelName: "alpha", DepartmentID: 1, Prompt: 60, Cached: 40}, {ModelName: "private", DepartmentID: 2, Prompt: 1, Cached: 1}} {
		if _, err := db.Use[usageRow]().Create(f.ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *reportsFixture) call(t *testing.T, user, method, path string, body any, want int) []byte {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User", user)
	res := httptest.NewRecorder()
	f.app.Kit().RouteRegistry().Handler().ServeHTTP(res, req)
	if res.Code != want {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, res.Code, want, res.Body.Bytes())
	}
	return res.Body.Bytes()
}

func (f *reportsFixture) invoke(t *testing.T, name string, input any, output any) {
	t.Helper()
	info, err := f.app.Kit().Tools().Get(name)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	ctx := aula.WithCaller(f.ctx, aula.Caller{Kind: aula.CallerAdmin, UID: "1", Permissions: []string{"*"}})
	data, err = info.Invoke(ctx, data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if err = json.Unmarshal(data, output); err != nil {
		t.Fatal(err)
	}
}

func TestReportAdminWorkflow(t *testing.T) {
	f := newReportsFixture(t)
	const api = "/api/admin/data/reports"
	const exportsAPI = "/api/admin/data/exports"
	var datasets reportservice.DatasetsOutput
	f.invoke(t, "data.reports.datasets", map[string]any{}, &datasets)
	if len(datasets.Items) != 1 || len(datasets.Functions) == 0 {
		t.Fatal(datasets)
	}
	for _, name := range []string{"data.reports.datasets", "data.reports.list", "data.reports.query", "data.reports.save", "data.reports.export"} {
		info, err := f.app.Kit().Tools().Get(name)
		if err != nil {
			t.Fatal(err)
		}
		expected := tool.Read
		if name == "data.reports.save" || name == "data.reports.export" {
			expected = tool.Write
		}
		meta := f.app.Kit().ToolMeta(name)
		if info.Risk != expected || meta.Audience != aula.ToolAudienceAdmin || meta.RequireApproval != (expected == tool.Write) {
			t.Fatal(info, meta)
		}
	}
	summary := map[string]any{"group_by": []string{"created_at", "model"}, "time_bucket": "day", "metrics": []map[string]string{{"alias": "prompt", "field": "prompt", "op": "sum"}, {"alias": "cached", "field": "cached", "op": "sum"}}}
	formula := map[string]any{"kind": "formula", "key": "hit_rate", "formula": "round(safe_div(cached, prompt) * 100, 1)"}
	var queried reportservice.QueryOutput
	f.invoke(t, "data.reports.query", map[string]any{"dataset_key": "test.usage", "mode": "summary", "group_by": summary["group_by"], "time_bucket": "day", "metrics": summary["metrics"], "formulas": []any{formula}}, &queried)
	assertReportRows(t, queried)
	def := map[string]any{"name": "Daily cache", "slug": "daily-cache", "dataset_key": "test.usage", "mode": "summary", "summary": summary, "publish": map[string]any{"enabled": true, "menu_parent": "analysis"}, "visibility": "private", "refresh": map[string]any{"mode": "scheduled", "cron_expr": "0 1 * * *"}, "columns": []any{map[string]any{"key": "model", "field": "model"}, formula}}
	var saved struct {
		ID         uint64
		Slug, Path string
	}
	f.invoke(t, "data.reports.save", map[string]any{"definition": def}, &saved)
	if saved.ID == 0 || saved.Path != "/data/reports/v/daily-cache" {
		t.Fatal(saved)
	}
	var list reportservice.ListOutput
	f.invoke(t, "data.reports.list", map[string]any{}, &list)
	if list.Total != 1 {
		t.Fatal(list)
	}
	for _, user := range []string{"owner", "peer", "reader"} {
		manifest := f.call(t, user, "GET", "/admin/manifest.json", nil, 200)
		inMenu := bytes.Contains(manifest, []byte(`"data.report.published.daily-cache"`))
		if inMenu != (user == "owner") {
			t.Fatalf("manifest visibility for %s: %s", user, manifest)
		}
		if user == "owner" && !bytes.Contains(manifest, []byte(`"Analytics"`)) {
			t.Fatalf("publication parent missing: %s", manifest)
		}
	}
	defPath := fmt.Sprintf("%s/definitions/%d", api, saved.ID)
	unit := queue.NewUnit(f.app.Kit().Queues(), "data")
	if err := unit.Start(f.ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unit.Stop(context.Background()) })
	f.call(t, "owner", "POST", defPath+"/snapshot", nil, 200)
	eventually(t, func() bool {
		var response struct{ Items []model.ReportSnapshot }
		data := f.call(t, "owner", "GET", defPath+"/snapshots", nil, 200)
		if err := json.Unmarshal(data, &response); err != nil {
			t.Fatal(err)
		}
		return len(response.Items) > 0 && response.Items[0].Status == "succeeded"
	})
	data := f.call(t, "owner", "POST", api+"/query", map[string]any{"slug": saved.Slug}, 200)
	if err := json.Unmarshal(data, &queried); err != nil {
		t.Fatal(err)
	}
	assertReportRows(t, queried)
	if queried.Meta.Source != "snapshot" {
		t.Fatal(queried.Meta)
	}
	for _, format := range []string{"xlsx", "json", "csv"} {
		content := f.call(t, "owner", "POST", exportsAPI, map[string]any{"report_id": saved.ID, "format": format}, 200)
		switch format {
		case "xlsx":
			if _, err := zip.NewReader(bytes.NewReader(content), int64(len(content))); err != nil {
				t.Fatal(err)
			}
		case "json":
			if !json.Valid(content) || !bytes.Contains(content, []byte("alpha")) {
				t.Fatal(string(content))
			}
		case "csv":
			rows, err := csv.NewReader(bytes.NewReader(content)).ReadAll()
			if err != nil || len(rows) != 2 {
				t.Fatal(rows, err)
			}
		}
	}
	var job model.ReportExport
	f.invoke(t, "data.reports.export", map[string]any{"report_id": saved.ID, "format": "json"}, &job)
	if job.ID == 0 {
		t.Fatal(job)
	}
	select {
	case n := <-f.notices:
		if len(n.Recipients) != 1 || n.Recipients[0] != "1" || n.Link != "/data/exports?id="+strconv.FormatUint(job.ID, 10) {
			t.Fatal(n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reports worker did not notify owner")
	}
	download := fmt.Sprintf("%s/%d/download", exportsAPI, job.ID)
	if data = f.call(t, "owner", "GET", download, nil, 200); !bytes.Contains(data, []byte("alpha")) || bytes.Contains(data, []byte("private")) {
		t.Fatalf("export = %s", data)
	}
	f.call(t, "peer", "GET", download, nil, 404)
	f.department.Store(2)
	f.call(t, "owner", "GET", download, nil, 403)
}

func assertReportRows(t *testing.T, out reportservice.QueryOutput) {
	t.Helper()
	if out.Data == nil || out.Data.Total != 1 || len(out.Data.Rows) != 1 || out.Data.Rows[0]["model"] != "alpha" || out.Data.Rows[0]["hit_rate"] != float64(50) {
		t.Fatalf("query: %+v", out.Data)
	}
}

func eventually(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("job did not finish")
}

func TestReportExportThresholds(t *testing.T) {
	f := newReportsFixture(t)
	count := 0
	dataset := aula.ReportDataset{Key: "test.sequence", Label: "Sequence", Fields: []aula.ReportField{aula.ReportDimension("n", "N", "Sequence", "number")}}
	if err := f.app.Kit().AddReportDataset(dataset, func(_ context.Context, q aula.ReportQuery) (*aula.ReportResult, error) {
		out := &aula.ReportResult{Total: int64(count), Columns: dataset.Fields}
		start := (q.Page - 1) * q.PageSize
		for i := start; i < min(start+q.PageSize, count); i++ {
			out.Rows = append(out.Rows, map[string]any{"n": i})
		}
		return out, nil
	}); err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"format": "json", "query": map[string]any{"dataset_key": dataset.Key}}
	var queued model.ReportExport
	for _, test := range []struct{ count, status int }{{0, 200}, {5000, 200}, {100001, 422}, {5001, 202}} {
		count = test.count
		if test.status == 202 {
			params["format"] = "xlsx"
		}
		data := f.call(t, "owner", "POST", "/api/admin/data/exports", params, test.status)
		if test.status == 200 {
			var rows []struct{ N int }
			if err := json.Unmarshal(data, &rows); err != nil || len(rows) != count {
				t.Fatalf("rows=%d want=%d %v", len(rows), count, err)
			}
			for i, v := range rows {
				if v.N != i {
					t.Fatalf("row %d = %d", i, v.N)
				}
			}
		} else if test.status == 202 {
			if err := json.Unmarshal(data, &queued); err != nil || queued.ID == 0 || queued.Status != "pending" || queued.QueueJobID == "" {
				t.Fatalf("%+v %v", queued, err)
			}
		}
	}
	worker := queue.NewUnit(f.app.Kit().Queues(), "data")
	if err := worker.Start(f.ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })
	select {
	case <-f.notices:
	case <-time.After(12 * time.Second):
		t.Fatal("large XLSX export did not finish")
	}
	path := fmt.Sprintf("/api/admin/data/exports/%d/download", queued.ID)
	book, err := xlsx.OpenReader(bytes.NewReader(f.call(t, "owner", "GET", path, nil, 200)))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	sheet := book.GetSheetName(0)
	for cell, want := range map[string]string{"A2": "0", "A5002": "5000", "A5003": ""} {
		if value, err := book.GetCellValue(sheet, cell); err != nil || value != want {
			t.Fatalf("cell %s: got %q, want %q (%v)", cell, value, want, err)
		}
	}

}
