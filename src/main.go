package main

import (
	"context"
	"fmt"
	"log"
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
		log.Fatal("missing required env var TOKENBEL_PROXY_SOCKS5_URL")
	}
	if cfg.AuthBearerToken == "" {
		log.Fatal("missing required env var TOKENBEL_PROXY_BEARER_TOKEN")
	}

	httpClient, err := client.NewClient(cfg.Socks5ProxyURL, cfg.Timeout, cfg.ClientProfile, cfg.InsecureTLS)
	if err != nil {
		log.Fatalf("Failed to create SOCKS5 client: %v", err)
	}

	proxyHandler := handler.NewProxyHandler(httpClient, cfg.AuthBearerToken)

	http.Handle("/proxy", proxyHandler)
	http.Handle("/socks5", proxyHandler)
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	})

	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		ReadTimeout:  cfg.Timeout,
		WriteTimeout: cfg.Timeout,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-quit
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(ctx)
	}()

	log.Printf("Server starting on :%d", cfg.Port)
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("Server error: %v", err)
	}
}
