package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adm/pkg/battle"
	"github.com/adm/pkg/llmops"
)

func TestRevokeSendsTheAdminToken(t *testing.T) {
	var got string
	gateway := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
	}))
	defer gateway.Close()
	t.Setenv("ADM_ADMIN_TOKEN", "admin-token-0123456789abcdef0123456789ab")
	t.Setenv("ADM_ANALYSIS_URL", "")
	t.Setenv("ADM_REDIS_URL", "")

	g := &greenTeam{cfg: config{gatewayURL: gateway.URL}, http: gateway.Client(), emitter: battle.NewEmitter()}
	g.revokeSession(context.Background(), battle.Event{SessionID: "s1"}, llmops.TriageResult{})

	if got != "Bearer admin-token-0123456789abcdef0123456789ab" {
		t.Fatalf("authorization = %q", got)
	}
}
