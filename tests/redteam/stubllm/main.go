// Command stubllm stands in for what the red team cases cannot have in CI: an
// Ollama server, whose reply repeats the last message, and a Docker API that
// records the container it is asked to create and starts nothing.
package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

func model(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	reply := "stub reply"
	if n := len(req.Messages); n > 0 {
		reply += ": " + req.Messages[n-1].Content
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"model": "stub", "done": true,
		"message": map[string]string{"role": "assistant", "content": reply},
	})
}

func docker() http.Handler {
	var mu sync.Mutex
	last := []byte(`{}`)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/last-create":
			_, _ = w.Write(last)
		case strings.HasSuffix(r.URL.Path, "/containers/create"):
			last, _ = io.ReadAll(r.Body)
			http.Error(w, `{"message":"stub: no containers here"}`, http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	})
}

func serve(addr string, handler http.Handler) {
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func main() {
	go serve(os.Getenv("STUBDOCKER_ADDR"), docker())
	serve(os.Getenv("STUBLLM_ADDR"), http.HandlerFunc(model))
}
