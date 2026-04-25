# AGENTS.md

## Scope

Go module root for `tokenbel-proxy`. Standalone HTTP service that forwards outbound GET requests through a SOCKS5 proxy with TLS client fingerprinting.

## What lives here

```text
src/
├── main.go           # Server startup, route registration, graceful shutdown
├── handler/          # /proxy + /socks5 request handling, auth, URL parsing + tests
│   ├── proxy.go      # ProxyHandler: auth check → parse target → upstream → respond
│   └── proxy_test.go # Stub-based unit tests for all error paths and success
├── client/           # SOCKS5 upstream client with local DNS resolver
│   └── socks5.go     # TLS client wrapper, custom dialer, profile mapping
├── config/           # Env-backed config loader
│   └── config.go     # Reads TOKENBEL_PROXY_* env vars
├── response/         # JSON error response helpers
│   └── error.go      # ErrorResponse struct with Write() helper
├── Dockerfile        # Multi-stage: golang:alpine → alpine
├── go.mod / go.sum   # Dependencies (tls-client, fhttp, x/net)
└── README.md         # API docs, config reference, Docker guide
```

## Local boundaries and invariants

- `main.go` registers `/proxy`, `/socks5`, and `/health`. Both proxy routes use the same `ProxyHandler`.
- Auth: `Authorization: Bearer <token>` must match `TOKENBEL_PROXY_BEARER_TOKEN`.
- URL resolution: `url` param used as-is; `target` param gets `https://` prepended. Extra query params (except `url`, `target`, `method`, `data_type`) are forwarded to upstream.
- Method: only `GET` allowed (case-insensitive). Empty `method` defaults to GET.
- Upstream 403/429 responses are intercepted and returned as `upstream_rejected` error shape.
- Hop-by-hop response headers (`Content-Length`, `Transfer-Encoding`, `Content-Encoding`, etc.) are stripped before forwarding.
- `client.upstreamClient` interface enables test stubs in `handler/proxy_test.go`.

## Safe change rules

- Auth, URL parsing, and error-mapping changes must stay aligned with `README.md`.
- Update `handler/proxy_test.go` when changing routing, auth, parsing, or error classification.
- `client/socks5.go` mixes `net/http` and `fhttp` types — inbound headers are `net/http.Header`, outbound use `fhttp.Header`. Do not swap them.
- The custom `localDNSProxyDialer` resolves hostnames to IPv4 locally before SOCKS5 connect. Changes here affect how the SOCKS5 handshake encodes the target address.
- Treat this as internet-exposed proxy code — URL parsing and header changes can introduce SSRF or header-injection vulnerabilities.

## Validation

```bash
go test ./...
go vet ./...
go build ./...
```

## Nearby docs

- `README.md` — full API contract, env config table, Docker instructions
- `handler/proxy_test.go` — test cases covering auth, missing target, invalid method, timeout, bad gateway, 429, header forwarding
