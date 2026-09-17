package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"
)

// HealthHandler TCP-dials every configured proxy host. Empty URLs are
// skipped, so a deployment without an HTTPS proxy reports the SOCKS5
// upstream only.
type HealthHandler struct {
	proxyURLs []string
	timeout   time.Duration
}

func NewHealthHandler(proxyURLs ...string) *HealthHandler {
	return &HealthHandler{
		proxyURLs: proxyURLs,
		timeout:   3 * time.Second,
	}
}

func (h *HealthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	for _, proxyURL := range h.proxyURLs {
		if proxyURL == "" {
			continue
		}
		if err := h.checkProxy(r.Context(), proxyURL); err != nil {
			slog.Error("health check failed", "error", err)
			writeHealthResponse(w, http.StatusServiceUnavailable, "unhealthy", err.Error())
			return
		}
	}

	writeHealthResponse(w, http.StatusOK, "ok", "")
}

func (h *HealthHandler) checkProxy(ctx context.Context, proxyURL string) error {
	parsed, err := url.Parse(proxyURL)
	if err != nil {
		return errors.New("invalid proxy URL")
	}

	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	d := net.Dialer{Timeout: h.timeout}
	conn, err := d.DialContext(ctx, "tcp", parsed.Host)
	if err != nil {
		return fmt.Errorf("proxy unreachable: %s", parsed.Host)
	}
	conn.Close()

	return nil
}

func writeHealthResponse(w http.ResponseWriter, status int, statusText, detail string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	resp := map[string]string{"status": statusText}
	if detail != "" {
		resp["details"] = detail
	}
	json.NewEncoder(w).Encode(resp)
}
