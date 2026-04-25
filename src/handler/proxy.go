package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"tokenbel-proxy/client"
	"tokenbel-proxy/response"
)

type upstreamClient interface {
	Do(ctx context.Context, req *client.UpstreamRequest) (*client.UpstreamResponse, error)
}

type ProxyHandler struct {
	client      upstreamClient
	bearerToken string
}

func NewProxyHandler(c upstreamClient, bearerToken string) *ProxyHandler {
	return &ProxyHandler{client: c, bearerToken: bearerToken}
}

func (h *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	log.Printf("proxy request start method=%s path=%s query=%q remote=%s", r.Method, r.URL.Path, r.URL.RawQuery, r.RemoteAddr)

	if !h.isAuthorized(r) {
		log.Printf("proxy request unauthorized path=%s remote=%s", r.URL.Path, r.RemoteAddr)
		response.NewErrorResponse("unauthorized", "invalid or missing bearer token", "").
			Write(w, http.StatusUnauthorized)
		return
	}

	targetURL, method, err := h.parseTarget(r)
	if err != nil {
		log.Printf("proxy request bad_input path=%s remote=%s err=%q", r.URL.Path, r.RemoteAddr, err.Error())
		response.NewErrorResponse("bad_request", err.Error(), "").Write(w, http.StatusBadRequest)
		return
	}

	preparedHeaders := cloneInboundHeaders(r.Header)
	log.Printf("proxy request upstream_dispatch method=%s target=%s remote=%s headers=%s", method, targetURL, r.RemoteAddr, headersForLog(preparedHeaders))

	req := &client.UpstreamRequest{
		Method:  method,
		URL:     targetURL,
		Headers: preparedHeaders,
		Body:    nil,
	}

	upstreamResp, err := h.client.Do(r.Context(), req)
	if err != nil {
		log.Printf("proxy request upstream_error target=%s remote=%s err=%q", targetURL, r.RemoteAddr, err.Error())
		h.writeProxyError(w, err)
		return
	}

	if upstreamResp.StatusCode == http.StatusForbidden || upstreamResp.StatusCode == http.StatusTooManyRequests {
		log.Printf("proxy request upstream_rejected target=%s status=%d remote=%s", targetURL, upstreamResp.StatusCode, r.RemoteAddr)
		reason := strings.TrimSpace(string(upstreamResp.Body))
		reason = truncate(reason, 600)
		response.NewErrorResponse("upstream_rejected", "upstream returned anti-bot status", reason).
			Write(w, upstreamResp.StatusCode)
		return
	}

	copyResponseHeaders(w.Header(), upstreamResp.Headers)
	w.WriteHeader(upstreamResp.StatusCode)
	_, _ = w.Write(upstreamResp.Body)
	log.Printf("proxy request success target=%s status=%d bytes=%d remote=%s", targetURL, upstreamResp.StatusCode, len(upstreamResp.Body), r.RemoteAddr)
}

func (h *ProxyHandler) isAuthorized(r *http.Request) bool {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	return authHeader == "Bearer "+h.bearerToken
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
