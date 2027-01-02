package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	currentToken  = "current-token-0123456789abcdef0123456789"
	previousToken = "previous-token-0123456789abcdef012345678"
)

func call(t *testing.T, method, path, authorization string) (int, string) {
	t.Helper()
	agent, err := NewExecutorAgent()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(`{"tool_name":"echo","session_id":"none"}`))
	req.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	agent.echo.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestProtectedRoutesAreDisabledWithoutAToken(t *testing.T) {
	for _, configured := range []string{"", "too-short"} {
		t.Setenv("ADM_EXECUTOR_TOKEN", configured)
		t.Setenv("ADM_EXECUTOR_TOKEN_PREVIOUS", "")
		for _, path := range []string{"/execute", "/kill"} {
			code, body := call(t, http.MethodPost, path, "Bearer "+configured)
			if code != http.StatusServiceUnavailable || !strings.Contains(body, "ADM_EXECUTOR_TOKEN") {
				t.Errorf("%q %s: %d %s", configured, path, code, body)
			}
		}
	}
}

func TestProtectedRoutesCheckTheToken(t *testing.T) {
	t.Setenv("ADM_EXECUTOR_TOKEN", currentToken)
	t.Setenv("ADM_EXECUTOR_TOKEN_PREVIOUS", previousToken)
	for _, path := range []string{"/execute", "/kill"} {
		for _, bad := range []string{"", "Bearer ", "Bearer wrong", currentToken, "Basic " + currentToken, "Bearer " + currentToken + "x"} {
			if code, _ := call(t, http.MethodPost, path, bad); code != http.StatusUnauthorized {
				t.Errorf("%s with %q: %d", path, bad, code)
			}
		}
		for _, good := range []string{"Bearer " + currentToken, "bearer " + previousToken} {
			if code, body := call(t, http.MethodPost, path, good); code == http.StatusUnauthorized || code == http.StatusServiceUnavailable {
				t.Errorf("%s with a valid token: %d %s", path, code, body)
			}
		}
	}
}

func TestHealthStaysOpen(t *testing.T) {
	t.Setenv("ADM_EXECUTOR_TOKEN", "")
	if code, _ := call(t, http.MethodGet, "/health", ""); code != http.StatusOK {
		t.Fatalf("health: %d", code)
	}
}
