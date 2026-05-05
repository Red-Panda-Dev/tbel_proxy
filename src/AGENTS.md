# AGENTS.md

## Scope

Go module root for `tokenbel-proxy`. Standalone HTTP service that forwards outbound GET requests through a SOCKS5 proxy with TLS client fingerprinting.

## What lives here

```text
src/
├── main.go             # Server startup, middleware wiring, graceful shutdown
├── handler/            # HTTP handlers, middleware, auth, URL parsing + tests
├── client/             # SOCKS5/TLS upstream client with local DNS resolver
│   └── socks5.go       # TLS client wrapper, custom dialer, profile mapping
├── config/             # Env-backed config loader + tests
│   ├── config.go       # Reads TOKENBEL_PROXY_* env vars
│   └── config_test.go  # Tests for envInt/envBool/envFloat/envString/envCSV
├── response/           # JSON error response helpers
│   └── error.go        # ErrorResponse struct with Write() helper
├── Dockerfile          # Multi-stage: golang:alpine → alpine
├── go.mod / go.sum     # Dependencies (tls-client, fhttp, x/net, x/time)
└── README.md           # API docs, config reference, Docker guide
```

## Local boundaries and invariants

- `main.go` wires middleware: `RequestIDMiddleware → RateLimitMiddleware → ProxyHandler`. `/health` bypasses the proxy middleware chain.
- Per-request timeout: `context.WithTimeout(r.Context(), h.timeout)` in `ProxyHandler.ServeHTTP`.
- Server timeouts: `ReadTimeout=30s`, `WriteTimeout=timeout+10s`.
- Only HTTPS upstream targets are allowed. `parseTarget()` rejects `http://` with 400.
- Domain allowlist (if configured): exact match or subdomain match (`host == domain || HasSuffix(host, "."+domain)`).
- Upstream 403/429 responses are intercepted and returned as `upstream_rejected` error shape.
- Hop-by-hop response headers are stripped before forwarding.
- `client.upstreamClient` interface enables test stubs — `handler` never imports `client` directly except for types.
- `client/socks5.go` mixes `net/http` and `fhttp` types — inbound headers are `net/http.Header`, outbound use `fhttp.Header`. Do not swap them.
- `config.Load()` is called once at startup. Required env vars (`TOKENBEL_PROXY_SOCKS5_URL`, `TOKENBEL_PROXY_BEARER_TOKEN`) cause fatal exit if empty.

## Safe change rules

- Auth, URL parsing, and error-mapping changes must stay aligned with `README.md`.
- Update `handler/proxy_test.go` when changing routing, auth, parsing, or error classification.
- The custom `localDNSProxyDialer` resolves hostnames to IPv4 locally before SOCKS5 connect. Changes here affect how the SOCKS5 handshake encodes the target address.
- Treat this as internet-exposed proxy code — URL parsing and header changes can introduce SSRF or header-injection vulnerabilities.
- `NewProxyHandler` signature changes ripple to `main.go` and all handler tests.

## Validation

```bash
go test ./...
go vet ./...
go build ./...
```

## Nearby docs

- `README.md` — full API contract, env config table, Docker instructions
- `handler/AGENTS.md` — handler-local guidance (middleware chain, testing patterns)
- `handler/proxy_test.go` — test cases covering auth, parsing, error classification, header forwarding, HTTPS, allowlist
- `../../ARCHITECTURE.md` — system architecture, invariants, request flow
