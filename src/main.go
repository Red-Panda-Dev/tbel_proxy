package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tokenbel-proxy/client"
	"tokenbel-proxy/config"
	"tokenbel-proxy/handler"
)

func main() {
	cfg := config.Load()

	if cfg.Socks5ProxyURL == "" {
		slog.Error("missing required env var", "var", "TOKENBEL_PROXY_SOCKS5_URL")
		os.Exit(1)
	}
	if cfg.AuthBearerToken == "" {
		slog.Error("missing required env var", "var", "TOKENBEL_PROXY_BEARER_TOKEN")
		os.Exit(1)
	}

	httpClient, err := client.NewSocks5Client(cfg.Socks5ProxyURL, cfg.Timeout, cfg.ClientProfile, cfg.InsecureTLS)
	if err != nil {
		slog.Error("failed to create SOCKS5 client", "error", err)
		os.Exit(1)
	}

	socksHandler := http.Handler(handler.NewProxyHandler(httpClient, cfg.AuthBearerToken, cfg.Timeout, cfg.AllowedDomains))

	// The HTTPS (CONNECT) route is optional: without TOKENBEL_PROXY_HTTPS_URL
	// it serves a 503 stub, and /socks5 + /proxy keep working unchanged.
	httpsHandler := http.Handler(handler.NewNotConfiguredHandler("/https", "TOKENBEL_PROXY_HTTPS_URL"))
	if cfg.HttpsProxyURL != "" {
		httpsClient, err := client.NewHttpsClient(cfg.HttpsProxyURL, cfg.Timeout, cfg.ClientProfile, cfg.InsecureTLS)
		if err != nil {
			slog.Error("failed to create HTTPS proxy client", "error", err)
			os.Exit(1)
		}
		httpsHandler = handler.NewProxyHandler(httpsClient, cfg.AuthBearerToken, cfg.Timeout, cfg.AllowedDomains)
	}

	if cfg.RateLimit > 0 {
		burst := cfg.RateBurst
		if burst <= 0 {
			burst = int(cfg.RateLimit)
		}
		// One middleware instance shared by both routes: a single per-IP
		// budget across /socks5 and /https.
		rateLimit := handler.NewRateLimitMiddleware(burst, cfg.RateLimit)
		socksHandler = rateLimit(socksHandler)
		httpsHandler = rateLimit(httpsHandler)
	}

	socksHandler = handler.RequestIDMiddleware(socksHandler)
	httpsHandler = handler.RequestIDMiddleware(httpsHandler)

	mux := http.NewServeMux()
	mux.Handle("/proxy", socksHandler)
	mux.Handle("/socks5", socksHandler)
	mux.Handle("/https", httpsHandler)
	mux.Handle("/health", handler.NewHealthHandler(cfg.Socks5ProxyURL, cfg.HttpsProxyURL))

	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: cfg.Timeout + 10*time.Second,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-quit
		slog.Info("shutting down server")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			slog.Error("server shutdown error", "error", err)
		}
	}()

	slog.Info("server starting",
		"port", cfg.Port,
		"timeout", cfg.Timeout,
		"profile", cfg.ClientProfile,
		"insecure_tls", cfg.InsecureTLS,
		"rate_limit", cfg.RateLimit,
		"allowed_domains", cfg.AllowedDomains,
		"https_route_enabled", cfg.HttpsProxyURL != "",
	)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}
