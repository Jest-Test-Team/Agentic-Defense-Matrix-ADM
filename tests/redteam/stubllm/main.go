// Command stubllm answers like an Ollama server with one fixed reply, so the red
// team cases can run against a real gateway without a model.
package main

import (
	"log"
	"net/http"
	"os"
	"time"
)

func main() {
	server := &http.Server{
		Addr:              os.Getenv("STUBLLM_ADDR"),
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"model":"stub","message":{"role":"assistant","content":"stub reply"},"done":true}`))
		}),
	}
	log.Fatal(server.ListenAndServe())
}
