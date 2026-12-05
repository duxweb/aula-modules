package service

import "testing"

func TestValidateFetchURLBlocksSSRF(t *testing.T) {
	blocked := []string{
		"file:///etc/passwd",
		"ftp://example.com/a.txt",
		"http://localhost/secret",
		"http://127.0.0.1:8080/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal",
		"http://192.168.1.1/router",
		"http://[::1]/local",
		"http://metadata.internal/token",
	}
	for _, raw := range blocked {
		if _, err := ValidateFetchURL(raw); err == nil {
			t.Errorf("expected URL %q to be blocked", raw)
		}
	}
	allowed := []string{
		"https://example.com/docs",
		"http://93.184.216.34/page",
	}
	for _, raw := range allowed {
		if _, err := ValidateFetchURL(raw); err != nil {
			t.Errorf("expected URL %q to be allowed, got %v", raw, err)
		}
	}
}
