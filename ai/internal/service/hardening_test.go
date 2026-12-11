package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSanitizeMCPToolName(t *testing.T) {
	cases := map[string]string{
		"getUser":            "getuser",
		"ns::list__Items!":   "ns_list_items",
		"---leading.Name---": "leading.name",
		"":                   "tool",
		"!!!":                "tool",
	}
	for in, want := range cases {
		if got := sanitizeMCPToolName(in); got != want {
			t.Fatalf("sanitizeMCPToolName(%q) = %q, want %q", in, got, want)
		}
	}
	long := sanitizeMCPToolName(strings.Repeat("Ab", 40) + "_")
	if len(long) > 48 || strings.HasSuffix(long, "_") {
		t.Fatalf("unexpected sanitized long name: %q", long)
	}
}

func TestRedactAuditArguments(t *testing.T) {
	raw := json.RawMessage(`{"path":"/api/admin/administrators","body":{"username":"alice","app_key":"ak_pub","key_prefix":"sk-abc...","prompt_tokens":42,"password":"secret123","nested":{"new_password":"xyz","api_key":"sk-live-secret-1234567890"}}}`)
	out := redactAuditArguments(raw)
	if strings.Contains(out, "secret123") || strings.Contains(out, "xyz") || strings.Contains(out, "sk-live-secret-1234567890") {
		t.Fatalf("expected passwords and api_key redacted, got %s", out)
	}
	if !strings.Contains(out, `"password":"[REDACTED]"`) || !strings.Contains(out, `"new_password":"[REDACTED]"`) || !strings.Contains(out, `"api_key":"[REDACTED]"`) {
		t.Fatalf("expected [REDACTED] markers, got %s", out)
	}
	if !strings.Contains(out, `"username":"alice"`) || !strings.Contains(out, `"app_key":"ak_pub"`) || !strings.Contains(out, `"key_prefix":"sk-abc..."`) || !strings.Contains(out, `"prompt_tokens":42`) {
		t.Fatalf("expected non-secret fields preserved, got %s", out)
	}
}
