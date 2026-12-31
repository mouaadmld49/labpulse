package platform_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"labpulse/internal/server/platform"
	"labpulse/internal/server/platform/platformtest"
)

func TestLimiter(t *testing.T) {
	clock := platformtest.NewClock()
	l := platform.NewLimiter(clock, 2, time.Minute)
	take := func(key string, want bool) {
		t.Helper()
		if got := l.Take(key); got != want {
			t.Errorf("Take(%s) = %v, want %v", key, got, want)
		}
	}
	take("a", true)
	clock.Advance(30 * time.Second)
	take("a", true)
	take("a", false)
	take("b", true)
	clock.Advance(30 * time.Second) // the first event leaves the window
	take("a", true)
	take("a", false)
	l.Reset("a")
	take("a", true)
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "172.18.0.2:5000"
	r.Header.Set("X-Forwarded-For", "1.1.1.1, 192.168.1.20")
	if got := platform.ClientIP(r, true); got != "192.168.1.20" {
		t.Errorf("behind Caddy: got %s", got)
	}
	if got := platform.ClientIP(r, false); got != "172.18.0.2" {
		t.Errorf("without proxy, the header must be ignored: got %s", got)
	}
}
