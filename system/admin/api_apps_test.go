package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/route"
)

type apiEchoTestModule struct{}

func (apiEchoTestModule) Name() string { return "apiecho" }

func (apiEchoTestModule) Register(_ context.Context, kit *aula.Kit) error {
	kit.API().Post("/articles/echo", func(ctx *route.Context) error {
		client, ok := aula.APIAppFrom(ctx.Context())
		if !ok {
			return ctx.Error(http.StatusInternalServerError, "missing api app")
		}
		var body map[string]any
		_ = json.NewDecoder(ctx.Request().Body).Decode(&body)
		return ctx.JSON(map[string]any{
			"app_key": client.AppKey,
			"name":    client.Name,
			"msg":     body["msg"],
		})
	}).Name("api.articles.echo").Summary("Echo article payload")
	return nil
}

func TestAPIAppsAdminCRUDUnifiedSigningRotationAndMultiDomainStats(t *testing.T) {
	fixture := newUploadTest(t, apiEchoTestModule{})
	kit := fixture.app.Kit()

	// 0. Verify GET /api/admin/api-apps/routes returns the auto-discovered route tree.
	routesRec := fixture.request(http.MethodGet, "/api/admin/api-apps/routes", nil, "", "1")
	if routesRec.Code != http.StatusOK {
		t.Fatalf("list api routes tree: status=%d body=%s", routesRec.Code, routesRec.Body.String())
	}
	var routesResp struct {
		Data []aula.APIRouteOption `json:"data"`
	}
	if err := json.Unmarshal(routesRec.Body.Bytes(), &routesResp); err != nil || len(routesResp.Data) == 0 {
		t.Fatalf("expected non-empty api routes tree, got %+v err=%v", routesResp, err)
	}

	// 1. Create an API app via Admin API authorizing by route name directly (no manual scope definitions!).
	createRec := fixture.json(http.MethodPost, "/api/admin/api-apps", map[string]any{
		"name":           "WeChat MiniProgram",
		"rate_limit_rpm": 3,
		"scopes":         []string{"api.articles.echo"},
		"enabled":        true,
		"remark":         "Primary client",
	}, "1")
	if createRec.Code != http.StatusOK {
		t.Fatalf("create api app: status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Data struct {
			ID        uint64 `json:"id"`
			AppKey    string `json:"app_key"`
			SecretKey string `json:"secret_key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.Data.ID == 0 || created.Data.AppKey == "" || created.Data.SecretKey == "" {
		t.Fatalf("unexpected created app: %+v", created.Data)
	}

	handler := kit.RouteRegistry().Handler()

	// 2. Call /api/articles/echo with valid unified HMAC-SHA256 signature.
	callSigned := func(secret, nonce string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/articles/echo?lang=zh", bytes.NewBufferString(`{"msg":"ok"}`))
		req.Header.Set("Content-Type", "application/json")
		if err := aula.ApplyAPISignature(req, created.Data.AppKey, secret, time.Now(), nonce); err != nil {
			t.Fatalf("sign: %v", err)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := callSigned(created.Data.SecretKey, "mp-nonce-000001"); rec.Code != http.StatusOK {
		t.Fatalf("signed api call failed: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Replaying the same nonce is rejected (401).
	if rec := callSigned(created.Data.SecretKey, "mp-nonce-000001"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed nonce, got %d", rec.Code)
	}

	// 4. Rotate secret via Admin API; old secret fails immediately, new secret succeeds.
	resetRec := fixture.request(http.MethodPost, fmt.Sprintf("/api/admin/api-apps/%d/reset-secret", created.Data.ID), nil, "", "1")
	if resetRec.Code != http.StatusOK {
		t.Fatalf("reset secret: status=%d body=%s", resetRec.Code, resetRec.Body.String())
	}
	var rotated struct {
		Data struct {
			SecretKey string `json:"secret_key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(resetRec.Body.Bytes(), &rotated); err != nil || rotated.Data.SecretKey == "" || rotated.Data.SecretKey == created.Data.SecretKey {
		t.Fatalf("unexpected rotated secret: %+v err=%v", rotated, err)
	}
	if rec := callSigned(created.Data.SecretKey, "mp-nonce-000002"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old secret to fail with 401, got %d", rec.Code)
	}
	if rec := callSigned(rotated.Data.SecretKey, "mp-nonce-000003"); rec.Code != http.StatusOK {
		t.Fatalf("expected new secret to succeed, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 5. Record universal multi-domain stats (article views with region map dimension) & flush to system_stats.
	kit.Stats().Record(context.Background(), aula.StatHit{
		Domain:    "cms.article",
		Metric:    "view",
		UniqueKey: "198.51.100.1",
		Hourly:    true,
		Dims: map[string]string{
			"total":  "",
			"target": "42",
			"region": "CN-ZJ",
		},
	})
	if err := kit.Stats().Flush(context.Background()); err != nil {
		t.Fatalf("flush stats to system_stats: %v", err)
	}

	// 6. Query API summary via Admin API.
	summaryRec := fixture.request(http.MethodGet, "/api/admin/api-apps/stats?days=7", nil, "", "1")
	if summaryRec.Code != http.StatusOK {
		t.Fatalf("api stats summary: status=%d body=%s", summaryRec.Code, summaryRec.Body.String())
	}
	var summaryResp struct {
		Data struct {
			TotalPV int64 `json:"total_pv"`
		} `json:"data"`
	}
	if err := json.Unmarshal(summaryRec.Body.Bytes(), &summaryResp); err != nil || summaryResp.Data.TotalPV < 2 {
		t.Fatalf("expected total_pv >= 2, got %+v err=%v", summaryResp, err)
	}

	// 7. Query universal multi-domain region map stats via Admin API.
	regionRec := fixture.request(http.MethodGet, "/api/admin/api-apps/stats?domain=cms.article&metric=view&dim=region&granularity=day", nil, "", "1")
	if regionRec.Code != http.StatusOK {
		t.Fatalf("region stats query: status=%d body=%s", regionRec.Code, regionRec.Body.String())
	}
	var regionResp struct {
		Data []aula.StatPoint `json:"data"`
	}
	if err := json.Unmarshal(regionRec.Body.Bytes(), &regionResp); err != nil || len(regionResp.Data) != 1 || regionResp.Data[0].DimValue != "CN-ZJ" || regionResp.Data[0].PV != 1 || regionResp.Data[0].UV != 1 {
		t.Fatalf("unexpected region stats: %+v err=%v", regionResp, err)
	}

	// 8. Verify clearing remark via PUT and list filtering/pagination.
	updateRec := fixture.json(http.MethodPut, fmt.Sprintf("/api/admin/api-apps/%d", created.Data.ID), map[string]any{
		"remark": "",
	}, "1")
	if updateRec.Code != http.StatusOK {
		t.Fatalf("clear remark: status=%d body=%s", updateRec.Code, updateRec.Body.String())
	}
	listRec := fixture.request(http.MethodGet, "/api/admin/api-apps?enabled=true&page=1&pageSize=10", nil, "", "1")
	if listRec.Code != http.StatusOK {
		t.Fatalf("list api apps: status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Data []struct {
			Remark string `json:"remark"`
		} `json:"data"`
		Meta struct {
			Total    int `json:"total"`
			Page     int `json:"page"`
			PageSize int `json:"pageSize"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil || len(listResp.Data) != 1 || listResp.Data[0].Remark != "" || listResp.Meta.Total != 1 || listResp.Meta.PageSize != 10 {
		t.Fatalf("unexpected filtered list response: %+v err=%v", listResp, err)
	}
}
