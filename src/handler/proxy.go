package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"tokenbel-proxy/client"
	"tokenbel-proxy/response"
)

type upstreamClient interface {
	Do(ctx context.Context, req *client.UpstreamRequest) (*client.UpstreamResponse, error)
}

type ProxyHandler struct {
	client         upstreamClient
	bearerToken    string
	timeout        time.Duration
	allowedDomains []string
}

func NewProxyHandler(c upstreamClient, bearerToken string, timeout time.Duration, allowedDomains []string) *ProxyHandler {
	return &ProxyHandler{
		client:         c,
		bearerToken:    bearerToken,
		timeout:        timeout,
		allowedDomains: allowedDomains,
	}
}

func (h *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	logger := slog.With("request_id", getRequestID(r), "remote", r.RemoteAddr)
	logger.Info("proxy request start", "method", r.Method, "path", r.URL.Path)

	if !h.isAuthorized(r) {
		logger.Warn("proxy request unauthorized")
		response.NewErrorResponse("unauthorized", "invalid or missing bearer token", "").
			Write(w, http.StatusUnauthorized)
		return
	}

	targetURL, method, err := h.parseTarget(r)
	if err != nil {
		logger.Warn("proxy request bad input", "error", err)
		response.NewErrorResponse("bad_request", err.Error(), "").Write(w, http.StatusBadRequest)
		return
	}

	if !h.isDomainAllowed(targetURL) {
		logger.Warn("proxy request domain not allowed", "target", targetURL)
		response.NewErrorResponse("forbidden", "target domain not allowed", "").Write(w, http.StatusForbidden)
		return
	}

	preparedHeaders := cloneInboundHeaders(r.Header)
	logger.Info("proxy request upstream dispatch", "method", method, "target", targetURL, "headers", headersForLog(preparedHeaders))

	req := &client.UpstreamRequest{
		Method:  method,
		URL:     targetURL,
		Headers: preparedHeaders,
		Body:    nil,
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	upstreamResp, err := h.client.Do(ctx, req)
	if err != nil {
		logger.Error("proxy request upstream error", "target", targetURL, "error", err)
		h.writeProxyError(w, err)
		return
	}

	if upstreamResp.StatusCode == http.StatusForbidden || upstreamResp.StatusCode == http.StatusTooManyRequests {
		logger.Warn("proxy request upstream rejected", "target", targetURL, "status", upstreamResp.StatusCode)
		reason := strings.TrimSpace(string(upstreamResp.Body))
		reason = truncate(reason, 600)
		response.NewErrorResponse("upstream_rejected", "upstream returned anti-bot status", reason).
			Write(w, upstreamResp.StatusCode)
		return
	}

	copyResponseHeaders(w.Header(), upstreamResp.Headers)
	w.WriteHeader(upstreamResp.StatusCode)
	_, _ = w.Write(upstreamResp.Body)
	logger.Info("proxy request success", "target", targetURL, "status", upstreamResp.StatusCode, "bytes", len(upstreamResp.Body))
}

func (h *ProxyHandler) isAuthorized(r *http.Request) bool {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	return authHeader == "Bearer "+h.bearerToken
}

func (h *ProxyHandler) isDomainAllowed(targetURL string) bool {
	if len(h.allowedDomains) == 0 {
		return true
	}
	parsed, err := url.Parse(targetURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, domain := range h.allowedDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func (h *ProxyHandler) parseTarget(r *http.Request) (string, string, error) {
	query := r.URL.Query()

	rawTarget := strings.TrimSpace(query.Get("url"))
	if rawTarget == "" {
		rawTarget = strings.TrimSpace(query.Get("target"))
		if rawTarget != "" {
			rawTarget = "https://" + strings.TrimLeft(rawTarget, "/")
		}
	}

	if rawTarget == "" {
		return "", "", errors.New("missing url parameter")
	}

	if !strings.HasPrefix(strings.ToLower(rawTarget), "http://") && !strings.HasPrefix(strings.ToLower(rawTarget), "https://") {
		rawTarget = "https://" + strings.TrimLeft(rawTarget, "/")
	}

	parsedTarget, err := url.Parse(rawTarget)
	if err != nil || parsedTarget.Host == "" {
		return "", "", fmt.Errorf("invalid url parameter: %s", rawTarget)
	}

	if parsedTarget.Scheme != "https" {
		return "", "", fmt.Errorf("only HTTPS targets are allowed, got scheme: %s", parsedTarget.Scheme)
	}

	method := strings.ToUpper(strings.TrimSpace(query.Get("method")))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet {
		return "", "", errors.New("invalid method, only GET supported")
	}

	forwardQuery := parsedTarget.Query()
	for key, values := range query {
		switch strings.ToLower(key) {
		case "url", "target", "method", "data_type":
			continue
		}
		for _, value := range values {
			forwardQuery.Add(key, value)
		}
	}
	parsedTarget.RawQuery = forwardQuery.Encode()

	return parsedTarget.String(), method, nil
}

func (h *ProxyHandler) writeProxyError(w http.ResponseWriter, err error) {
	errMessage := err.Error()
	if strings.Contains(strings.ToLower(errMessage), "connection not allowed by ruleset") {
		response.NewErrorResponse("proxy_ruleset_block", "proxy rejected connection by ruleset", errMessage).
			Write(w, http.StatusBadGateway)
		return
	}

	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		response.NewErrorResponse("gateway_timeout", "target endpoint timeout", errMessage).
			Write(w, http.StatusGatewayTimeout)
		return
	}

	response.NewErrorResponse("bad_gateway", "proxy connection failed", errMessage).
		Write(w, http.StatusBadGateway)
}

func cloneInboundHeaders(in http.Header) http.Header {
	cloned := make(http.Header, len(in))
	for key, values := range in {
		if strings.EqualFold(key, "Authorization") {
			continue
		}
		copied := make([]string, len(values))
		copy(copied, values)
		cloned[key] = copied
	}
	return cloned
}

func copyResponseHeaders(dst, src http.Header) {
	for key, values := range src {
		if shouldSkipResponseHeader(key) {
			continue
		}
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

func shouldSkipResponseHeader(key string) bool {
	lowerKey := strings.ToLower(key)
	switch lowerKey {
	case "content-length", "transfer-encoding", "content-encoding", "connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te", "trailer", "upgrade":
		return true
	default:
		return false
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func headersForLog(headers http.Header) string {
	if len(headers) == 0 {
		return "{}"
	}

	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		values := headers.Values(key)
		if len(values) == 0 {
			parts = append(parts, fmt.Sprintf("%s=[]", key))
			continue
		}

		safeValues := make([]string, 0, len(values))
		for _, value := range values {
			if strings.EqualFold(key, "authorization") {
				safeValues = append(safeValues, "***")
				continue
			}
			safeValues = append(safeValues, value)
		}

		parts = append(parts, fmt.Sprintf("%s=%q", key, safeValues))
	}

	return "{" + strings.Join(parts, ", ") + "}"
}
