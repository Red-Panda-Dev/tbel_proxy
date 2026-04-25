# AGENTS.md

## Repository overview

`tokenbel-proxy` — a Go HTTP service that proxies outbound GET requests through a SOCKS5 proxy with TLS client fingerprinting. The entire application lives in `src/`.

## Where to work

```text
tbel_proxy/
├── src/                  # Go module root (cd here for all Go commands)
│   ├── main.go           # Server startup, route registration, graceful shutdown
│   ├── handler/          # Request routing, auth, URL parsing, error mapping + tests
│   ├── client/           # SOCKS5/TLS upstream client with local DNS resolver
│   ├── config/           # Env-backed config loader (TOKENBEL_PROXY_*)
│   ├── response/         # JSON error response helpers
│   ├── Dockerfile        # Multi-stage build (golang:alpine → alpine)
│   └── README.md         # Full API docs and deployment guide
├── .gitignore
└── LICENSE               # MIT
```

## Architecture and boundaries

- `src/` is the Go module root (`module tokenbel-proxy` in `go.mod`). All `go` commands must run from `src/`.
- `handler.ProxyHandler` owns request validation, auth, URL parsing, and error classification. It depends on a `upstreamClient` interface — tests inject a stub.
- `client.Client` wraps `bogdanfinn/tls-client` with a custom `localDNSProxyDialer` that resolves hostnames to IPv4 locally before SOCKS5 connect.
- `config.Load()` reads env vars at startup; `main.go` fatals if `TOKENBEL_PROXY_SOCKS5_URL` or `TOKENBEL_PROXY_BEARER_TOKEN` are empty.
- `response` package produces a fixed JSON error shape: `{"error":"...","message":"...","details":"..."}`.

## Change rules

- All Go commands (`go test`, `go build`, `go vet`) run from `src/`.
- Tests live alongside source (`handler/proxy_test.go`). Run `go test ./...` from `src/`.
- Auth, URL parsing, and error-mapping changes must stay aligned with `src/README.md`.
- This is internet-exposed proxy code — URL parsing and header handling changes can become security issues. Check for SSRF and header-injection vectors.
- `client/socks5.go` uses a custom SOCKS5 dialer that does local DNS resolution. Changing the dialer or proxy URL normalization affects the SOCKS5 handshake behavior.

## Validation

```bash
cd src && go test ./...
cd src && go vet ./...
cd src && go build ./...
```

## Key docs

- `src/README.md` — API contract, configuration, Docker usage, testing guide
- `src/handler/proxy_test.go` — covered scenarios: auth, missing target, invalid method, timeout, bad gateway, 429, header forwarding

## Repository-specific gotchas

- The repo root is `tbel_proxy/`, but the Go module root is `tbel_proxy/src/`. Always `cd src` before running Go tooling.
- `config.Load()` does not parse `TOKENBEL_PROXY_PORT` or `TOKENBEL_PROXY_TIMEOUT` from env vars despite the README documenting them — defaults are hardcoded.
- The `/proxy` route and `/socks5` route point to the same handler. Both accept `url` and `target` query params.
- `client/socks5.go` uses `fhttp` (not stdlib `net/http`) for upstream requests due to `tls-client` requiring it. Header types differ between inbound (`net/http`) and outbound (`fhttp`).
