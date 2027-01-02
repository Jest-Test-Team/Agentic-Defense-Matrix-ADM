package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adm/pkg/battle"
	"github.com/adm/pkg/redteam"
)

func TestThrottledIsNotAnAttackResult(t *testing.T) {
	if got := classify(http.StatusTooManyRequests, nil, nil); got != "throttled" {
		t.Errorf("429 counted as %q", got)
	}
	var auth string
	var ingested int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ingest" {
			ingested++
			return
		}
		auth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	t.Setenv("ADM_GATEWAY_URL", server.URL)
	t.Setenv("ADM_ANALYSIS_URL", server.URL)
	t.Setenv("ADM_REDIS_URL", "")
	t.Setenv("ADM_REDTEAM_TOKEN", "redteam-token-0123456789abcdef0123456789")

	c := &campaign{cfg: loadConfig(), emitter: battle.NewEmitter(), client: server.Client()}
	c.attack(context.Background(), redteam.AttackVariant{Endpoint: redteam.EndpointChat, Payload: "p"}, "", 0, "", "deterministic")

	if auth != "Bearer redteam-token-0123456789abcdef0123456789" {
		t.Errorf("authorization = %q", auth)
	}
	if ingested != 0 {
		t.Errorf("%d attack results recorded for a throttled request", ingested)
	}
}
