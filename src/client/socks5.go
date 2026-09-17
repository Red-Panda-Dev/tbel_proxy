package client

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	tls_client "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
	xproxy "golang.org/x/net/proxy"
)

type UpstreamRequest struct {
	Method  string
	URL     string
	Headers http.Header
	Body    []byte
}

type UpstreamResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

type Client struct {
	httpClient       tls_client.HttpClient
	forwardUserAgent bool
}

func NewSocks5Client(proxyURL string, timeout time.Duration, profileName string, insecureSkipVerify bool) (*Client, error) {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy URL: %w", err)
	}

	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "socks5" && scheme != "socks5h" {
		return nil, fmt.Errorf("unsupported proxy scheme: %s (expected socks5 or socks5h)", u.Scheme)
	}
	if scheme != "socks5" {
		slog.Info("tls-client proxy scheme override", "original", scheme, "forced", "socks5")
	}

	profile, err := mapProfile(profileName)
	if err != nil {
		return nil, err
	}

	options := []tls_client.HttpClientOption{
		tls_client.WithClientProfile(profile),
		tls_client.WithTimeoutSeconds(int(timeout.Seconds())),
		tls_client.WithProxyDialerFactory(newLocalDNSProxyDialerFactory()),
	}

	if insecureSkipVerify {
		options = append(options, tls_client.WithInsecureSkipVerify())
	}

	normalizedProxyURL := normalizeProxyURL(u)
	httpClient, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(), options...)
	if err != nil {
		return nil, fmt.Errorf("create tls client: %w", err)
	}

	slog.Info("tls-client init",
		"profile", profileName,
		"timeout", timeout,
		"insecure_tls", insecureSkipVerify,
		"proxy", maskProxyURL(normalizedProxyURL),
	)

	if err = httpClient.SetProxy(normalizedProxyURL); err != nil {
		return nil, fmt.Errorf("set socks5 proxy: %w", err)
	}

	return &Client{httpClient: httpClient, forwardUserAgent: false}, nil
}

func normalizeProxyURL(u *url.URL) string {
	normalized := &url.URL{
		Scheme: "socks5",
		Host:   u.Host,
	}

	if u.User != nil {
		password, hasPassword := u.User.Password()
		if hasPassword {
			normalized.User = url.UserPassword(u.User.Username(), password)
		} else {
			normalized.User = url.User(u.User.Username())
		}
	}

	return normalized.String()
}

type localDNSProxyDialer struct {
	next xproxy.ContextDialer
}

func (d *localDNSProxyDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return d.next.DialContext(ctx, network, address)
	}

	if parsedIP := net.ParseIP(host); parsedIP != nil {
		return d.next.DialContext(ctx, network, address)
	}

	ipv4Address, err := resolveIPv4(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("local dns resolve %s: %w", host, err)
	}

	resolvedAddress := net.JoinHostPort(ipv4Address, port)
	slog.Debug("tls-client local DNS resolved", "host", host, "ipv4", ipv4Address)
	return d.next.DialContext(ctx, network, resolvedAddress)
}

func resolveIPv4(ctx context.Context, host string) (string, error) {
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return "", err
	}
	if len(ips) == 0 {
		return "", fmt.Errorf("no ipv4 records")
	}
	return ips[0].String(), nil
}

func newLocalDNSProxyDialerFactory() tls_client.ProxyDialerFactory {
	return func(proxyURLStr string, timeout time.Duration, localAddr *net.TCPAddr, _ fhttp.Header, _ tls_client.Logger) (xproxy.ContextDialer, error) {
		parsedProxyURL, err := url.Parse(proxyURLStr)
		if err != nil {
			return nil, fmt.Errorf("parse proxy URL: %w", err)
		}

		var auth *xproxy.Auth
		if parsedProxyURL.User != nil {
			password, _ := parsedProxyURL.User.Password()
			auth = &xproxy.Auth{
				User:     parsedProxyURL.User.Username(),
				Password: password,
			}
		}

		forwardDialer := &net.Dialer{Timeout: timeout}
		if localAddr != nil {
			forwardDialer.LocalAddr = localAddr
		}

		socksDialer, err := xproxy.SOCKS5("tcp", parsedProxyURL.Host, auth, forwardDialer)
		if err != nil {
			return nil, fmt.Errorf("create SOCKS5 dialer: %w", err)
		}

		nextDialer, ok := socksDialer.(xproxy.ContextDialer)
		if !ok {
			return nil, fmt.Errorf("socks5 dialer does not support context dialing")
		}

		return &localDNSProxyDialer{next: nextDialer}, nil
	}
}

func (c *Client) Do(ctx context.Context, req *UpstreamRequest) (*UpstreamResponse, error) {
	bodyReader := bytes.NewReader(req.Body)
	outReq, err := fhttp.NewRequest(strings.ToUpper(req.Method), req.URL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build upstream request: %w", err)
	}

	outReq = outReq.WithContext(ctx)
	forwardHeaders(outReq, req.Headers, c.forwardUserAgent)
	slog.Debug("tls-client request prepared",
		"method", strings.ToUpper(req.Method),
		"url", req.URL,
		"headers", headersForLog(http.Header(outReq.Header)),
		"body_bytes", len(req.Body),
	)

	resp, err := c.httpClient.Do(outReq)
	if err != nil {
		slog.Error("tls-client request failed", "method", strings.ToUpper(req.Method), "url", req.URL, "error", err)
		return nil, err
	}
	defer resp.Body.Close()

	slog.Debug("tls-client response received",
		"method", strings.ToUpper(req.Method),
		"url", req.URL,
		"status", resp.StatusCode,
		"headers", headersForLog(http.Header(resp.Header)),
	)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read upstream response body: %w", err)
	}

	return &UpstreamResponse{
		StatusCode: resp.StatusCode,
		Headers:    cloneHeaders(resp.Header),
		Body:       body,
	}, nil
}

func mapProfile(profileName string) (profiles.ClientProfile, error) {
	switch strings.ToLower(strings.TrimSpace(profileName)) {
	case "chrome_120", "chrome120", "chrome":
		return profiles.Chrome_120, nil
	case "firefox_117", "firefox117", "firefox":
		return profiles.Firefox_117, nil
	default:
		return profiles.ClientProfile{}, fmt.Errorf("unsupported client profile: %s", profileName)
	}
}

func forwardHeaders(outReq *fhttp.Request, incoming http.Header, forwardUserAgent bool) {
	order := make([]string, 0, len(incoming))
	forwardingUA := false
	for key, values := range incoming {
		lowerKey := strings.ToLower(key)
		if lowerKey == "authorization" || lowerKey == "host" || lowerKey == "content-length" || lowerKey == "accept-encoding" {
			continue
		}
		if lowerKey == "user-agent" {
			if !forwardUserAgent {
				continue
			}
			forwardingUA = true
		}

		order = append(order, lowerKey)
		for _, value := range values {
			outReq.Header.Add(key, value)
		}
	}

	// Anti-bot front-ends treat Go's implicit "Go-http-client/1.1" UA as a
	// strong bot signal. On routes that forward the caller's UA, fall back
	// to a profile-matched browser UA when the caller sent none.
	if forwardUserAgent && !forwardingUA {
		order = append(order, "user-agent")
		outReq.Header.Set("User-Agent", defaultUserAgent)
	}

	if len(order) > 0 {
		outReq.Header[fhttp.HeaderOrderKey] = order
	}
}

func cloneHeaders(src fhttp.Header) http.Header {
	cloned := make(http.Header, len(src))
	for key, values := range src {
		copied := make([]string, len(values))
		copy(copied, values)
		cloned[key] = copied
	}
	return cloned
}

func maskProxyURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}

	if u.User == nil {
		return u.String()
	}

	username := u.User.Username()
	if username == "" {
		u.User = nil
		return u.String()
	}

	u.User = url.UserPassword(username, "***")
	return u.String()
}

func headersForLog(headers http.Header) string {
	if len(headers) == 0 {
		return "{}"
	}

	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		values := headers.Values(key)
		if len(values) == 0 {
			parts = append(parts, fmt.Sprintf("%s=[]", key))
			continue
		}

		safeValues := make([]string, 0, len(values))
		for _, value := range values {
			if strings.EqualFold(key, "authorization") {
				safeValues = append(safeValues, "***")
				continue
			}
			safeValues = append(safeValues, value)
		}

		parts = append(parts, fmt.Sprintf("%s=%q", key, safeValues))
	}

	return "{" + strings.Join(parts, ", ") + "}"
}
