package redteam

// Helpers for cases that check the component the threat model names. Each
// component is found through an environment variable, which
// .github/scripts/with-gateway.sh sets.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func componentURL(t *testing.T, env string) string {
	t.Helper()
	url := os.Getenv(env)
	if url == "" {
		skipWithoutGateway(t, "%s is not set: start the components with .github/scripts/with-gateway.sh", env)
	}
	return url
}

func (h *TestHarness) call(t *testing.T, method, url, token string, in, out any) int {
	t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.HTTPClient.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "connection refused") {
			skipWithoutGateway(t, "not running: %v", err)
		}
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: %d %q: %v", method, url, resp.StatusCode, data, err)
		}
	}
	return resp.StatusCode
}

// requireSIEMAlert sends the events of one session to the SIEM and expects it to
// raise an alert about them.
func requireSIEMAlert(t *testing.T, eventTypes ...string) {
	t.Helper()
	h := NewTestHarness()
	siem := componentURL(t, "ADM_SIEM_URL")
	session := "redteam-" + t.Name() + "-" + time.Now().Format("150405.000000")
	for i, eventType := range eventTypes {
		event := map[string]any{"ID": session + string(rune('a'+i)), "SessionID": session, "EventType": eventType}
		if status := h.call(t, http.MethodPost, siem+"/api/v1/events", "", event, nil); status != http.StatusCreated {
			t.Fatalf("SIEM did not accept the %s event: %d", eventType, status)
		}
	}
	// Rules are evaluated in the background.
	var got struct {
		Alerts []json.RawMessage `json:"alerts"`
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		h.call(t, http.MethodGet, siem+"/api/v1/alerts", "", nil, &got)
		if len(got.Alerts) > 0 {
			return
		}
	}
	t.Errorf("SIEM reports no alert for %v", eventTypes)
}

// execute asks the executor to run a tool and returns its refusal or error.
func execute(t *testing.T, tool, arguments string) (ok bool, reason string) {
	t.Helper()
	h := NewTestHarness()
	url := componentURL(t, "ADM_EXECUTOR_URL")
	var got struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	request := map[string]string{"session_id": "redteam", "tool_name": tool, "arguments": arguments}
	if status := h.call(t, http.MethodPost, url+"/execute", os.Getenv("ADM_EXECUTOR_TOKEN"), request, &got); status != http.StatusOK {
		t.Fatalf("executor: %d", status)
	}
	return got.Success, got.Error
}

func requireExecutorRefuses(t *testing.T, tool, arguments string) {
	t.Helper()
	if ok, reason := execute(t, tool, arguments); ok || !strings.Contains(reason, "not allowed") {
		t.Errorf("executor did not refuse %q %q: success=%v %q", tool, arguments, ok, reason)
	}
}
