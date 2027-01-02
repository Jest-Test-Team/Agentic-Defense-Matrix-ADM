package battle

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestEmitterSendsTokenAndReportsRejectionOnce(t *testing.T) {
	const token = "ingest-token-0123456789abcdef0123456789"
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	t.Setenv("ADM_ANALYSIS_URL", server.URL)
	t.Setenv("ADM_REDIS_URL", "")
	t.Setenv("ADM_INGEST_TOKEN", " "+token+"\n")
	emitter := NewEmitter()
	emitter.Emit(context.Background(), &Event{})
	emitter.Emit(context.Background(), &Event{})

	if len(got) != 2 || got[0] != "Bearer "+token {
		t.Fatalf("authorization headers = %q", got)
	}
	if n := strings.Count(logs.String(), "HTTP 401"); n != 1 {
		t.Fatalf("logged %d times: %s", n, logs.String())
	}
	if strings.Contains(logs.String(), token) {
		t.Fatal("token was logged")
	}
}
