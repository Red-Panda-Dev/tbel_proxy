package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"
)

type HealthHandler struct {
	proxyURL string
	timeout  time.Duration
}

func NewHealthHandler(proxyURL string) *HealthHandler {
	return &HealthHandler{
		proxyURL: proxyURL,
		timeout:  3 * time.Second,
	}
}

func (h *HealthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.proxyURL == "" {
		writeHealthResponse(w, http.StatusOK, "ok", "")
		return
	}

	parsed, err := url.Parse(h.proxyURL)
	if err != nil {
		slog.Error("health check invalid proxy URL", "error", err)
		writeHealthResponse(w, http.StatusServiceUnavailable, "unhealthy", "invalid proxy URL")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	d := net.Dialer{Timeout: h.timeout}
	conn, err := d.DialContext(ctx, "tcp", parsed.Host)
	if err != nil {
		slog.Error("health check proxy unreachable", "proxy", parsed.Host, "error", err)
		writeHealthResponse(w, http.StatusServiceUnavailable, "unhealthy", "proxy unreachable")
		return
	}
	conn.Close()

	writeHealthResponse(w, http.StatusOK, "ok", "")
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
