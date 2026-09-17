# AGENTS.md

## Scope

HTTP handler layer for `tokenbel-proxy`. Contains all request routing, middleware, authentication, URL parsing, upstream dispatch, and error classification logic.

## What lives here

```text
handler/
├── proxy.go            # ProxyHandler: auth → parse → allowlist check → upstream → respond
├── proxy_test.go       # Stub-based tests: auth, parsing, errors, HTTPS, allowlist, timeout
├── notconfigured.go    # 503 stub for proxy routes without an upstream proxy URL
├── notconfigured_test.go # Tests: 503 status, structured error, env hint
├── health.go           # HealthHandler: TCP-dials every configured proxy, returns 200/503
├── health_test.go      # Tests: reachable, unreachable, no proxy configured, multiple proxies
├── ratelimit.go        # RateLimitMiddleware: per-IP limiter with cleanup goroutine
├── ratelimit_test.go   # Tests: under/over limit, separate IPs
├── requestid.go        # RequestIDMiddleware: generate or forward X-Request-ID
└── requestid_test.go   # Tests: generation, forwarding
```

## Middleware chain

Applied in `main.go` in this order (outermost first), identically for the `/socks5`+`/proxy` chain and the `/https` chain (one shared rate-limiter instance):

1. `RequestIDMiddleware` — sets/forwards `X-Request-ID` via `getRequestID(r)`
2. `RateLimitMiddleware` — per-IP rate limiting (skipped if `TOKENBEL_PROXY_RATE_LIMIT` is 0)
3. `ProxyHandler` — auth, parse, upstream dispatch, response relay (or `NewNotConfiguredHandler` on `/https` without `TOKENBEL_PROXY_HTTPS_URL`)

The `/health` route is wired directly to `HealthHandler` and bypasses all middleware.

## Local boundaries and invariants

- `ProxyHandler` depends on `upstreamClient` interface only — never imports `client` package directly (except for types `UpstreamRequest`/`UpstreamResponse`).
- `NewProxyHandler(c upstreamClient, bearerToken string, timeout time.Duration, allowedDomains []string)` — signature changes ripple to `main.go` and all tests.
- Tests inject `stubUpstreamClient` to test error paths without a real SOCKS5 proxy.
- `parseTarget()` enforces HTTPS-only. Changing this affects security posture.
- `isDomainAllowed()` does subdomain matching. Allowlist is lowercased at load time by `config.envCSV`; it applies to all proxy routes.
- `RateLimitMiddleware` spawns a background cleanup goroutine (3min interval, 10min eviction). No stop mechanism — acceptable for long-running server.
- `writeProxyError()` maps: `context.DeadlineExceeded`/timeout → 504, "ruleset" → 502, everything else → 502.
- Response header `Retry-After: 1` is set on 429 responses.

## Testing patterns

- All tests use `httptest.NewRecorder` and `httptest.NewRequest`.
- `stubUpstreamClient` in `proxy_test.go` implements `upstreamClient` with configurable `Do` function.
- Rate limiter tests use short burst windows and high rates for determinism.
- Health tests use a real TCP listener to simulate proxy reachability; `NewHealthHandler` is variadic — pass one URL for SOCKS5-only, two for SOCKS5+HTTPS.

## Safe change rules

- Adding a new error path in `writeProxyError()` must be paired with a test case in `proxy_test.go`.
- Adding middleware requires updating the chain order in `main.go` — document the new order here.
- Do not import the concrete `client.Client` type in this package — use the `upstreamClient` interface.
- Header handling changes (cloneInboundHeaders, copyResponseHeaders) are SSRF/header-injection surface — review carefully.

## Nearby docs

- `../README.md` — API contract, error response shape
- `../../ARCHITECTURE.md` — request flow diagram, invariants
