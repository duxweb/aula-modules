package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

func TestAPIAppListPageAndRequestCounts(t *testing.T) {
	f := newUploadTest(t)
	ctx := t.Context()
	apps := make([]*model.APIApp, 21)
	for i := range apps {
		key := fmt.Sprintf("app-%02d", i)
		apps[i] = &model.APIApp{Name: key, AppKey: key}
	}
	if _, err := f.db.Use[model.APIApp]().CreateMany(ctx, apps); err != nil {
		t.Fatal(err)
	}
	f.app.Kit().Stats().Record(ctx, aula.StatHit{Domain: "api", Metric: "request", Dims: map[string]string{"app": "app-20"}})
	if err := f.app.Kit().Stats().Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var queries []string
	defer f.db.On(oro.BeforeSQL, func(_ context.Context, e *oro.Event) error {
		if strings.Contains(e.SQL, "system_stats") && strings.HasPrefix(e.SQL, "select") {
			mu.Lock()
			queries = append(queries, e.SQL)
			mu.Unlock()
		}
		return nil
	})()
	for _, tc := range []struct {
		query string
		count int
	}{
		{"", 20}, {"?pageSize=0", 20}, {"?pageSize=-5", 20}, {"?page=2", 1}, {"?page=3", 0},
	} {
		rec := f.request(http.MethodGet, "/api/admin/api-apps"+tc.query, nil, "", "1")
		f.expect(rec, 200)
		var out struct {
			Data []struct {
				Requests int64 `json:"requests_7d"`
			}
			Meta aula.PageMeta
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.Meta.Total != 21 || out.Meta.PageSize != 20 || len(out.Data) != tc.count || tc.count == 20 && out.Data[0].Requests != 1 {
			t.Fatalf("%s: %+v", tc.query, out)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 4 {
		t.Fatalf("expected four nonempty page queries, got %v", queries)
	}
	for _, q := range queries {
		if !strings.Contains(q, `"dim_value" in (`) {
			t.Fatalf("unbounded stats: %s", q)
		}
	}
}

func TestAdminListNamesAndLogUsernameFallback(t *testing.T) {
	f := newUploadTest(t)
	ctx := t.Context()
	role, err := f.db.Use[model.Role]().Create(ctx, &model.Role{Name: "Editorial"})
	if err != nil {
		t.Fatal(err)
	}
	dept, err := f.db.Use[model.Department]().Create(ctx, &model.Department{Name: "Planning"})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := f.db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "review-owner", RoleID: role.ID, DepartmentID: dept.ID, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Use[model.Log]().Create(ctx, &model.Log{AdminID: admin.ID, Action: "review-action", Kind: "operation"}); err != nil {
		t.Fatal(err)
	}
	for path, fields := range map[string]map[string]string{
		"/administrators?keyword=review-owner": {"role_name": "Editorial", "department_name": "Planning"},
		"/logs?keyword=review-action":          {"admin_name": "review-owner"},
	} {
		rec := f.request(http.MethodGet, path, nil, "", "1")
		f.expect(rec, 200)
		var out struct{ Data []map[string]any }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Data) != 1 {
			t.Fatalf("response=%s error=%v", rec.Body, err)
		}
		for key, want := range fields {
			if out.Data[0][key] != want {
				t.Fatalf("%s: %s expected %s, got %v", path, key, want, out.Data)
			}
		}
	}
}
