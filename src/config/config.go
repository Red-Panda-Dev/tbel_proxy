package config

import (
	"os"
	"time"
)

type Config struct {
	Port            int
	Timeout         time.Duration
	Socks5ProxyURL  string
	AuthBearerToken string
	ClientProfile   string
	InsecureTLS     bool
}

func Load() *Config {
	return &Config{
		Port:            8080,
		Timeout:         time.Second * 60,
		Socks5ProxyURL:  os.Getenv("TOKENBEL_PROXY_SOCKS5_URL"),
		AuthBearerToken: os.Getenv("TOKENBEL_PROXY_BEARER_TOKEN"),
		ClientProfile:   "chrome_120",
		InsecureTLS:     true,
	}
}
