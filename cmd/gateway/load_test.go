package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// heldGateway answers chat requests only once release is called.
func heldGateway(t *testing.T) (gw *Gateway, waiting *atomic.Int32, release func()) {
	t.Helper()
	gate := make(chan struct{})
	waiting = &atomic.Int32{}
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		waiting.Add(1)
		<-gate
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"ok"}}`))
	}))
	release = sync.OnceFunc(func() { close(gate) })
	t.Cleanup(llm.Close)
	t.Cleanup(release)
	t.Setenv("ADM_LLM_MODE", "ollama")
	t.Setenv("ADM_LLM_BASE_URL", llm.URL)
	t.Setenv("ADM_LLM_FALLBACK_BASE_URL", "")
	gw, err := NewGateway()
	if err != nil {
		t.Fatal(err)
	}
	return gw, waiting, release
}

type watchedBody struct {
	io.Reader
	read atomic.Bool
}

func (b *watchedBody) Read(p []byte) (int, error) {
	b.read.Store(true)
	return b.Reader.Read(p)
}

func ask(gw *Gateway, peer string) (*httptest.ResponseRecorder, *watchedBody) {
	body := &watchedBody{Reader: strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`)}
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", body)
	req.RemoteAddr = peer + ":40000"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	gw.echo.ServeHTTP(rec, req)
	return rec, body
}

func TestChatRequestsInFlightAreLimited(t *testing.T) {
	gw, waiting, release := heldGateway(t)
	var wg sync.WaitGroup
	var failed atomic.Int32
	hold := func(peer string, n int) {
		want := waiting.Load() + int32(n)
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if rec, _ := ask(gw, peer); rec.Code != http.StatusOK {
					failed.Add(1)
				}
			}()
		}
		for deadline := time.Now().Add(5 * time.Second); waiting.Load() < want; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: requests did not reach the model", peer)
			}
		}
	}
	refused := func(peer string, status int) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			rec, body := ask(gw, peer)
			if rec.Code != status || rec.Header().Get("Retry-After") == "" {
				t.Errorf("%s: %d, want %d with Retry-After", peer, rec.Code, status)
			}
			if body.read.Load() {
				t.Errorf("%s: the body of a refused request was read", peer)
			}
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Errorf("%s: not refused", peer)
		}
	}

	hold("198.51.100.1", 8)
	refused("198.51.100.1", http.StatusTooManyRequests)
	for i := 2; i <= 4; i++ { // others are still served
		hold(fmt.Sprintf("198.51.100.%d", i), 8)
	}
	refused("198.51.100.5", http.StatusServiceUnavailable)

	release()
	wg.Wait()
	if failed.Load() != 0 {
		t.Errorf("%d admitted requests failed", failed.Load())
	}
	if rec, _ := ask(gw, "198.51.100.1"); rec.Code != http.StatusOK {
		t.Errorf("after the others finished: %d", rec.Code)
	}
}

// A sender that stalls must not keep its place, and a slow model must not be cut off.
func TestSlowBodiesAreDroppedAndSlowAnswersAreNot(t *testing.T) {
	gw, _, release := heldGateway(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gw.echo.Server.Handler = gw.echo
	go func() { _ = gw.echo.Server.Serve(l) }()
	t.Cleanup(func() { _ = gw.echo.Server.Close() })

	answer := make(chan int, 1)
	go func() {
		res, err := http.Post("http://"+l.Addr().String()+"/v1/chat/completions", "application/json",
			strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`))
		if err != nil {
			answer <- 0
			return
		}
		_ = res.Body.Close()
		answer <- res.StatusCode
	}()

	stalled, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer stalled.Close()
	_, _ = stalled.Write([]byte("POST /v1/chat/completions HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{"))
	_ = stalled.SetReadDeadline(time.Now().Add(15 * time.Second))
	start := time.Now()
	if _, err := io.ReadAll(stalled); err != nil {
		t.Errorf("stalled request still open after %s", time.Since(start).Round(time.Second))
	}

	time.Sleep(time.Second)
	release()
	if code := <-answer; code != http.StatusOK {
		t.Errorf("slow answer: %d", code)
	}
}

func TestToolRequestsHaveABodyLimit(t *testing.T) {
	gw := newTestGateway(t)
	body := `{"tool_name":"` + strings.Repeat("a", 100_000) + `"}`
	if rec := request(gw, http.MethodPost, "/v1/tools/execute", body, nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized tool request: %d", rec.Code)
	}
}
