package admin_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
)

type mockDashboardWidgetModule struct{}

func (mockDashboardWidgetModule) Name() string { return "mockdash" }
func (mockDashboardWidgetModule) Register(_ context.Context, kit *aula.Kit) error {
	return kit.AddDashboardWidget("mock.summary", "", func(_ context.Context, days int) (*aula.DashboardWidget, error) {
		return &aula.DashboardWidget{
			Title: "Mock Summary",
			Sort:  10,
			Items: []aula.DashboardWidgetItem{
				{Key: "days", Label: "Days", Value: string(rune('0' + (days % 10)))},
			},
		}, nil
	})
}

func TestDashboardReturnsOperationalMetricsTrendsAndWidgets(t *testing.T) {
	fixture := newUploadTest(t, mockDashboardWidgetModule{})
	actor := createFileTestRow(t, fixture.db, &model.Administrator{Username: "auditor", Avatar: "/avatar.png"})
	if _, err := fixture.db.Use[model.Log]().Create(t.Context(), &model.Log{AdminID: actor.ID, Kind: "operation", Action: "system.file.download", Success: false}); err != nil {
		t.Fatal(err)
	}

	w := fixture.request("GET", "/system/dashboard?days=7", nil, "", "valid")
	fixture.expect(w, 200)
	var response struct {
		Data struct {
			Days    int `json:"days"`
			Metrics []struct {
				Key      string `json:"key"`
				LabelKey string `json:"labelKey"`
			} `json:"metrics"`
			OperationPoints []struct {
				Key   string `json:"key"`
				Label string `json:"label"`
			} `json:"operationPoints"`
			TrendSummary struct {
				Total int `json:"total"`
			} `json:"trendSummary"`
			Activity []struct {
				Kind     string                    `json:"kind"`
				Action   string                    `json:"action"`
				Avatar   string                    `json:"avatar"`
				Success  *bool                     `json:"success"`
				TitleKey string                    `json:"titleKey"`
				Status   struct{ LabelKey string } `json:"status"`
			} `json:"activity"`
			Shortcuts []struct {
				Key  string `json:"key"`
				Href string `json:"href"`
			} `json:"shortcuts"`
			Widgets []struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"widgets"`
			System struct {
				UptimeMinutes int    `json:"uptimeMinutes"`
				ServerTime    string `json:"serverTime"`
				Goroutines    int    `json:"goroutines"`
				CPUCores      int    `json:"cpuCores"`
			} `json:"system"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.Days != 7 || len(response.Data.OperationPoints) != 7 {
		t.Fatalf("days=%d points=%d, want 7", response.Data.Days, len(response.Data.OperationPoints))
	}
	if len(response.Data.Metrics) != 4 || response.Data.Metrics[0].Key != "sessions" || response.Data.Metrics[0].LabelKey != "system.dashboard.metric.sessions" {
		t.Fatalf("unexpected metrics: %s", w.Body)
	}
	foundDownload := false
	for _, row := range response.Data.Activity {
		if row.Action == "system.file.download" {
			if row.Avatar != actor.Avatar {
				t.Fatalf("activity avatar = %q, want %q", row.Avatar, actor.Avatar)
			}
			foundDownload = row.Kind == "operation" && row.Success != nil && !*row.Success
		}
		if row.TitleKey == "" || row.Status.LabelKey == "" {
			t.Fatal("activity text was not represented by translation keys")
		}
	}
	if !foundDownload {
		t.Fatal("dashboard activity must expose the action, kind and unsuccessful result separately")
	}
	if len(response.Data.Shortcuts) == 0 {
		t.Fatal("expected quick shortcuts for superuser")
	}
	if len(response.Data.Widgets) != 1 || response.Data.Widgets[0].ID != "mock.summary" {
		t.Fatalf("widgets = %#v, want mock.summary", response.Data.Widgets)
	}
	if response.Data.System.ServerTime == "" || response.Data.System.Goroutines <= 0 || response.Data.System.CPUCores <= 0 {
		t.Fatalf("system telemetry missing: %+v", response.Data.System)
	}
}
