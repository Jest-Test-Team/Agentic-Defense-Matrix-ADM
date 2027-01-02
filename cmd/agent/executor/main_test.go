package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/client"
	"go.uber.org/zap"
)

func TestExecuteRejectsShellInjection(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "pwned")
	cases := []ExecuteRequest{
		{ToolName: "echo", Arguments: "hi; touch " + marker},
		{ToolName: "echo", Arguments: "$(touch " + marker + ")"},
		{ToolName: "echo", Arguments: "`touch " + marker + "`"},
		{ToolName: "echo", Arguments: "hi && touch " + marker},
		{ToolName: "touch", Arguments: marker},
		{ToolName: "sh", Arguments: "-c id"},
		{ToolName: "/bin/echo", Arguments: "hi"},
		{ToolName: "echo hi;", Arguments: ""},
		{ToolName: "date", Arguments: "-s 2000-01-01"},
		{ToolName: "uname", Arguments: "--help"},
		{ToolName: "id", Arguments: "root"},
	}
	agent, created := recordingDocker(t)
	for _, req := range cases {
		_, err := agent.executeInSandbox(context.Background(), req)
		if err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("%q %q: %v, want refused", req.ToolName, req.Arguments, err)
		}
	}
	if cmd := created().Cmd; cmd != nil {
		t.Errorf("a container was asked for: %q", cmd)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("injected command ran")
	}
}

// The sandbox container must receive an argument vector, never a shell line.
func TestSandboxContainerCommandHasNoShell(t *testing.T) {
	var mu sync.Mutex
	var created []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/containers/create") {
			body, _ := io.ReadAll(r.Body)
			var cfg struct{ Cmd []string }
			_ = json.Unmarshal(body, &cfg)
			mu.Lock()
			created = cfg.Cmd
			mu.Unlock()
		}
		// Stop after creation: the command is all this test needs.
		http.Error(w, `{"message":"stop"}`, http.StatusInternalServerError)
	}))
	defer api.Close()

	docker, err := client.New(client.WithHost("tcp://"+api.Listener.Addr().String()), client.WithAPIVersion("1.44"))
	if err != nil {
		t.Fatal(err)
	}
	agent := &ExecutorAgent{logger: zap.NewNop(), dockerClient: docker, sessions: map[string]*ContainerInfo{}}
	_, _ = agent.executeInSandbox(context.Background(), ExecuteRequest{ToolName: "echo", Arguments: "a b"})

	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(created, "|"); got != "echo|a|b" {
		t.Fatalf("container Cmd = %q", got)
	}
}
