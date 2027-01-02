package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adm/pkg/battle"
)

func TestEachAlertIsReportedOnce(t *testing.T) {
	list := `{"id":"a1","rule_name":"r","severity":"high"}`
	var emitted, other int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/alerts":
			_, _ = w.Write([]byte(`{"alerts":[` + list + `]}`))
		case "/ingest":
			emitted++
		default:
			other++
		}
	}))
	defer server.Close()
	t.Setenv("ADM_ANALYSIS_URL", server.URL)
	t.Setenv("ADM_REDIS_URL", "")

	g := &greenTeam{cfg: config{siemURL: server.URL, gatewayURL: server.URL}, http: server.Client(), emitter: battle.NewEmitter()}
	seen := g.reportAlerts(context.Background(), nil)
	seen = g.reportAlerts(context.Background(), seen)
	list += `,{"id":"a2","rule_name":"r","severity":"high"}`
	g.reportAlerts(context.Background(), seen)

	if emitted != 2 {
		t.Errorf("%d detections for 2 alerts", emitted)
	}
	if other != 0 {
		t.Errorf("%d other calls; alerts must not trigger an action", other)
	}
}
