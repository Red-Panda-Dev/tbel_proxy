package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

type timeoutStub struct {
	req *client.UpstreamRequest
}

func (s *timeoutStub) Do(ctx context.Context, req *client.UpstreamRequest) (*client.UpstreamResponse, error) {
	s.req = req
	<-ctx.Done()
	return nil, ctx.Err()
}

func newTestHandler(stub upstreamClient) *ProxyHandler {
	return NewProxyHandler(stub, "secret-token", 60*time.Second, nil)
}

func TestServeHTTP_UnauthorizedWhenMissingHeader(t *testing.T) {
	h := newTestHandler(&stubUpstreamClient{})
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=get", nil)
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected %d, got %d", http.StatusUnauthorized, rr.Code)
	}
}

func TestServeHTTP_BadRequestWhenURLMissing(t *testing.T) {
	h := newTestHandler(&stubUpstreamClient{})
	req := httptest.NewRequest(http.MethodGet, "/proxy?method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected %d, got %d", http.StatusBadRequest, rr.Code)
	}
}

func TestServeHTTP_BadRequestWhenMethodInvalid(t *testing.T) {
	h := newTestHandler(&stubUpstreamClient{})
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=post", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected %d, got %d", http.StatusBadRequest, rr.Code)
	}
}

func TestServeHTTP_BadGatewayOnProxyError(t *testing.T) {
	h := newTestHandler(&stubUpstreamClient{err: errors.New("proxy refused")})
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadGateway {
		t.Fatalf("expected %d, got %d", http.StatusBadGateway, rr.Code)
	}
}

func TestServeHTTP_HandlesUpstream429(t *testing.T) {
	h := newTestHandler(&stubUpstreamClient{resp: &client.UpstreamResponse{
		StatusCode: http.StatusTooManyRequests,
		Headers:    http.Header{"Content-Type": []string{"application/json"}},
		Body:       []byte(`{"challenge":"bot"}`),
	}})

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
	h := newTestHandler(stub)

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

func TestServeHTTP_RejectsHTTPTarget(t *testing.T) {
	h := newTestHandler(&stubUpstreamClient{})
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=http://example.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected %d, got %d", http.StatusBadRequest, rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "only HTTPS") {
		t.Fatalf("expected HTTPS-only error, got %s", rr.Body.String())
	}
}

func TestServeHTTP_RejectsDisallowedDomain(t *testing.T) {
	h := NewProxyHandler(&stubUpstreamClient{resp: &client.UpstreamResponse{
		StatusCode: http.StatusOK,
		Body:       []byte(`ok`),
	}}, "secret-token", 60*time.Second, []string{"allowed.com"})

	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://blocked.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected %d, got %d", http.StatusForbidden, rr.Code)
	}
}

func TestServeHTTP_AllowsDomainInAllowlist(t *testing.T) {
	stub := &stubUpstreamClient{resp: &client.UpstreamResponse{
		StatusCode: http.StatusOK,
		Body:       []byte(`ok`),
	}}
	h := NewProxyHandler(stub, "secret-token", 60*time.Second, []string{"allowed.com"})

	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://allowed.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected %d, got %d", http.StatusOK, rr.Code)
	}
}

func TestServeHTTP_AllowsSubdomainInAllowlist(t *testing.T) {
	stub := &stubUpstreamClient{resp: &client.UpstreamResponse{
		StatusCode: http.StatusOK,
		Body:       []byte(`ok`),
	}}
	h := NewProxyHandler(stub, "secret-token", 60*time.Second, []string{"allowed.com"})

	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://sub.allowed.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected %d, got %d", http.StatusOK, rr.Code)
	}
}

func TestServeHTTP_TimeoutReturns504(t *testing.T) {
	h := NewProxyHandler(&timeoutStub{}, "secret-token", 50*time.Millisecond, nil)

	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected %d, got %d", http.StatusGatewayTimeout, rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "gateway_timeout") {
		t.Fatalf("expected gateway_timeout, got %s", rr.Body.String())
	}
}

func TestServeHTTP_RequestIDInResponse(t *testing.T) {
	h := newTestHandler(&stubUpstreamClient{resp: &client.UpstreamResponse{
		StatusCode: http.StatusOK,
		Body:       []byte(`ok`),
	}})

	wrapped := RequestIDMiddleware(h)
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()

	wrapped.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected %d, got %d", http.StatusOK, rr.Code)
	}
	if rid := rr.Header().Get("X-Request-ID"); rid == "" {
		t.Fatal("expected X-Request-ID header in response")
	}
}

func TestServeHTTP_RequestIDForwardedFromRequest(t *testing.T) {
	h := newTestHandler(&stubUpstreamClient{resp: &client.UpstreamResponse{
		StatusCode: http.StatusOK,
		Body:       []byte(`ok`),
	}})

	wrapped := RequestIDMiddleware(h)
	req := httptest.NewRequest(http.MethodGet, "/proxy?url=https://example.com/a&method=get", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("X-Request-ID", "custom-id-123")
	rr := httptest.NewRecorder()

	wrapped.ServeHTTP(rr, req)

	if rid := rr.Header().Get("X-Request-ID"); rid != "custom-id-123" {
		t.Fatalf("expected X-Request-ID=custom-id-123, got %s", rid)
	}
}
