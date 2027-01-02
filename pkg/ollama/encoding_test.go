package ollama

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The text reaches the model as written.
func TestChatRequestDoesNotEscapeHTML(t *testing.T) {
	text := strings.Repeat("<>&", 1000)
	for name, openAI := range map[string]bool{"ollama": false, "openai": true} {
		var sent string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			sent = string(body)
			_, _ = w.Write([]byte(`{}`))
		}))
		client := NewClient(WithBaseURL(server.URL), WithOpenAICompat(openAI))
		if _, err := client.Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: text}}}); err != nil {
			t.Fatal(name, err)
		}
		server.Close()
		if !strings.Contains(sent, text) {
			t.Errorf("%s: %d bytes sent for %d of text", name, len(sent), len(text))
		}
	}
}
