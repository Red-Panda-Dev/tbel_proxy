package client

import (
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	tls_client "github.com/bogdanfinn/tls-client"
)

// defaultUserAgent is applied on the HTTPS route when the caller sends no
// User-Agent. Go's implicit "Go-http-client/1.1" default is an instant
// anti-bot tell. Matches the chrome_120 TLS profile.
const defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

// NewHttpsClient builds an upstream client tunneled through an HTTP(S)
// CONNECT proxy (proxy URL scheme http:// or https://).
//
// Differences from NewSocks5Client, both deliberate for anti-bot-protected
// targets (e.g. pravo.by):
//   - No local DNS resolution: the CONNECT request carries the original
//     hostname, so DNS resolves at the proxy exit (socks5h-style remote
//     resolution).
//   - The caller's User-Agent is forwarded upstream (with a browser-like
//     fallback when absent).
func NewHttpsClient(proxyURL string, timeout time.Duration, profileName string, insecureSkipVerify bool) (*Client, error) {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy URL: %w", err)
	}

	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("unsupported proxy scheme: %s (expected http or https)", u.Scheme)
	}

	profile, err := mapProfile(profileName)
	if err != nil {
		return nil, err
	}

	options := []tls_client.HttpClientOption{
		tls_client.WithClientProfile(profile),
		tls_client.WithTimeoutSeconds(int(timeout.Seconds())),
	}

	if insecureSkipVerify {
		options = append(options, tls_client.WithInsecureSkipVerify())
	}

	// No WithProxyDialerFactory here: tls-client's built-in connect dialer
	// issues CONNECT with the target hostname (remote DNS at the proxy) and
	// derives Proxy-Authorization from the proxy URL userinfo.
	httpClient, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(), options...)
	if err != nil {
		return nil, fmt.Errorf("create tls client: %w", err)
	}

	slog.Info("tls-client init (https connect)",
		"profile", profileName,
		"timeout", timeout,
		"insecure_tls", insecureSkipVerify,
		"proxy", maskProxyURL(proxyURL),
	)

	if err = httpClient.SetProxy(proxyURL); err != nil {
		return nil, fmt.Errorf("set https proxy: %w", err)
	}

	return &Client{httpClient: httpClient, forwardUserAgent: true}, nil
}
