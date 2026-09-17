package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port            int
	Timeout         time.Duration
	Socks5ProxyURL  string
	HttpsProxyURL   string
	AuthBearerToken string
	ClientProfile   string
	InsecureTLS     bool
	AllowedDomains  []string
	RateLimit       float64
	RateBurst       int
}

func Load() *Config {
	return &Config{
		Port:            envInt("TOKENBEL_PROXY_PORT", 8080),
		Timeout:         time.Duration(envInt("TOKENBEL_PROXY_TIMEOUT", 120)) * time.Second,
		Socks5ProxyURL:  os.Getenv("TOKENBEL_PROXY_SOCKS5_URL"),
		HttpsProxyURL:   os.Getenv("TOKENBEL_PROXY_HTTPS_URL"),
		AuthBearerToken: os.Getenv("TOKENBEL_PROXY_BEARER_TOKEN"),
		ClientProfile:   envString("TOKENBEL_PROXY_CLIENT_PROFILE", "chrome_120"),
		InsecureTLS:     envBool("TOKENBEL_PROXY_INSECURE_TLS", true),
		AllowedDomains:  envCSV("TOKENBEL_PROXY_ALLOWED_DOMAINS"),
		RateLimit:       envFloat("TOKENBEL_PROXY_RATE_LIMIT", 0),
		RateBurst:       envInt("TOKENBEL_PROXY_RATE_BURST", 0),
	}
}

func envString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func envFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}

func envCSV(key string) []string {
	v := os.Getenv(key)
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, strings.ToLower(p))
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
