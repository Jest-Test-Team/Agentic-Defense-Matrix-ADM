package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestSIEM(t *testing.T) *SIEMEngine {
	t.Helper()
	t.Setenv("ADM_REDIS_URL", "redis://127.0.0.1:1")
	engine, err := NewSIEMEngine()
	if err != nil {
		t.Fatal(err)
	}
	go engine.consumeRingBuffer()
	return engine
}

func send(engine *SIEMEngine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.echo.ServeHTTP(rec, req)
	return rec
}

// alerts returns the stored alerts once the events sent so far have been read.
func alerts(t *testing.T, engine *SIEMEngine) []map[string]any {
	t.Helper()
	for engine.ringBuffer.GetStats().Length > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
	var got struct{ Alerts []map[string]any }
	if err := json.Unmarshal(send(engine, http.MethodGet, "/api/v1/alerts", "").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got.Alerts
}

func event(session, client string) string {
	return fmt.Sprintf(`{"ID":"e","SessionID":%q,"EventType":"prompt_injection","Labels":{"client":%q}}`, session, client)
}

func TestThresholdRecordsAnAlert(t *testing.T) {
	engine := newTestSIEM(t)
	for i := range 4 {
		if rec := send(engine, http.MethodPost, "/api/v1/events", event(fmt.Sprint(i), "one")); rec.Code != http.StatusCreated {
			t.Fatalf("event: %d %s", rec.Code, rec.Body)
		}
	}
	send(engine, http.MethodPost, "/api/v1/events", event("other", "two"))
	if got := alerts(t, engine); len(got) != 0 {
		t.Fatalf("below the threshold: %v", got)
	}
	// Events of one client count together, whatever session they name.
	send(engine, http.MethodPost, "/api/v1/events", event("5", "one"))
	got := alerts(t, engine)
	if len(got) != 1 || got[0]["rule_id"] != "rule_001" || got[0]["id"] == "" || got[0]["severity"] != "high" {
		t.Fatalf("alerts: %v", got)
	}
}

func TestAlertsAndCountersAreBounded(t *testing.T) {
	engine := newTestSIEM(t)
	batch := make([]string, 100)
	for i := range 120 {
		for j := range batch {
			batch[j] = fmt.Sprintf(`{"SessionID":"s%d","EventType":"syscall_anomaly"}`, i*100+j)
		}
		send(engine, http.MethodPost, "/api/v1/events/batch", "["+strings.Join(batch, ",")+"]")
	}
	if got := alerts(t, engine); len(got) != 1000 {
		t.Errorf("%d alerts kept, want the newest 1000", len(got))
	}
	// Events that never reach a threshold must not pile up either.
	for i := range 120 {
		for j := range batch {
			batch[j] = fmt.Sprintf(`{"SessionID":"s%d","EventType":"api_request"}`, i*100+j)
		}
		send(engine, http.MethodPost, "/api/v1/events/batch", "["+strings.Join(batch, ",")+"]")
		alerts(t, engine)
	}
	engine.rules.mu.RLock()
	defer engine.rules.mu.RUnlock()
	if n := len(engine.rules.hits); n > 10_000 {
		t.Errorf("%d counters held", n)
	}
}

func TestEventFieldsAreValidated(t *testing.T) {
	engine := newTestSIEM(t)
	long := strings.Repeat("a", 5000)
	for name, body := range map[string]string{
		"no type":     `{"SessionID":"s"}`,
		"no session":  `{"EventType":"tool_call"}`,
		"odd type":    `{"SessionID":"s","EventType":"x\ny"}`,
		"odd session": `{"SessionID":"a\nb","EventType":"tool_call"}`,
		"long id":     `{"ID":"` + long + `","SessionID":"s","EventType":"tool_call"}`,
		"severity":    `{"SessionID":"s","EventType":"tool_call","Severity":11}`,
		"long label":  `{"SessionID":"s","EventType":"tool_call","Labels":{"k":"` + long + `"}}`,
	} {
		if rec := send(engine, http.MethodPost, "/api/v1/events", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
		if rec := send(engine, http.MethodPost, "/api/v1/events/batch", "["+body+"]"); rec.Code != http.StatusBadRequest {
			t.Errorf("%s in a batch: %d", name, rec.Code)
		}
	}
}

func TestRulesFromOutsideAreLimited(t *testing.T) {
	engine := newTestSIEM(t)
	for name, body := range map[string]string{
		"no threshold":   `{"id":"r","window_seconds":60,"enabled":true}`,
		"huge threshold": `{"id":"r","window_seconds":60,"threshold":1000000000,"enabled":true}`,
		"huge window":    `{"id":"r","window_seconds":1000000000,"threshold":2,"enabled":true}`,
	} {
		if rec := send(engine, http.MethodPost, "/api/v1/rules", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	added := 0
	for i := range 200 {
		body := fmt.Sprintf(`{"id":"extra-%d","window_seconds":60,"threshold":2}`, i)
		if send(engine, http.MethodPost, "/api/v1/rules", body).Code == http.StatusCreated {
			added++
		}
	}
	if n := len(engine.rules.List()); n != 100 || added != 94 {
		t.Errorf("%d rules, %d added", n, added)
	}
}
