# Architecture

## 1. High-Level Overview

tokenbel-proxy is a Go HTTP service that proxies outbound GET requests through a SOCKS5 proxy with TLS client fingerprinting. It accepts inbound HTTP requests, validates Bearer token authentication, resolves the target hostname locally to IPv4, and forwards the request through a SOCKS5 tunnel using a spoofed TLS fingerprint (browser profile). The upstream response is relayed back to the caller with hop-by-hop headers stripped.

The problem it solves is providing a controlled, authenticated gateway for outbound HTTP access that masks the client's real TLS fingerprint behind a browser-like profile while routing traffic through a SOCKS5 proxy with local DNS resolution. Observed — the local DNS resolution converts domain names to IPs before the SOCKS5 handshake, causing the SOCKS5 connect to carry an IP address (0x01) rather than a domain (0x03).

Evidence anchors:
- `src/go.mod` — module `tokenbel-proxy`, depends on `bogdanfinn/tls-client` and `bogdanfinn/fhttp`
- `src/main.go` — server entrypoint, registers `/proxy`, `/socks5`, `/health` routes
- `src/client/socks5.go` — custom `localDNSProxyDialer` with IPv4 resolution
- `src/handler/proxy.go` — request validation, auth, URL parsing, upstream dispatch
- `src/Dockerfile` — multi-stage build targeting minimal Alpine runtime
- `src/config/config.go` — env-backed config with hardcoded defaults

## 2. System Architecture (Logical)

Four logical components, all within a single Go module:

**Config** (`config`) — Reads environment variables at startup. Produces a single `Config` struct consumed by `main`. No runtime reload.

**Handler** (`handler`) — Owns request validation, Bearer token auth, target URL parsing (with `url` and `target` param schemes), HTTP method enforcement (GET only), query parameter forwarding, upstream error classification, and hop-by-hop header stripping. Depends on an `upstreamClient` interface, not the concrete `client.Client`, enabling test stubs.

**Client** (`client`) — Wraps `bogdanfinn/tls-client` with a custom SOCKS5 dialer that performs local DNS resolution. Bridges the `net/http` world (inbound headers, response headers) with the `fhttp` world (outbound requests). Responsible for TLS profile selection, proxy URL normalization, and header type conversion.

**Response** (`response`) — Pure JSON error response writer. Produces a fixed `{"error","message","details"}` shape. Has no dependencies on other internal packages.

Dependency direction:

```
main → config, handler, client
handler → client (via interface), response
client → (external: tls-client, fhttp, x/net)
response → (stdlib only)
```

Key boundaries:
- `handler` depends on `client` only through the `upstreamClient` interface — the concrete SOCKS5/TLS implementation is invisible to the handler layer.
- `response` has zero inbound dependencies from other internal packages; it is a leaf utility.
- `config` is read-once at startup and never mutated after `Load()` returns.
- `client` uses `fhttp` (not `net/http`) for outbound requests. Inbound headers (`net/http.Header`) are explicitly converted to outbound headers (`fhttp.Header`). These types are not interchangeable.

What is intentionally NOT depended upon:
- `handler` does not import `config` — auth token and client are injected by `main`.
- `response` does not depend on any internal package.
- No package depends on `main`.

## 3. Code Map (Physical)

```
tbel_proxy/                  # Repository root
├── AGENTS.md                # Contributor guide for AI-assisted development
├── README.md                # API contract, configuration, Docker guide, testing
├── src/                     # Go module root (module: tokenbel-proxy)
│   ├── main.go              # Server bootstrap: config load → client init → route registration → graceful shutdown
│   ├── go.mod / go.sum      # Dependencies
│   ├── handler/
│   │   ├── proxy.go         # ProxyHandler: auth → URL parse → upstream dispatch → response relay
│   │   └── proxy_test.go    # Stub-based unit tests for all error paths and success
│   ├── client/
│   │   └── socks5.go        # TLS client wrapper, local DNS dialer, profile mapping, fhttp bridge
│   ├── config/
│   │   └── config.go        # Env-backed config loader (TOKENBEL_PROXY_*)
│   ├── response/
│   │   └── error.go         # JSON error response struct with Write helper
│   └── Dockerfile           # Multi-stage build: golang:alpine → alpine
└── LICENSE                  # MIT
```

Where is X?

- **Route registration**: `src/main.go` — `/proxy` and `/socks5` both map to the same `ProxyHandler`; `/health` is a standalone closure.
- **Auth logic**: `src/handler/proxy.go` — `isAuthorized()` method checks `Authorization: Bearer <token>`.
- **URL parsing**: `src/handler/proxy.go` — `parseTarget()` handles `url` and `target` query param schemes, method enforcement, and extra query param forwarding.
- **SOCKS5/TLS connection**: `src/client/socks5.go` — `NewClient()` and the `localDNSProxyDialer`.
- **Local DNS resolution**: `src/client/socks5.go` — `resolveIPv4()` in the `localDNSProxyDialer.DialContext()` method.
- **Error classification**: `src/handler/proxy.go` — `writeProxyError()` maps net errors, timeouts, and ruleset blocks to HTTP status codes.
- **Test stubs**: `src/handler/proxy_test.go` — `stubUpstreamClient` implements the `upstreamClient` interface.
- **Config defaults**: `src/config/config.go` — all values are hardcoded defaults except `TOKENBEL_PROXY_SOCKS5_URL` and `TOKENBEL_PROXY_BEARER_TOKEN` read from env.

## 4. Life of a Request

```
Inbound HTTP GET /socks5?target=example.com/path&method=get
  │
  ▼
main.go: http.Handle routes to ProxyHandler.ServeHTTP
  │
  ▼
handler/proxy.go: isAuthorized() — validate Authorization header
  │ (401 if missing/invalid)
  ▼
handler/proxy.go: parseTarget() — resolve url/target param, enforce GET, forward extra query params
  │ (400 if missing/invalid)
  ▼
handler/proxy.go: cloneInboundHeaders() — copy inbound headers, strip Authorization
  │
  ▼
client/socks5.go: Client.Do() — build fhttp request, forward headers with type conversion
  │
  ▼
client/socks5.go: localDNSProxyDialer.DialContext() — resolve hostname to IPv4 locally
  │
  ▼
client/socks5.go: SOCKS5 connect with IP address → TLS handshake with browser profile
  │
  ▼
handler/proxy.go: classify response — 429/403 mapped to upstream_rejected error
  │                   net errors → 504/502
  ▼
handler/proxy.go: copyResponseHeaders() — strip hop-by-hop headers, relay status/body
  │
  ▼
Inbound response to caller
```

Entrypoint: `src/main.go` line 60 — `server.ListenAndServe()`.

## 5. Architectural Invariants & Constraints

- Rule: `handler` depends on `client` only through the `upstreamClient` interface.
  Rationale: Enables unit testing without a real SOCKS5 proxy or TLS client.
  Enforcement / Signals: Observed — `handler/proxy.go:18-20` defines the interface; `handler/proxy_test.go:14-26` implements a test stub.

- Rule: Inbound requests use `net/http`; outbound requests use `fhttp`. Header types are not interchangeable.
  Rationale: `bogdanfinn/tls-client` requires `fhttp.Request`/`fhttp.Header`, which are separate types from the standard library.
  Enforcement / Signals: Observed — `client/socks5.go:16` imports `fhttp`; `client/socks5.go:252` explicitly converts `fhttp.Header` → `http.Header`.

- Rule: Local DNS resolution is mandatory — hostnames are always resolved to IPv4 before SOCKS5 connect.
  Rationale: Makes the SOCKS5 handshake carry the target IP (0x01) instead of the domain (0x03), preventing the SOCKS5 proxy from seeing the original hostname.
  Enforcement / Signals: Observed — `client/socks5.go:128-136` always resolves non-IP addresses before delegating to the SOCKS5 dialer.

- Rule: Only GET requests are proxied. Any other method is rejected with 400.
  Rationale: Observed design choice — the service is a read-only proxy.
  Enforcement / Signals: Observed — `handler/proxy.go:113-115`.

- Rule: `config.Load()` is called once at startup. Required env vars (`TOKENBEL_PROXY_SOCKS5_URL`, `TOKENBEL_PROXY_BEARER_TOKEN`) cause a fatal exit if empty.
  Rationale: Fail-fast on misconfiguration for an internet-exposed service.
  Enforcement / Signals: Observed — `main.go:21-26`.

- Rule: Bearer token auth is enforced on `/proxy` and `/socks5` but not on `/health`.
  Rationale: Health checks typically come from load balancers or orchestrators that do not carry application auth.
  Enforcement / Signals: Observed — `main.go:37-41` registers `/health` as a standalone handler bypassing `ProxyHandler`.

- Rule: Upstream 403 and 429 responses are intercepted and rewritten into the `upstream_rejected` error shape rather than relayed as-is.
  Rationale: Inferred — signals anti-bot detection to the caller without leaking raw upstream responses.
  Enforcement / Signals: Observed — `handler/proxy.go:65-72`.

- Rule: Hop-by-hop headers (`Content-Length`, `Transfer-Encoding`, `Content-Encoding`, connection headers) are stripped from upstream responses before forwarding.
  Rationale: Prevents encoding/length mismatches between the proxy and the caller.
  Enforcement / Signals: Observed — `handler/proxy.go:176-184`.

- Rule: `TOKENBEL_PROXY_PORT` and `TOKENBEL_PROXY_TIMEOUT` documented in `README.md` are not actually parsed from env vars — defaults are hardcoded.
  Rationale: Code-docs discrepancy. `config.Load()` returns fixed values of `8080` and `60s` regardless of env.
  Enforcement / Signals: Observed — `src/config/config.go:19-20` vs `README.md` config table.

- Rule: The Go module root is `src/`, not the repository root. All `go` commands must run from `src/`.
  Rationale: Historical layout decision.
  Enforcement / Signals: Observed — `src/go.mod` exists; no `go.mod` at repo root.

## 6. Documentation Strategy

This `ARCHITECTURE.md` is the global map — it describes component boundaries, dependency direction, invariants, and the primary request flow. It is the starting point for understanding the system structure.

Local detail lives in:
- `AGENTS.md` (repo root) — contributor guidance including change rules, validation commands, and gotchas for AI-assisted development.
- `src/AGENTS.md` — Go-module-scoped guide with local boundaries, safe change rules, and nearby doc references.
- `README.md` (repo root) — full API contract, configuration table, Docker instructions, and testing guide.
- `src/handler/proxy_test.go` — executable specification of auth, parsing, error classification, and header forwarding behavior.

What belongs where:
- **Global architecture** (this file): component model, dependency direction, invariants, primary flow.
- **`AGENTS.md`**: practical change rules, validation commands, gotchas.
- **`README.md`**: API contract, configuration reference, deployment instructions.
- **Package-level docs / tests**: internal behavior, edge cases, and contract examples.
