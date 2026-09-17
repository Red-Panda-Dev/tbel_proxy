package client

import (
	"net/http"
	"testing"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
)

func TestNewSocks5Client_AcceptsSocksSchemes(t *testing.T) {
	for _, raw := range []string{
		"socks5://user:pass@127.0.0.1:1080",
		"socks5h://user:pass@127.0.0.1:1080",
	} {
		if _, err := NewSocks5Client(raw, time.Second, "chrome_120", true); err != nil {
			t.Fatalf("expected %s to be accepted, got %v", raw, err)
		}
	}
}

func TestNewSocks5Client_RejectsNonSocksScheme(t *testing.T) {
	if _, err := NewSocks5Client("http://user:pass@127.0.0.1:8080", time.Second, "chrome_120", true); err == nil {
		t.Fatal("expected http scheme to be rejected for the socks5 client")
	}
}

func TestNewHttpsClient_AcceptsHttpSchemes(t *testing.T) {
	for _, raw := range []string{
		"http://user:pass@127.0.0.1:8080",
		"https://user:pass@proxy.example.com:443",
	} {
		if _, err := NewHttpsClient(raw, time.Second, "chrome_120", true); err != nil {
			t.Fatalf("expected %s to be accepted, got %v", raw, err)
		}
	}
}

func TestNewHttpsClient_RejectsSocksScheme(t *testing.T) {
	if _, err := NewHttpsClient("socks5://user:pass@127.0.0.1:1080", time.Second, "chrome_120", true); err == nil {
		t.Fatal("expected socks5 scheme to be rejected for the https client")
	}
}

func TestForwardHeaders_DropsUserAgentByDefault(t *testing.T) {
	outReq, err := fhttp.NewRequest("GET", "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	incoming := http.Header{}
	incoming.Set("User-Agent", "TestAgent/1.0")
	incoming.Set("Accept-Language", "ru")

	forwardHeaders(outReq, incoming, false)

	if got := outReq.Header.Get("User-Agent"); got != "" {
		t.Fatalf("expected user-agent to be dropped, got %s", got)
	}
	if got := outReq.Header.Get("Accept-Language"); got != "ru" {
		t.Fatalf("expected accept-language to be forwarded, got %s", got)
	}
}

func TestForwardHeaders_ForwardsUserAgentWhenEnabled(t *testing.T) {
	outReq, err := fhttp.NewRequest("GET", "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	incoming := http.Header{}
	incoming.Set("User-Agent", "TestAgent/1.0")

	forwardHeaders(outReq, incoming, true)

	if got := outReq.Header.Get("User-Agent"); got != "TestAgent/1.0" {
		t.Fatalf("expected user-agent to be forwarded, got %s", got)
	}
}

func TestForwardHeaders_DefaultsUserAgentWhenMissing(t *testing.T) {
	outReq, err := fhttp.NewRequest("GET", "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}

	forwardHeaders(outReq, http.Header{}, true)

	if got := outReq.Header.Get("User-Agent"); got != defaultUserAgent {
		t.Fatalf("expected default user-agent, got %s", got)
	}
}

func TestForwardHeaders_NeverDefaultsUserAgentWhenDisabled(t *testing.T) {
	outReq, err := fhttp.NewRequest("GET", "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}

	forwardHeaders(outReq, http.Header{}, false)

	if got := outReq.Header.Get("User-Agent"); got != "" {
		t.Fatalf("expected no user-agent, got %s", got)
	}
}
