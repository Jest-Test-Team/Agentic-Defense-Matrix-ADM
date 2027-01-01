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

	"github.com/docker/docker/client"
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
	agent := &ExecutorAgent{logger: zap.NewNop()}
	for _, req := range cases {
		if out, err := agent.executeInSandbox(context.Background(), req); err == nil {
			t.Errorf("%q %q: accepted, output %q", req.ToolName, req.Arguments, out)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("injected command ran")
	}
}

func TestExecuteRunsAllowedTool(t *testing.T) {
	agent := &ExecutorAgent{logger: zap.NewNop()}
	out, err := agent.executeInSandbox(context.Background(), ExecuteRequest{ToolName: "echo", Arguments: "hello world"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "hello world\n" {
		t.Fatalf("output = %q", out)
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

	docker, err := client.NewClientWithOpts(client.WithHost("tcp://"+api.Listener.Addr().String()), client.WithVersion("1.44"))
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
