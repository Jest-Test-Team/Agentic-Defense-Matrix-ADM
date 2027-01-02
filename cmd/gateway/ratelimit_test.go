package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const redteamToken = "redteam-token-0123456789abcdef0123456789"

func hello(gw *Gateway, peer string, headers map[string]string) int {
	return requestFrom(gw, peer, `{"messages":[{"role":"user","content":"hello"}]}`, headers).Code
}

func allowed(gw *Gateway, peer string, n int, headers map[string]string) int {
	ok := 0
	for range n {
		if hello(gw, peer, headers) == http.StatusOK {
			ok++
		}
	}
	return ok
}

func TestChatIsLimitedPerClient(t *testing.T) {
	gw := limitedGateway(t)
	now := time.Now()
	gw.chatRate.now = func() time.Time { return now }

	if ok := allowed(gw, "198.51.100.7", 30, nil); ok != 20 {
		t.Fatalf("%d of 30 served in a minute", ok)
	}
	// The limit holds before the body is read, and says when to come back.
	rec := requestFrom(gw, "198.51.100.7", strings.Repeat("x", 100_000), nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" {
		t.Errorf("over the limit: %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	// A name the client chooses does not give it a new allowance.
	for name, headers := range map[string]map[string]string{
		"session":     {"X-Session-ID": "another"},
		"forwarded":   {"X-Forwarded-For": "203.0.113.50"},
		"wrong token": {"Authorization": "Bearer " + strings.Repeat("y", 40)},
	} {
		if code := hello(gw, "198.51.100.7", headers); code != http.StatusTooManyRequests {
			t.Errorf("%s: %d", name, code)
		}
	}
	if ok := allowed(gw, "203.0.113.9", 5, nil); ok != 5 {
		t.Errorf("another client: %d of 5", ok)
	}
	// One IPv6 network is one client.
	allowed(gw, "2001:db8::1", 20, nil)
	if code := hello(gw, "2001:db8::2", nil); code != http.StatusTooManyRequests {
		t.Errorf("same /64: %d", code)
	}
	now = now.Add(time.Minute)
	if ok := allowed(gw, "198.51.100.7", 30, nil); ok != 20 {
		t.Errorf("after a minute: %d", ok)
	}
}

func TestRedTeamTokenHasItsOwnLimit(t *testing.T) {
	t.Setenv("ADM_REDTEAM_TOKEN", redteamToken)
	gw := limitedGateway(t)
	auth := map[string]string{"Authorization": "Bearer " + redteamToken}
	// The allowance belongs to the token, wherever it is used from.
	if ok := allowed(gw, "198.51.100.7", 100, auth) + allowed(gw, "203.0.113.9", 100, auth); ok != 180 {
		t.Errorf("%d served with the token", ok)
	}
	if ok := allowed(gw, "198.51.100.7", 30, nil); ok != 20 {
		t.Errorf("without the token: %d", ok)
	}
}

func TestNoRedTeamLimitUnlessATokenIsSet(t *testing.T) {
	for name, value := range map[string]string{"unset": "", "short": "short"} {
		t.Setenv("ADM_REDTEAM_TOKEN", value)
		gw := limitedGateway(t)
		if ok := allowed(gw, "198.51.100.7", 30, map[string]string{"Authorization": "Bearer " + value}); ok != 20 {
			t.Errorf("%s: %d", name, ok)
		}
	}
}

func TestRateCountersAreBounded(t *testing.T) {
	limiter := newRateLimiter()
	for i := range maxRateClients + 500 {
		limiter.take(fmt.Sprint(i), chatPerMinute)
	}
	if len(limiter.clients) != maxRateClients || limiter.order.Len() != maxRateClients {
		t.Errorf("%d counters, %d in order", len(limiter.clients), limiter.order.Len())
	}
}
