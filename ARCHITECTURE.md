# Architecture

## 1. High-Level Overview

tokenbel-proxy is a Go HTTP reverse proxy that forwards outbound GET requests through an upstream proxy with TLS client fingerprinting. Its purpose is to act as a controlled gateway: callers authenticate with a bearer token, specify an HTTPS target, and the service relays the request through either a SOCKS5 tunnel (local DNS) or an HTTP(S) CONNECT tunnel (remote DNS at the proxy exit), in both cases using a browser-like TLS fingerprint (`Observed` — `src/client/socks5.go` and `src/client/https.go` use `bogdanfinn/tls-client` with selectable Chrome/Firefox profiles).

The service exposes three proxy routes (`/proxy`, `/socks5` — SOCKS5 upstream; `/https` — HTTP(S) CONNECT upstream, optional) and a health endpoint (`/health`). It is designed for internet-exposed deployment: bearer-token auth, per-IP rate limiting, HTTPS-only upstream enforcement, and optional domain allowlisting are all built in (`Observed` — `src/handler/proxy.go`, `src/handler/ratelimit.go`, `src/README.md`).

The architectural paradigm is a layered single-binary HTTP server: configuration → middleware chain → request handler → upstream client → proxy tunnel (SOCKS5 or HTTP CONNECT). There is no database, no async processing, and no external state. All request processing is synchronous within the standard Go HTTP server model.

Evidence anchors:
- `src/go.mod` — Go module `tokenbel-proxy`, dependencies on `tls-client`, `fhttp`, `golang.org/x/net`, `golang.org/x/time`
- `src/main.go` — server startup, `ServeMux` routing, middleware wiring, graceful shutdown
- `src/handler/proxy.go` — proxy handler with auth, URL parsing, upstream dispatch
- `src/client/socks5.go` — SOCKS5/TLS upstream client with custom local DNS dialer
- `src/client/https.go` — HTTP(S) CONNECT upstream client (remote DNS, User-Agent forwarding)
- `src/config/config.go` — environment-variable configuration (`TOKENBEL_PROXY_*` prefix)
- `src/Dockerfile` — multi-stage build for containerized deployment

## 2. System Architecture (Logical)

Four logical components, strict unidirectional dependency flow:

```
config ──→ main ──→ handler ──→ client
                     │
                     └──→ response
```

**config** — Reads environment variables at startup, produces a single `Config` struct. Pure data, no side effects beyond `os.Getenv`. No knowledge of HTTP, handlers, or upstream clients.

**main** — Composition root. Instantiates config, client, handler, and middleware; wires the `ServeMux`; owns the HTTP server lifecycle and graceful shutdown. The only file that imports all other packages.

**handler** — Request processing layer: authentication, URL parsing, domain allowlisting, rate limiting, request ID tracking, error classification, and health checking. Depends on `client` only through the `upstreamClient` interface (defined in `handler`), and on `response` for error JSON formatting. Never imports the concrete `client.Client` type.

**client** — Upstream transport. Two constructors over one shared `Client`: `NewSocks5Client` (SOCKS5, custom `localDNSProxyDialer` resolving hostnames to IPv4 locally before the SOCKS5 handshake, caller `User-Agent` dropped) and `NewHttpsClient` (HTTP(S) CONNECT, no custom dialer — the CONNECT request carries the target hostname so DNS resolves at the proxy exit, caller `User-Agent` forwarded with a profile-matched fallback). Uses `fhttp` (not `net/http`) for outbound requests due to the `tls-client` API requirement. Defines `UpstreamRequest`/`UpstreamResponse` types shared with `handler`.

**response** — Stateless JSON error response helper. Produces a fixed shape: `{"error":"...","message":"...","details":"..."}`. No knowledge of handlers, clients, or configuration.

**Key boundary: handler ↔ client.** The handler package defines the `upstreamClient` interface and depends only on the `client` package's data types (`UpstreamRequest`, `UpstreamResponse`). Tests inject a stub. This boundary is the primary seam for testing and for swapping upstream transport without touching request logic.

**What is intentionally NOT depended upon:**
- No package depends on `main` (it is the composition root).
- `config` does not depend on `handler`, `client`, or `response`.
- `response` does not depend on any other application package.
- `handler` does not depend on `config` (configuration values are passed as constructor arguments via `main`).

## 3. Code Map (Physical)

```
tbel_proxy/                  Repository root
├── AGENTS.md                Agent instructions (repository-wide)
├── ARCHITECTURE.md          This document
├── README.md                API contract, configuration, Docker, testing guide
├── LICENSE                  MIT
└── src/                     Go module root (module tokenbel-proxy)
    ├── main.go              Composition root: config → client → handler → server
    ├── go.mod / go.sum      Module definition and dependency locks
    ├── Dockerfile           Multi-stage build (golang:alpine → alpine)
    ├── AGENTS.md            Module-level agent instructions
    ├── handler/             HTTP layer (middleware, routing, auth, error mapping)
    │   ├── proxy.go         ProxyHandler + URL parsing + domain allowlist
    │   ├── notconfigured.go 503 stub for routes without an upstream proxy URL
    │   ├── health.go        HealthHandler (TCP dial to every configured proxy)
    │   ├── ratelimit.go     Per-IP rate limiter with background cleanup
    │   ├── requestid.go     X-Request-ID middleware (generate or forward)
    │   ├── *_test.go        Stub-based tests for all handlers and middleware
    │   └── AGENTS.md        Handler-level agent instructions
    ├── client/              Upstream transport
    │   ├── socks5.go        SOCKS5 TLS client wrapper, local DNS dialer, shared Client/Do/headers
    │   ├── https.go         HTTP(S) CONNECT client (remote DNS, UA forwarding, default UA)
    │   └── client_test.go   Constructor scheme validation + header forwarding tests
    ├── config/              Configuration
    │   ├── config.go        Env var parsing (TOKENBEL_PROXY_* prefix)
    │   └── config_test.go   Tests for env helpers
    └── response/            Error response formatting
        └── error.go         ErrorResponse struct with JSON writer
```

**Where is X?**
- Middleware chain wiring → `src/main.go` (lines 39–47)
- Authentication logic → `src/handler/proxy.go` (`isAuthorized`)
- URL parsing and HTTPS enforcement → `src/handler/proxy.go` (`parseTarget`)
- Domain allowlist matching → `src/handler/proxy.go` (`isDomainAllowed`)
- SOCKS5 dialer and local DNS resolution → `src/client/socks5.go` (`localDNSProxyDialer`)
- HTTP(S) CONNECT client and remote DNS → `src/client/https.go` (`NewHttpsClient`)
- Not-configured route stub → `src/handler/notconfigured.go`
- Error response JSON shape → `src/response/error.go`
- Rate limiting state → `src/handler/ratelimit.go` (in-memory `sync.Map`)
- Health check logic → `src/handler/health.go` (TCP dial to SOCKS5 host)
- Environment variable names → `src/config/config.go`
- TLS profile selection → `src/client/socks5.go` (`mapProfile`)

## 4. Life of a Request

Proxy request flow (`GET /proxy`, `GET /socks5`, `GET /https`):

1. **Entrypoint** — `src/main.go` wires a `http.ServeMux`. `/proxy` and `/socks5` resolve to the same middleware-wrapped SOCKS5 handler chain; `/https` gets the same chain wrapped around either a CONNECT-based handler or the 503 not-configured stub. The rate-limit middleware instance is shared by both chains, giving one per-IP budget across all proxy routes.

2. **RequestIDMiddleware** (`src/handler/requestid.go`) — Reads or generates `X-Request-ID`, stores it in request context, sets it on the response writer.

3. **RateLimitMiddleware** (`src/handler/ratelimit.go`, conditional) — Extracts client IP from `X-Forwarded-For` or `RemoteAddr`, applies per-IP token bucket. Returns 429 with `Retry-After: 1` if exceeded. Skipped entirely when `TOKENBEL_PROXY_RATE_LIMIT` is 0.

4. **ProxyHandler** (`src/handler/proxy.go`) — Validates bearer token, parses target URL from query params (`url` or `target`), enforces HTTPS-only, checks domain allowlist, applies per-request timeout via `context.WithTimeout`.

5. **Upstream client** (`src/client/socks5.go` / `src/client/https.go`) — Builds an `fhttp.Request`, forwards filtered inbound headers, executes through the `tls-client` HTTP client which tunnels through the configured upstream: SOCKS5 via the custom `localDNSProxyDialer` (local IPv4 resolution) on `/socks5`+`/proxy`, or HTTP CONNECT with the original hostname on `/https`.

6. **Response relay** — `ProxyHandler` receives `UpstreamResponse`, copies filtered response headers (strips hop-by-hop headers), writes status code and body to the downstream client. Upstream 403/429 responses are intercepted and returned as a structured `upstream_rejected` error.

Health request flow (`GET /health`):

1. **Entrypoint** — Wired directly on the `ServeMux`, bypasses all proxy middleware.
2. **HealthHandler** (`src/handler/health.go`) — TCP-dials every configured proxy host (SOCKS5 always; HTTPS when `TOKENBEL_PROXY_HTTPS_URL` is set) with a 3-second timeout. Returns `{"status":"ok"}` (200) or `{"status":"unhealthy","details":"proxy unreachable: <host>"}` (503).

## 5. Architectural Invariants & Constraints

- **Rule:** `handler` depends on `client` only through the `upstreamClient` interface defined in `handler/proxy.go`.
  - **Rationale:** Enables stub-based testing without a real SOCKS5 proxy; decouples request logic from transport.
  - **Enforcement / Signals (Observed):** `handler/proxy.go:19` defines the interface; `handler/proxy_test.go` injects `stubUpstreamClient`; the concrete `client.Client` is only referenced in `main.go`.

- **Rule:** All configuration is passed as constructor arguments from `main`; no package reads environment variables except `config`.
  - **Rationale:** Packages remain testable without manipulating process environment.
  - **Enforcement / Signals (Observed):** `config/config.go` is the sole caller of `os.Getenv`; `handler` and `client` constructors accept plain values.

- **Rule:** Only HTTPS upstream targets are accepted.
  - **Rationale:** Prevents credential leakage and data exposure over plaintext connections.
  - **Enforcement / Signals (Observed):** `handler/proxy.go:144` rejects any scheme other than `https` with a 400 error.

- **Rule:** The `Authorization` header is stripped before forwarding upstream; the inbound bearer token is for proxy authentication only.
  - **Rationale:** Prevents accidental leakage of proxy credentials to upstream targets.
  - **Enforcement / Signals (Observed):** `handler/proxy.go:193` (`cloneInboundHeaders`) skips `Authorization`; `client/socks5.go:233` (`forwardHeaders`) also skips it.

- **Rule:** Outbound requests use `fhttp`, not `net/http`.
  - **Rationale:** `bogdanfinn/tls-client` requires `fhttp` for header ordering and TLS fingerprint features.
  - **Enforcement / Signals (Observed):** `client/socks5.go` imports `fhttp` and uses it for request construction; inbound headers (`net/http.Header`) are explicitly converted/cloned.

- **Rule:** The `/health` route bypasses all proxy middleware (auth, rate limiting, request ID).
  - **Rationale:** Health checks must be reachable without authentication for load balancer probes.
  - **Enforcement / Signals (Observed):** `src/main.go:52` wires `HealthHandler` directly on the `ServeMux` separately from the middleware-wrapped proxy handler.

- **Rule:** The Go module root is `src/`, not the repository root. All `go` commands run from `src/`.
  - **Rationale:** Historical project layout; `go.mod` declares `module tokenbel-proxy` and lives in `src/`.
  - **Enforcement / Signals (Observed):** `src/go.mod` exists; `src/main.go` declares `package main`.

- **Rule:** The `/https` route preserves both the target hostname and the caller's User-Agent end-to-end.
  - **Rationale:** Anti-bot front-ends (pravo.by) reject requests whose DNS was resolved in a datacenter (local DNS + SOCKS-by-IP) and requests with Go/curl default UAs. Remote DNS and a real UA are what a browser-like request looks like.
  - **Enforcement / Signals (Observed):** `src/client/https.go` passes no `WithProxyDialerFactory`, so tls-client's built-in connect dialer sends `CONNECT <hostname>:443`; `forwardHeaders` in `src/client/socks5.go` forwards the caller's UA (with `defaultUserAgent` fallback) only when the client was built with `forwardUserAgent=true`.

- **Rule:** The SOCKS5 route keeps its historical behavior: local IPv4 DNS resolution and no User-Agent forwarding.
  - **Rationale:** Existing gov.by consumers depend on this exact behavior; `/socks5` must not change when `/https` evolves.
  - **Enforcement / Signals (Observed):** `src/client/socks5.go` (`localDNSProxyDialer`, `NewSocks5Client` sets `forwardUserAgent=false`).

- **Rule:** Required env vars (`TOKENBEL_PROXY_SOCKS5_URL`, `TOKENBEL_PROXY_BEARER_TOKEN`) cause immediate exit if empty; `TOKENBEL_PROXY_HTTPS_URL` is optional and only gates the `/https` route.
  - **Rationale:** The service cannot function without a proxy URL and auth token; fail-fast at startup. The HTTPS route is an additive feature — deployments without it must boot unchanged.
  - **Enforcement / Signals (Observed):** `src/main.go:22–29` checks the required pair and calls `os.Exit(1)`; `/https` is wired to `NewNotConfiguredHandler` (503) when `TOKENBEL_PROXY_HTTPS_URL` is empty.

- **Rule:** Rate limiter cleanup goroutine has no stop mechanism.
  - **Rationale:** Acceptable for a long-running server; the goroutine is lightweight and self-sustaining.
  - **Enforcement / Signals (Inferred):** `src/handler/ratelimit.go:63` launches the goroutine in `NewRateLimitMiddleware` with no shutdown channel.

## 6. Documentation Strategy

`ARCHITECTURE.md` (this file, at repository root) is the global map: component boundaries, dependency direction, request flow, and invariants. It answers "where is X?" and "what must not change?".

Module-level and package-level docs provide local detail:
- `README.md` — API contract, configuration reference, Docker instructions, testing guide.
- `src/AGENTS.md` — Go module boundaries, safe change rules, validation commands.
- `src/handler/AGENTS.md` — Handler middleware chain order, testing patterns, local invariants.

What belongs where:
- **Global (`ARCHITECTURE.md`):** component relationships, invariants, request lifecycle, physical layout.
- **Local (`AGENTS.md`, package docs):** function-level guidance, test patterns, safe-change rules for a specific package.

The `client/` and `config/` packages do not have local `AGENTS.md` files. For those, the source code and tests are the primary reference.
