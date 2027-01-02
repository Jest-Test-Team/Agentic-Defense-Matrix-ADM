package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// chatFrom sends one chat message as the given network peer.
func chatFrom(gw *Gateway, peer, forwardedFor, id, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`))
	req.RemoteAddr = peer + ":40000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", id)
	req.Header.Set("X-Session-Token", token)
	if forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", forwardedFor)
	}
	rec := httptest.NewRecorder()
	gw.echo.ServeHTTP(rec, req)
	return rec
}

// busy starts more sessions than the store holds and uses each one twice.
func busy(t *testing.T, gw *Gateway, peer, forwardedFor string) {
	t.Helper()
	for i := range maxSessions + 100 {
		id := fmt.Sprintf("other-%d", i)
		first := chatFrom(gw, peer, forwardedFor, id, "")
		if first.Code != http.StatusOK {
			t.Fatalf("other caller: %d", first.Code)
		}
		chatFrom(gw, peer, forwardedFor, id, first.Header().Get("X-Session-Token"))
	}
}

// kept reports whether the session that issued token still has its history.
func kept(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Errorf("owner got %d", rec.Code)
	} else if rec.Header().Get("X-Session-Token") != "" {
		t.Error("session was lost: the owner was given a new one")
	}
}

func TestOneCallerCannotDisplaceOrBlockAnother(t *testing.T) {
	gw := newTestGateway(t)
	const owner, other = "198.51.100.7", "203.0.113.9"
	token := chatFrom(gw, owner, "", "mine", "").Header().Get("X-Session-Token")

	busy(t, gw, other, "")
	chatFrom(gw, other, "", "mine", "")  // same id as the owner's
	chatFrom(gw, other, "", "later", "") // an id the owner has not used yet

	kept(t, chatFrom(gw, owner, "", "mine", token))
	if rec := chatFrom(gw, owner, "", "later", ""); rec.Code != http.StatusOK {
		t.Errorf("first use of an id somebody else took: %d", rec.Code)
	}
}

func TestCallersBehindTheProxyAreToldApart(t *testing.T) {
	const proxy = "172.18.0.5"
	t.Setenv("ADM_TRUSTED_PROXY", proxy)
	gw := newTestGateway(t)
	token := chatFrom(gw, proxy, "198.51.100.7", "mine", "").Header().Get("X-Session-Token")
	busy(t, gw, proxy, "203.0.113.9")
	kept(t, chatFrom(gw, proxy, "198.51.100.7", "mine", token))
}

// A peer on the internet cannot pass itself off as many clients.
func TestForwardedForFromAPublicPeerIsIgnored(t *testing.T) {
	gw := newTestGateway(t)
	token := chatFrom(gw, "198.51.100.7", "", "mine", "").Header().Get("X-Session-Token")
	for i := range maxSessions + 100 {
		chatFrom(gw, "203.0.113.9", fmt.Sprintf("2001:db8:%x::1", i), fmt.Sprint(i), "")
	}
	kept(t, chatFrom(gw, "198.51.100.7", "", "mine", token))
}

func TestOnlyTheNamedProxyMaySayWhoTheClientIs(t *testing.T) {
	for _, tc := range []struct{ trusted, peer, want string }{
		{"", "172.18.0.5", "172.18.0.5"},
		{"172.18.0.5", "172.18.0.5", "198.51.100.7"},
		{"172.18.0.5", "172.18.0.9", "172.18.0.9"},
		{"172.18.0.5", "127.0.0.1", "127.0.0.1"},
		{"localhost", "127.0.0.1", "198.51.100.7"},
		{"no-such-host.invalid", "172.18.0.5", "172.18.0.5"},
		{"no-such-host.invalid, 172.18.0.5", "172.18.0.5", "198.51.100.7"},
	} {
		t.Setenv("ADM_TRUSTED_PROXY", tc.trusted)
		gw := newTestGateway(t)
		req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)
		req.RemoteAddr = tc.peer + ":40000"
		// The proxy appends the address it saw; anything before it came from the client.
		req.Header.Set("X-Forwarded-For", "192.0.2.1, 198.51.100.7")
		if got := gw.echo.NewContext(req, httptest.NewRecorder()).RealIP(); got != tc.want {
			t.Errorf("trusted %q, peer %s: client %s, want %s", tc.trusted, tc.peer, got, tc.want)
		}
	}
}
