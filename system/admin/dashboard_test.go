package admin_test

import (
	"encoding/json"
	"testing"
)

func TestDashboardReturnsTranslationKeysAndNumbers(t *testing.T) {
	fixture := newUploadTest(t)
	w := fixture.request("GET", "/system/dashboard", nil, "", "valid")
	fixture.expect(w, 200)
	var response struct {
		Data struct {
			Metrics []struct {
				LabelKey string
				Value    int
			}
			Activity []struct {
				TitleKey string
				Status   struct{ LabelKey string }
			}
			System struct {
				UptimeMinutes int
				ServerTime    string
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data.Metrics) != 4 || response.Data.Metrics[0].LabelKey != "system.dashboard.admins" {
		t.Fatalf("dashboard did not return metric keys: %s", w.Body)
	}
	for _, row := range response.Data.Activity {
		if row.TitleKey == "" || row.Status.LabelKey == "" {
			t.Fatal("activity text was not represented by translation keys")
		}
	}
	if response.Data.System.ServerTime == "" {
		t.Fatal("server timestamp missing")
	}
}
