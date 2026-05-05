package handler

import (
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
	"tokenbel-proxy/response"
)

type ipLimiter struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type rateLimitMiddleware struct {
	next     http.Handler
	limiters sync.Map
	rl       rate.Limit
	burst    int
}

func NewRateLimitMiddleware(burst int, r float64) func(http.Handler) http.Handler {
	m := &rateLimitMiddleware{
		rl:    rate.Limit(r),
		burst: burst,
	}
	go m.cleanup()
	return func(next http.Handler) http.Handler {
		m.next = next
		return m
	}
}

func (m *rateLimitMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ip := extractIP(r)

	val, ok := m.limiters.Load(ip)
	if !ok {
		val = &ipLimiter{
			limiter: rate.NewLimiter(m.rl, m.burst),
		}
		m.limiters.Store(ip, val)
	}

	il := val.(*ipLimiter)
	il.lastSeen = time.Now()

	if !il.limiter.Allow() {
		slog.Warn("rate limit exceeded", "ip", ip, "path", r.URL.Path)
		w.Header().Set("Retry-After", "1")
		response.NewErrorResponse("rate_limited", "too many requests", "").Write(w, http.StatusTooManyRequests)
		return
	}

	m.next.ServeHTTP(w, r)
}

func (m *rateLimitMiddleware) cleanup() {
	ticker := time.NewTicker(3 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		m.limiters.Range(func(key, value any) bool {
			il := value.(*ipLimiter)
			if now.Sub(il.lastSeen) > 10*time.Minute {
				m.limiters.Delete(key)
			}
			return true
		})
	}
}

func extractIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if ip := strings.TrimSpace(strings.Split(xff, ",")[0]); ip != "" {
			return ip
		}
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}
