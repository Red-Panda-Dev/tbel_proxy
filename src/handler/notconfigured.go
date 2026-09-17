package handler

import (
	"log/slog"
	"net/http"

	"tokenbel-proxy/response"
)

// NewNotConfiguredHandler returns a handler for proxy routes whose upstream
// proxy URL is not set. It responds 503 with a structured error so callers
// can distinguish "route disabled on this deployment" from upstream
// failures.
func NewNotConfiguredHandler(route, envVar string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger := slog.With("request_id", getRequestID(r), "route", route)
		logger.Warn("proxy route not configured")
		response.NewErrorResponse("endpoint_not_configured", "upstream proxy for this route is not configured", "set "+envVar).
			Write(w, http.StatusServiceUnavailable)
	})
}
