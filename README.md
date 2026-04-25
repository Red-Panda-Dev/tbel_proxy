# tokenbel-proxy

Small Go web service that proxies outbound GET requests through a SOCKS5 proxy.

It exposes one business endpoint:

- `GET /socks5`

and one technical endpoint:

- `GET /health`

## Business Logic

`/socks5` accepts a target URL path via query params, enforces Bearer token auth, forwards the request through SOCKS5, and returns upstream response as-is.

Flow:

1. Validate `Authorization` header: `Bearer <hardcoded-token>`.
2. Read query params:
    - `target` (required): host/path without protocol, service prepends `https://`
    - `method` (required): only `get` supported (case-insensitive)
    - `data_type` (optional): currently ignored, kept for compatibility
3. Build upstream URL as `https://` + `target`.
4. Execute request through SOCKS5 proxy.
5. Return upstream status code, headers, and body.

Error behavior:

- Missing/invalid Bearer token -> `401`
- Missing `target` -> `400`
- Invalid `method` -> `400`
- Upstream timeout -> `504`
- Proxy/upstream network error -> `502`

Error response shape:

```json
{
    "error": "bad_gateway",
    "message": "proxy connection failed",
    "details": "connection refused"
}
```

## Configuration

Configuration is read from environment variables:

| Variable | Required | Description |
|----------|----------|-------------|
| `TOKENBEL_PROXY_BEARER_TOKEN` | **Yes** | Bearer token for endpoint authentication |
| `TOKENBEL_PROXY_SOCKS5_URL` | **Yes** | SOCKS5 proxy URL (e.g., `socks5://user:pass@host:port`) |
| `TOKENBEL_PROXY_PORT` | No | Server port (default: `8080`) |
| `TOKENBEL_PROXY_TIMEOUT` | No | Request timeout in seconds (default: `60`) |
| `TOKENBEL_PROXY_CLIENT_PROFILE` | No | TLS client profile: `chrome_120` or `firefox_117` (default: `chrome_120`) |
| `TOKENBEL_PROXY_INSECURE_TLS` | No | Skip TLS verification: `true` or `false` (default: `true`) |

### Example

```bash
export TOKENBEL_PROXY_BEARER_TOKEN="your-secret-token"
export TOKENBEL_PROXY_SOCKS5_URL="socks5://user:password@geo.iproyal.com:12321"
```

The service will exit at startup if required variables are missing.




## API Contract

### 1) Health endpoint

`GET /health`

Success response:

```json
{ "status": "ok" }
```

### 2) Proxy endpoint

`GET /socks5?target=<host/path>&data_type=json&method=get`

Required header:

```http
Authorization: Bearer $TOKENBEL_PROXY_BEARER_TOKEN
```

Example:

```bash
curl -i \
  -H "Authorization: Bearer $TOKENBEL_PROXY_BEARER_TOKEN" \
  "http://localhost:8080/socks5?target=egr.gov.by/api/v2/egr/getAllJurNamesByRegNum/191179355&data_type=json&method=get"
```

## Local Build and Run

From project root:

```bash
cd tokenbel-proxy
go mod tidy
go build -o proxy .
./proxy
```

The service starts on `:8080`.

Quick checks:

```bash
curl -s http://localhost:8080/health
```

```bash
curl -i "http://localhost:8080/socks5?target=example.com&method=get"
# expected: 401 (missing auth header)
```

## Testing

Run all checks:

```bash
cd tokenbel-proxy
go test ./...
go vet ./...
go build ./...
```

Current unit tests are in:

- `handler/proxy_test.go`

Covered scenarios:

- unauthorized requests
- missing target
- invalid method
- timeout mapping
- bad gateway mapping
- success response forwarding

## Docker Build and Deployment

Service includes a multi-stage Dockerfile:

- Builder: `golang:alpine`
- Runtime: `alpine:latest`

### Build image

From repository root:

```bash
docker build -t tokenbel-proxy:latest ./tokenbel-proxy
```

### Run container

```bash
docker run --rm -p 8080:8080 \
  -e TOKENBEL_PROXY_BEARER_TOKEN="$TOKENBEL_PROXY_BEARER_TOKEN" \
  -e TOKENBEL_PROXY_SOCKS5_URL="$TOKENBEL_PROXY_SOCKS5_URL" \
  tokenbel-proxy:latest
```
docker run --rm -p 8080:8080 tokenbel-proxy:latest
```

### Validate container

```bash
curl -s http://localhost:8080/health
```

## Deployment Notes

For production-like deployment, at minimum:

1. Replace hardcoded secrets (`Socks5ProxyURL`, `AuthBearerToken`).
2. Restrict inbound access (private network, gateway, ACLs).
3. Add request rate limiting at ingress/reverse proxy.
4. Monitor logs and HTTP status distribution.
5. Add SSRF protection (target allowlist / private IP blocking) before internet exposure.
