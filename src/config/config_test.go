package config

import (
	"os"
	"testing"
)

func TestEnvInt(t *testing.T) {
	os.Setenv("TEST_ENV_INT", "42")
	defer os.Unsetenv("TEST_ENV_INT")
	if got := envInt("TEST_ENV_INT", 0); got != 42 {
		t.Fatalf("expected 42, got %d", got)
	}
}

func TestEnvInt_Fallback(t *testing.T) {
	if got := envInt("TEST_ENV_INT_MISSING", 10); got != 10 {
		t.Fatalf("expected 10, got %d", got)
	}
}

func TestEnvInt_InvalidValue(t *testing.T) {
	os.Setenv("TEST_ENV_INT_BAD", "not-a-number")
	defer os.Unsetenv("TEST_ENV_INT_BAD")
	if got := envInt("TEST_ENV_INT_BAD", 7); got != 7 {
		t.Fatalf("expected fallback 7, got %d", got)
	}
}

func TestEnvBool(t *testing.T) {
	os.Setenv("TEST_ENV_BOOL", "false")
	defer os.Unsetenv("TEST_ENV_BOOL")
	if got := envBool("TEST_ENV_BOOL", true); got != false {
		t.Fatalf("expected false, got %v", got)
	}
}

func TestEnvBool_Fallback(t *testing.T) {
	if got := envBool("TEST_ENV_BOOL_MISSING", true); got != true {
		t.Fatalf("expected true, got %v", got)
	}
}

func TestEnvString(t *testing.T) {
	os.Setenv("TEST_ENV_STR", "hello")
	defer os.Unsetenv("TEST_ENV_STR")
	if got := envString("TEST_ENV_STR", "default"); got != "hello" {
		t.Fatalf("expected hello, got %s", got)
	}
}

func TestEnvString_Fallback(t *testing.T) {
	if got := envString("TEST_ENV_STR_MISSING", "default"); got != "default" {
		t.Fatalf("expected default, got %s", got)
	}
}

func TestEnvFloat(t *testing.T) {
	os.Setenv("TEST_ENV_FLOAT", "3.14")
	defer os.Unsetenv("TEST_ENV_FLOAT")
	if got := envFloat("TEST_ENV_FLOAT", 0); got != 3.14 {
		t.Fatalf("expected 3.14, got %f", got)
	}
}

func TestEnvFloat_Fallback(t *testing.T) {
	if got := envFloat("TEST_ENV_FLOAT_MISSING", 1.5); got != 1.5 {
		t.Fatalf("expected 1.5, got %f", got)
	}
}

func TestEnvCSV(t *testing.T) {
	os.Setenv("TEST_ENV_CSV", "example.com, test.org")
	defer os.Unsetenv("TEST_ENV_CSV")
	got := envCSV("TEST_ENV_CSV")
	if len(got) != 2 {
		t.Fatalf("expected 2 domains, got %d", len(got))
	}
	if got[0] != "example.com" {
		t.Fatalf("expected example.com, got %s", got[0])
	}
	if got[1] != "test.org" {
		t.Fatalf("expected test.org, got %s", got[1])
	}
}

func TestEnvCSV_Empty(t *testing.T) {
	if got := envCSV("TEST_ENV_CSV_MISSING"); got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
}

func TestLoad_ReadsHttpsProxyURL(t *testing.T) {
	os.Setenv("TOKENBEL_PROXY_HTTPS_URL", "http://user:pass@127.0.0.1:8080")
	defer os.Unsetenv("TOKENBEL_PROXY_HTTPS_URL")

	cfg := Load()

	if cfg.HttpsProxyURL != "http://user:pass@127.0.0.1:8080" {
		t.Fatalf("expected https proxy URL, got %s", cfg.HttpsProxyURL)
	}
}

func TestLoad_HttpsProxyURLOptional(t *testing.T) {
	cfg := Load()

	if cfg.HttpsProxyURL != "" {
		t.Fatalf("expected empty https proxy URL by default, got %s", cfg.HttpsProxyURL)
	}
}
