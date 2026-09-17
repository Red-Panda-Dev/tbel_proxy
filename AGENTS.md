# AGENTS.md

## Repository overview

`tokenbel-proxy` — a Go HTTP service that proxies outbound GET requests through an upstream proxy with TLS client fingerprinting. Two transports: SOCKS5 (local DNS, gov.by consumers) and HTTP(S) CONNECT (remote DNS, `/https` route for anti-bot-protected sites). The entire application lives in `src/`.

## Where to work

```text
tbel_proxy/
├── src/                  # Go module root (cd here for all Go commands)
│   ├── main.go           # Server startup, middleware wiring, graceful shutdown
│   ├── handler/          # HTTP handlers, middleware, auth, URL parsing + tests
│   ├── client/           # Upstream transport: SOCKS5 (local DNS) + HTTPS CONNECT (remote DNS)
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
- `main.go` wires middleware in order: `RequestIDMiddleware → RateLimitMiddleware → ProxyHandler`, identically for the `/socks5`+`/proxy` chain and the `/https` chain; the rate-limiter instance is shared (one per-IP budget). The `/health` route bypasses all proxy middleware.
- `handler.ProxyHandler` owns request validation, auth, HTTPS enforcement, domain allowlist, URL parsing, and error classification. It depends on a `upstreamClient` interface — tests inject a stub. The same handler backs both transports.
- `handler.HealthHandler` TCP-dials every configured proxy (SOCKS5 always, HTTPS when configured). Returns 200/503.
- `handler.NewNotConfiguredHandler` serves 503 on `/https` when `TOKENBEL_PROXY_HTTPS_URL` is not set — `/socks5` keeps working.
- `handler.RateLimitMiddleware` wraps `golang.org/x/time/rate` with per-IP tracking and a background cleanup goroutine.
- `handler.RequestIDMiddleware` generates or forwards `X-Request-ID`.
- `client.Client` wraps `bogdanfinn/tls-client`. Two constructors: `NewSocks5Client` (custom `localDNSProxyDialer`, resolves hostnames to IPv4 locally before SOCKS5 connect; drops the caller's User-Agent — legacy gov.by behavior, do not change) and `NewHttpsClient` (tls-client built-in CONNECT dialer: hostname in CONNECT → remote DNS at the proxy exit; forwards the caller's User-Agent with a Chrome fallback).
- `config.Load()` reads env vars at startup using `envInt`/`envBool`/`envFloat`/`envString`/`envCSV` helpers; `main.go` fatals if `TOKENBEL_PROXY_SOCKS5_URL` or `TOKENBEL_PROXY_BEARER_TOKEN` are empty.
- `response` package produces a fixed JSON error shape: `{"error":"...","message":"...","details":"..."}`.
- All logging uses `log/slog` (structured JSON).

## Change rules

- All Go commands (`go test`, `go build`, `go vet`) run from `src/`.
- Tests live alongside source (`*_test.go`). Run `go test ./...` from `src/`.
- Auth, URL parsing, and error-mapping changes must stay aligned with `README.md` and `ARCHITECTURE.md`.
- This is internet-exposed proxy code — URL parsing and header handling changes can become security issues. Check for SSRF and header-injection vectors.
- `client/socks5.go` uses a custom SOCKS5 dialer that does local DNS resolution; `client/https.go` relies on tls-client's built-in connect dialer (remote DNS). Changing the SOCKS5 dialer or proxy URL normalization affects the SOCKS5 handshake behavior — `/socks5` behavior is load-bearing for gov.by consumers, keep it stable.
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
- `src/client/client_test.go` — constructor scheme validation (socks5 vs http/https), User-Agent forwarding rules per transport

## Repository-specific gotchas

- The repo root is `tbel_proxy/`, but the Go module root is `tbel_proxy/src/`. Always `cd src` before running Go tooling.
- The `/proxy` route and `/socks5` route point to the same handler. Both accept `url` and `target` query params; so does `/https` (contract is identical, only the transport differs).
- `/https` without `TOKENBEL_PROXY_HTTPS_URL` serves `503 endpoint_not_configured` (not 404) — callers can distinguish a disabled route from upstream failures.
- `client/socks5.go` uses `fhttp` (not stdlib `net/http`) for upstream requests due to `tls-client` requiring it. Header types differ between inbound (`net/http`) and outbound (`fhttp`).
- Only HTTPS targets are accepted — `parseTarget()` rejects `http://` with 400.
- Rate limiter cleanup goroutine runs every 3min, evicts after 10min idle — no stop mechanism (acceptable for long-running server).
- `config.Load()` now parses all env vars documented in README (including `TOKENBEL_PROXY_PORT` and `TOKENBEL_PROXY_TIMEOUT`).
