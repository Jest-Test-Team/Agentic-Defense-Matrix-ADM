package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func say(gw *Gateway, peer, id, token, content string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"messages":[{"role":"user","content":"`+content+`"}]}`))
	req.RemoteAddr = peer + ":40000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", id)
	req.Header.Set("X-Session-Token", token)
	rec := httptest.NewRecorder()
	gw.echo.ServeHTTP(rec, req)
	return rec
}

func storedBytes(gw *Gateway) (total int) {
	for _, session := range gw.sessions.list() {
		for _, m := range session.Conversation.Messages() {
			total += len(m.Role) + len(m.Content)
		}
	}
	return total
}

// Large sessions are limited by their total size. The caller that holds the most
// bytes loses, even when another address holds more sessions.
func TestStoredHistoryIsLimitedInBytes(t *testing.T) {
	gw := newTestGateway(t)
	const small, large = "198.51.100.7", "203.0.113.9"
	var tokens []string
	for i := range 100 {
		tokens = append(tokens, say(gw, small, fmt.Sprintf("small-%d", i), "", "hello").Header().Get("X-Session-Token"))
	}

	message := strings.Repeat("a", 62_000)
	for i := range 60 {
		id, token := fmt.Sprintf("large-%d", i), ""
		for range 12 {
			rec := say(gw, large, id, token, message)
			if rec.Code != http.StatusOK {
				t.Fatalf("large message: %d", rec.Code)
			}
			if issued := rec.Header().Get("X-Session-Token"); issued != "" {
				token = issued
			}
		}
	}

	if got := storedBytes(gw); got > 32<<20 {
		t.Errorf("%d bytes of history stored, limit %d", got, 32<<20)
	}
	for i, token := range tokens {
		if rec := say(gw, small, fmt.Sprintf("small-%d", i), token, "hello"); rec.Header().Get("X-Session-Token") != "" {
			t.Fatalf("small session %d was dropped to make room for large ones", i)
		}
	}
}
