package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const adminToken = "admin-token-0123456789abcdef0123456789ab"

// newTestGateway has no rate limit, for tests that send many requests about
// something else.
func newTestGateway(t *testing.T) *Gateway {
	t.Helper()
	gw := limitedGateway(t)
	gw.chatRate.perClient = 0
	return gw
}

// limitedGateway is the gateway as it is started.
func limitedGateway(t *testing.T) *Gateway {
	t.Helper()
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"m","message":{"role":"assistant","content":"ok"},"done":true}`))
	}))
	t.Cleanup(llm.Close)
	t.Setenv("ADM_LLM_MODE", "ollama")
	t.Setenv("ADM_LLM_BASE_URL", llm.URL)
	t.Setenv("ADM_LLM_FALLBACK_BASE_URL", "")
	gw, err := NewGateway()
	if err != nil {
		t.Fatal(err)
	}
	return gw
}

func request(gw *Gateway, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	gw.echo.ServeHTTP(rec, req)
	return rec
}

func requestFrom(gw *Gateway, peer, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.RemoteAddr = net.JoinHostPort(peer, "1234")
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	gw.echo.ServeHTTP(rec, req)
	return rec
}

var adminRoutes = []struct{ method, path string }{
	{http.MethodGet, "/v1/admin/sessions"},
	{http.MethodGet, "/v1/admin/metrics"},
	{http.MethodPost, "/v1/admin/revoke/abc"},
	{http.MethodPost, "/v1/admin/update/check"},
}

func TestAdminRoutesNeedTheAdminToken(t *testing.T) {
	t.Setenv("ADM_ADMIN_TOKEN", "")
	t.Setenv("ADM_ADMIN_TOKEN_PREVIOUS", "")
	gw := newTestGateway(t)
	for _, r := range adminRoutes {
		if rec := request(gw, r.method, r.path, "", nil); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("unconfigured %s: %d", r.path, rec.Code)
		}
	}

	t.Setenv("ADM_ADMIN_TOKEN", adminToken)
	gw = newTestGateway(t)
	for _, r := range adminRoutes {
		for _, bad := range []string{"", "Bearer wrong"} {
			if rec := request(gw, r.method, r.path, "", map[string]string{"Authorization": bad}); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s with %q: %d", r.path, bad, rec.Code)
			}
		}
	}
	good := map[string]string{"Authorization": "Bearer " + adminToken}
	if rec := request(gw, http.MethodGet, "/v1/admin/sessions", "", good); rec.Code != http.StatusOK {
		t.Errorf("sessions with token: %d", rec.Code)
	}
	if rec := request(gw, http.MethodGet, "/v1/health", "", nil); rec.Code != http.StatusOK {
		t.Errorf("health: %d", rec.Code)
	}
}

func TestSessionCanOnlyBeContinuedWithItsToken(t *testing.T) {
	gw := newTestGateway(t)
	chat := func(token string) *httptest.ResponseRecorder {
		return request(gw, http.MethodPost, "/v1/chat/completions",
			`{"messages":[{"role":"user","content":"hello"}]}`,
			map[string]string{"X-Session-ID": "shared", "X-Session-Token": token})
	}

	first := chat("")
	token := first.Header().Get("X-Session-Token")
	if first.Code != http.StatusOK || len(token) != 64 {
		t.Fatalf("first request: %d, token %q", first.Code, token)
	}
	for _, other := range []string{"", "guess"} {
		rec := chat(other)
		if issued := rec.Header().Get("X-Session-Token"); rec.Code != http.StatusOK || issued == "" || issued == token {
			t.Errorf("with %q: %d, token %q; want a separate session", other, rec.Code, issued)
		}
	}
	if rec := chat(token); rec.Code != http.StatusOK {
		t.Fatalf("owner: %d %s", rec.Code, rec.Body)
	}
	var lengths []int
	for _, session := range gw.sessions.list() {
		lengths = append(lengths, session.Conversation.Length())
	}
	slices.Sort(lengths)
	if !slices.Equal(lengths, []int{2, 2, 4}) {
		t.Errorf("history lengths %v, want the owner's 4 and two separate sessions", lengths)
	}
}

func TestSessionStoreIsBounded(t *testing.T) {
	store := newSessionStore()
	clock := time.Unix(0, 0)
	var wg sync.WaitGroup
	var mu sync.Mutex
	store.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(time.Millisecond)
		return clock
	}
	for i := range maxSessions * 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := store.open(fmt.Sprint(i), "", "one"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if store.count() != maxSessions {
		t.Fatalf("%d sessions, limit %d", store.count(), maxSessions)
	}

	// An idle session is gone: the same id starts afresh with a new token.
	clock = clock.Add(sessionIdleTimeout)
	if _, token, err := store.open("1", "", "one"); err != nil || token == "" {
		t.Fatalf("expired session: %q %v", token, err)
	}
}
