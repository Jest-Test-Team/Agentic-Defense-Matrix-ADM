package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/client"
	"go.uber.org/zap"
)

type createRequest struct {
	Cmd        []string
	HostConfig struct {
		NetworkMode    string
		CapDrop        []string
		SecurityOpt    []string
		ReadonlyRootfs bool
	}
}

// recordingDocker is a Docker API that records the container it is asked to
// create and creates nothing.
func recordingDocker(t *testing.T) (*ExecutorAgent, func() createRequest) {
	t.Helper()
	var mu sync.Mutex
	var created createRequest
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/containers/create") {
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			_ = json.Unmarshal(body, &created)
			mu.Unlock()
		}
		http.Error(w, `{"message":"stop"}`, http.StatusInternalServerError)
	}))
	t.Cleanup(api.Close)
	docker, err := client.New(client.WithHost("tcp://"+api.Listener.Addr().String()), client.WithAPIVersion("1.44"))
	if err != nil {
		t.Fatal(err)
	}
	agent := &ExecutorAgent{logger: zap.NewNop(), dockerClient: docker, sessions: map[string]*ContainerInfo{}}
	return agent, func() createRequest {
		mu.Lock()
		defer mu.Unlock()
		return created
	}
}

func TestSandboxContainerIsRestricted(t *testing.T) {
	agent, created := recordingDocker(t)
	_, _ = agent.executeInSandbox(context.Background(), ExecuteRequest{ToolName: "id"})
	host := created().HostConfig
	if host.NetworkMode != "none" || !host.ReadonlyRootfs {
		t.Errorf("network %q, read-only root %v", host.NetworkMode, host.ReadonlyRootfs)
	}
	if !slices.Equal(host.CapDrop, []string{"ALL"}) {
		t.Errorf("capabilities dropped: %v", host.CapDrop)
	}
	if !slices.Contains(host.SecurityOpt, "no-new-privileges") {
		t.Errorf("security options: %v", host.SecurityOpt)
	}
}

func TestNothingRunsWithoutDocker(t *testing.T) {
	agent := &ExecutorAgent{logger: zap.NewNop()}
	out, err := agent.executeInSandbox(context.Background(), ExecuteRequest{ToolName: "echo", Arguments: "on-the-host"})
	if err == nil || out != "" {
		t.Errorf("ran without a sandbox: %q %v", out, err)
	}
}
