package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNotConfigured_Returns503WithStructuredError(t *testing.T) {
	h := NewNotConfiguredHandler("/https", "TOKENBEL_PROXY_HTTPS_URL")
	req := httptest.NewRequest(http.MethodGet, "/https?target=example.com&method=get", nil)
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected %d, got %d", http.StatusServiceUnavailable, rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "endpoint_not_configured") {
		t.Fatalf("expected endpoint_not_configured, got %s", body)
	}
	if !strings.Contains(body, "TOKENBEL_PROXY_HTTPS_URL") {
		t.Fatalf("expected env var hint, got %s", body)
	}
}
