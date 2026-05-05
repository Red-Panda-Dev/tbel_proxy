package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestID_GeneratesWhenMissing(t *testing.T) {
	var capturedID string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = getRequestID(r)
		w.WriteHeader(http.StatusOK)
	})

	wrapped := RequestIDMiddleware(inner)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	wrapped.ServeHTTP(rr, req)

	if capturedID == "" {
		t.Fatal("expected request ID to be generated")
	}
	if got := rr.Header().Get("X-Request-ID"); got != capturedID {
		t.Fatalf("expected X-Request-ID=%s, got %s", capturedID, got)
	}
	if got := len(capturedID); got != 32 {
		t.Fatalf("expected 32-char hex ID, got %d chars", got)
	}
}

func TestRequestID_ForwardsExisting(t *testing.T) {
	var capturedID string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = getRequestID(r)
		w.WriteHeader(http.StatusOK)
	})

	wrapped := RequestIDMiddleware(inner)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-ID", "existing-id-123")
	rr := httptest.NewRecorder()

	wrapped.ServeHTTP(rr, req)

	if capturedID != "existing-id-123" {
		t.Fatalf("expected existing-id-123, got %s", capturedID)
	}
	if got := rr.Header().Get("X-Request-ID"); got != "existing-id-123" {
		t.Fatalf("expected X-Request-ID=existing-id-123, got %s", got)
	}
}
