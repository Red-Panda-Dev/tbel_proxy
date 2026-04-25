package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tokenbel-proxy/client"
)

type stubUpstreamClient struct {
	resp *client.UpstreamResponse
	err  error
	req  *client.UpstreamRequest
}

func (s *stubUpstreamClient) Do(_ context.Context, req *client.UpstreamRequest) (*client.UpstreamResponse, error) {
	s.req = req
	if s.err != nil {
		return nil, s.err
	}
	return s.resp, nil
}

func TestServeHTTP_UnauthorizedWhenMissingHeader(t *testing.T) {
	h := NewProxyHandler(&stubUpstreamClient{}, "secret-token")
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=get", nil)
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected %d, got %d", http.StatusUnauthorized, rr.Code)
	}
}

func TestServeHTTP_BadRequestWhenURLMissing(t *testing.T) {
	h := NewProxyHandler(&stubUpstreamClient{}, "secret-token")
	req := httptest.NewRequest(http.MethodGet, "/proxy?method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected %d, got %d", http.StatusBadRequest, rr.Code)
	}
}

func TestServeHTTP_BadRequestWhenMethodInvalid(t *testing.T) {
	h := NewProxyHandler(&stubUpstreamClient{}, "secret-token")
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=post", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected %d, got %d", http.StatusBadRequest, rr.Code)
	}
}

func TestServeHTTP_BadGatewayOnProxyError(t *testing.T) {
	h := NewProxyHandler(&stubUpstreamClient{err: errors.New("proxy refused")}, "secret-token")
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadGateway {
		t.Fatalf("expected %d, got %d", http.StatusBadGateway, rr.Code)
	}
}

func TestServeHTTP_HandlesUpstream429(t *testing.T) {
	h := NewProxyHandler(&stubUpstreamClient{resp: &client.UpstreamResponse{
		StatusCode: http.StatusTooManyRequests,
		Headers:    http.Header{"Content-Type": []string{"application/json"}},
		Body:       []byte(`{"challenge":"bot"}`),
	}}, "secret-token")

	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("expected %d, got %d", http.StatusTooManyRequests, rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "upstream_rejected") {
		t.Fatalf("expected upstream_rejected, got %s", rr.Body.String())
	}
}

func TestServeHTTP_ForwardsQueryParamsAndHeaders(t *testing.T) {
	stub := &stubUpstreamClient{resp: &client.UpstreamResponse{
		StatusCode: http.StatusOK,
		Headers: http.Header{
			"Content-Type":     []string{"application/json"},
			"Content-Encoding": []string{"gzip"},
			"Content-Length":   []string{"999"},
		},
		Body: []byte(`{"ok":true}`),
	}}
	h := NewProxyHandler(stub, "secret-token")

	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/api?x=1&method=get&regnum=123", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("X-Request-Id", "abc-1")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected %d, got %d", http.StatusOK, rr.Code)
	}
	if stub.req == nil {
		t.Fatalf("expected upstream request to be captured")
	}
	if !strings.Contains(stub.req.URL, "regnum=123") {
		t.Fatalf("expected forwarded regnum query in URL, got %s", stub.req.URL)
	}
	if got := stub.req.Headers.Get("X-Request-Id"); got != "abc-1" {
		t.Fatalf("expected header X-Request-Id=abc-1, got %s", got)
	}
	if got := rr.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("expected Content-Type application/json, got %s", got)
	}
	if got := rr.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("expected Content-Encoding to be stripped, got %s", got)
	}
	if got := rr.Header().Get("Content-Length"); got != "" {
		t.Fatalf("expected Content-Length to be stripped, got %s", got)
	}
}
