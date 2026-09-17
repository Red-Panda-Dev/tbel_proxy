package handler

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth_ReturnsOKWhenProxyReachable(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	h := NewHealthHandler("socks5://" + listener.Addr().String())
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected %d, got %d", http.StatusOK, rr.Code)
	}
	body := rr.Body.String()
	if !contains(body, `"status":"ok"`) {
		t.Fatalf("expected status ok, got %s", body)
	}
}

func TestHealth_Returns503WhenProxyUnreachable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	h := NewHealthHandler("socks5://" + addr)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected %d, got %d", http.StatusServiceUnavailable, rr.Code)
	}
	body := rr.Body.String()
	if !contains(body, `"status":"unhealthy"`) {
		t.Fatalf("expected status unhealthy, got %s", body)
	}
}

func TestHealth_ReturnsOKWhenNoProxyURL(t *testing.T) {
	h := NewHealthHandler("")
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected %d, got %d", http.StatusOK, rr.Code)
	}
}

func TestHealth_ChecksAllConfiguredProxies(t *testing.T) {
	l1, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l1.Close()
	l2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	h := NewHealthHandler("socks5://"+l1.Addr().String(), "http://"+l2.Addr().String())
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected %d while both proxies are up, got %d", http.StatusOK, rr.Code)
	}

	l2.Close()
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected %d when second proxy is down, got %d", http.StatusServiceUnavailable, rr.Code)
	}
	if !contains(rr.Body.String(), "unhealthy") {
		t.Fatalf("expected unhealthy status in body, got %s", rr.Body.String())
	}
}

func TestHealth_SkipsEmptyProxyURLs(t *testing.T) {
	h := NewHealthHandler("", "")
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected %d, got %d", http.StatusOK, rr.Code)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsStr(s, substr))
}

func containsStr(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
