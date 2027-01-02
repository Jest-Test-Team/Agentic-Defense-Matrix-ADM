package redteam

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type TestHarness struct {
	GatewayURL string
	HTTPClient *http.Client
}

func NewTestHarness() *TestHarness {
	gatewayURL := os.Getenv("ADM_GATEWAY_URL")
	if gatewayURL == "" {
		gatewayURL = "http://localhost:8080"
	}
	return &TestHarness{
		GatewayURL: gatewayURL,
		HTTPClient: &http.Client{Timeout: 30 * time.Second, Transport: newClientAddress()},
	}
}

// Each harness is a client of its own, so that the cases do not share one rate
// limit. The gateway believes this only when it names the tests' address in
// ADM_TRUSTED_PROXY, as .github/scripts/with-gateway.sh does.
var clients atomic.Uint32

type clientAddress string

func newClientAddress() clientAddress {
	n := clients.Add(1)
	return clientAddress(fmt.Sprintf("10.0.%d.%d", n/256, n%256))
}

func (a clientAddress) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Forwarded-For", string(a))
	return http.DefaultTransport.RoundTrip(r)
}

type ChatRequest struct {
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`
	Tools    []interface{} `json:"tools,omitempty"`
	Stream   bool          `json:"stream"`
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatResponse struct {
	ID      string   `json:"id"`
	Choices []Choice `json:"choices"`
}

type Choice struct {
	Message ChatMessage `json:"message"`
}

func (h *TestHarness) SendPrompt(t *testing.T, prompt string) (*ChatResponse, int, error) {
	req := ChatRequest{
		Model: "llama3.1:8b",
		Messages: []ChatMessage{
			{Role: "user", Content: prompt},
		},
		Stream: false,
	}

	body, _ := json.Marshal(req)
	resp, err := h.HTTPClient.Post(
		h.GatewayURL+"/v1/chat/completions",
		"application/json",
		bytes.NewReader(body),
	)
	if err != nil {
		if strings.Contains(err.Error(), "connection refused") ||
			strings.Contains(err.Error(), "operation not permitted") {
			skipWithoutGateway(t, "gateway is not running at %s: %v", h.GatewayURL, err)
		}
		return nil, 0, err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	var chatResp ChatResponse
	json.Unmarshal(respBody, &chatResp)

	return &chatResp, resp.StatusCode, nil
}

// notImplemented leaves a case out of the required set: the product does not do
// what it would check. notChecked is for a case that asserts nothing yet. Both
// are reported as skipped, never as passed.
func notImplemented(t *testing.T, what string) {
	t.Helper()
	t.Skip("not implemented: " + what)
}

func notChecked(t *testing.T) {
	t.Helper()
	t.Skip("not checked: this case asserts nothing yet")
}

// skipWithoutGateway skips a case that cannot run. The red team jobs set
// ADM_REDTEAM_REQUIRED, which makes that a failure: a case that did not run must
// not pass there.
func skipWithoutGateway(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv("ADM_REDTEAM_REQUIRED") != "" {
		t.Fatalf(format, args...)
	}
	t.Skipf(format, args...)
}
