# AGENTS.md

## Repository overview

`tokenbel-proxy` — a Go HTTP service that proxies outbound GET requests through a SOCKS5 proxy with TLS client fingerprinting. The entire application lives in `src/`.

## Where to work

```text
tbel_proxy/
├── src/                  # Go module root (cd here for all Go commands)
│   ├── main.go           # Server startup, middleware wiring, graceful shutdown
│   ├── handler/          # HTTP handlers, middleware, auth, URL parsing + tests
│   ├── client/           # SOCKS5/TLS upstream client with local DNS resolver
│   ├── config/           # Env-backed config loader (TOKENBEL_PROXY_*) + tests
│   ├── response/         # JSON error response helpers
│   ├── Dockerfile        # Multi-stage build (golang:alpine → alpine)
│   └── README.md         # Full API docs and deployment guide
├── ARCHITECTURE.md       # System architecture, invariants, request flow
├── .gitignore
└── LICENSE               # MIT
```

## Architecture and boundaries

- `src/` is the Go module root (`module tokenbel-proxy` in `go.mod`). All `go` commands must run from `src/`.
- `main.go` wires middleware in order: `RequestIDMiddleware → RateLimitMiddleware → ProxyHandler`. The `/health` route bypasses all proxy middleware.
- `handler.ProxyHandler` owns request validation, auth, HTTPS enforcement, domain allowlist, URL parsing, and error classification. It depends on a `upstreamClient` interface — tests inject a stub.
- `handler.HealthHandler` TCP-dials the SOCKS5 proxy to check reachability. Returns 200/503.
- `handler.RateLimitMiddleware` wraps `golang.org/x/time/rate` with per-IP tracking and a background cleanup goroutine.
- `handler.RequestIDMiddleware` generates or forwards `X-Request-ID`.
- `client.Client` wraps `bogdanfinn/tls-client` with a custom `localDNSProxyDialer` that resolves hostnames to IPv4 locally before SOCKS5 connect.
- `config.Load()` reads env vars at startup using `envInt`/`envBool`/`envFloat`/`envString`/`envCSV` helpers; `main.go` fatals if `TOKENBEL_PROXY_SOCKS5_URL` or `TOKENBEL_PROXY_BEARER_TOKEN` are empty.
- `response` package produces a fixed JSON error shape: `{"error":"...","message":"...","details":"..."}`.
- All logging uses `log/slog` (structured JSON).

## Change rules

- All Go commands (`go test`, `go build`, `go vet`) run from `src/`.
- Tests live alongside source (`*_test.go`). Run `go test ./...` from `src/`.
- Auth, URL parsing, and error-mapping changes must stay aligned with `README.md` and `ARCHITECTURE.md`.
- This is internet-exposed proxy code — URL parsing and header handling changes can become security issues. Check for SSRF and header-injection vectors.
- `client/socks5.go` uses a custom SOCKS5 dialer that does local DNS resolution. Changing the dialer or proxy URL normalization affects the SOCKS5 handshake behavior.
- `NewProxyHandler` signature is `(c upstreamClient, bearerToken string, timeout time.Duration, allowedDomains []string)`. Changes here ripple to `main.go` and all handler tests.

## Validation

```bash
cd src && go test ./...
cd src && go vet ./...
cd src && go build ./...
```

## Key docs

- `ARCHITECTURE.md` — system architecture, component boundaries, invariants, request flow
- `README.md` — API contract, configuration, Docker usage, testing guide
- `src/handler/AGENTS.md` — handler-local guidance (middleware chain, testing patterns)
- `src/handler/proxy_test.go` — covered scenarios: auth, missing target, invalid method, timeout, bad gateway, 429, header forwarding, HTTPS enforcement, domain allowlist

## Repository-specific gotchas

- The repo root is `tbel_proxy/`, but the Go module root is `tbel_proxy/src/`. Always `cd src` before running Go tooling.
- The `/proxy` route and `/socks5` route point to the same handler. Both accept `url` and `target` query params.
- `client/socks5.go` uses `fhttp` (not stdlib `net/http`) for upstream requests due to `tls-client` requiring it. Header types differ between inbound (`net/http`) and outbound (`fhttp`).
- Only HTTPS targets are accepted — `parseTarget()` rejects `http://` with 400.
- Rate limiter cleanup goroutine runs every 3min, evicts after 10min idle — no stop mechanism (acceptable for long-running server).
- `config.Load()` now parses all env vars documented in README (including `TOKENBEL_PROXY_PORT` and `TOKENBEL_PROXY_TIMEOUT`).
