//go:build integration

// Contract: against a real Docker daemon, POST /servers/test starts a
// test-labeled container for a container-stdio spec, streams the pull,
// start, connect, discover, and list steps and the echo tool names, and
// leaves no container behind; GET /servers/{id}/logs of a running container
// server replays the container stderr as line events.
// Defect: a test container that survives the stream (leak), a missing step
// event, or a logs stream that does not reach the container ring.
// No stronger test covers this: the remote stream tests never start a
// container, and docker and upstream tests never see the HTTP streams.
// Requires SIGNALBOX_IT=1 with DOCKER_HOST pointed at a daemon or proxy.
package api

import (
	"archive/tar"
	"bytes"
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"signalbox/internal/docker"
)

// fixtureImage is the stock image into which the hook copies echo-mcp.
const fixtureImage = "gcr.io/distroless/static-debian13:nonroot"

// itRuntime connects a runtime whose containers receive the echo-mcp binary.
func itRuntime(t *testing.T, installID string) *docker.Runtime {
	t.Helper()
	if os.Getenv("SIGNALBOX_IT") != "1" {
		t.Skip("set SIGNALBOX_IT=1 to run daemon integration tests")
	}
	// bin holds the fixture binary built for the daemon platform.
	bin := filepath.Join(t.TempDir(), "echo-mcp")
	// build compiles the fixture without cgo for linux.
	build := exec.Command("go", "build", "-o", bin, "signalbox/test/fixtures/echo-mcp")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build echo-mcp: %v\n%s", err, out)
	}
	// data holds the fixture binary bytes.
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatalf("read fixture binary: %v", err)
	}
	// rt is the runtime under test.
	rt := docker.New(installID)
	rt.SetPreStartHook(func(ctx context.Context, cli *client.Client, id string) error {
		// buf holds the tar archive with the binary at mode 0755.
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		if err := tw.WriteHeader(&tar.Header{Name: "echo-mcp", Mode: 0o755, Size: int64(len(data))}); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
		if err := tw.Close(); err != nil {
			return err
		}
		_, err := cli.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: &buf})
		return err
	})
	// connectCtx bounds the daemon dial.
	connectCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := rt.Connect(connectCtx); err != nil {
		t.Fatalf("Connect() = %v", err)
	}
	t.Cleanup(func() {
		// cleanCtx bounds the removal of leftover containers.
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanCancel()
		_ = rt.RemoveOrphans(cleanCtx)
		_ = rt.Close()
	})
	return rt
}

// stdioSpec returns a container-stdio spec that runs echo-mcp.
func stdioSpec() map[string]any {
	return map[string]any{
		"kind": "container-stdio", "env": []any{},
		"container": map[string]any{"image": fixtureImage, "command": []any{"/echo-mcp"}, "args": []any{}},
	}
}

func TestIntegrationServerTest_ContainerStdioLeavesNoContainer(t *testing.T) {
	rt := itRuntime(t, "it-api-test")
	e := newEnvOpts(t, envOpts{rt: rt})
	cookie := e.login()

	conn := e.openSSEWithin(3*time.Minute, http.MethodPost, "/api/v1/servers/test", map[string]any{"slug": "itprobe", "callTimeoutMs": 20000, "spec": stdioSpec()}, cookie)
	// steps holds the step events in arrival order.
	var steps []stepOf
	// last holds the event that ended the step sequence.
	var last sseEvent
	for {
		ev := conn.mustNext()
		if ev.name == "pull_progress" {
			continue
		}
		if ev.name != "step" {
			last = ev
			break
		}
		// st holds one decoded step event.
		var st stepOf
		ev.decode(t, &st)
		steps = append(steps, st)
	}
	// want holds the literal step sequence of a container test.
	want := []stepOf{
		{"pull", "running"}, {"pull", "ok"}, {"start", "running"}, {"start", "ok"},
		{"connect", "running"}, {"connect", "ok"}, {"discover", "running"}, {"discover", "ok"},
		{"list", "running"}, {"list", "ok"},
	}
	if !reflect.DeepEqual(steps, want) {
		t.Fatalf("steps = %v, want %v", steps, want)
	}
	if last.name != "result" {
		t.Fatalf("final event = %q %s, want result", last.name, last.data)
	}
	// result holds the decoded result.
	var result struct {
		Era   string `json:"era"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	last.decode(t, &result)
	// names holds the sorted tool names.
	var names []string
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	if want := []string{"add_tool", "ask_name", "echo", "fail", "progress", "slow"}; !reflect.DeepEqual(names, want) || result.Era != "legacy" {
		t.Fatalf("result = era %q tools %v, want legacy %v", result.Era, names, want)
	}
	conn.expectEnd()

	if left := testContainers(t, "it-api-test"); len(left) != 0 {
		t.Fatalf("test containers left after the stream ended: %v", left)
	}
}

// testContainers lists the names of containers that carry the test role
// label and the install label, running or not.
func testContainers(t *testing.T, installID string) []string {
	t.Helper()
	// cli holds an engine client from the environment.
	cli, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatalf("client.New() = %v", err)
	}
	defer cli.Close()
	// listCtx bounds the daemon list.
	listCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// found holds the labeled containers.
	found, err := cli.ContainerList(listCtx, client.ContainerListOptions{
		All: true,
		Filters: make(client.Filters).
			Add("label", docker.LabelInstall+"="+installID).
			Add("label", docker.LabelRole+"="+docker.LabelValueTest),
	})
	if err != nil {
		t.Fatalf("ContainerList() = %v", err)
	}
	// names holds the container names.
	var names []string
	// item holds one listed container.
	for _, item := range found.Items {
		names = append(names, item.Names...)
	}
	return names
}

func TestIntegrationServerLogs_ReplaysContainerStderr(t *testing.T) {
	rt := itRuntime(t, "it-api-logs")
	e := newEnvOpts(t, envOpts{rt: rt})
	cookie := e.login()
	// r holds the create response.
	r := e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "itlogs", "displayName": "itlogs", "enabled": true, "profileIds": []any{}, "spec": stdioSpec(),
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create = %d: %s", r.status, r.body)
	}
	// created holds the new server ID.
	var created struct {
		ID string `json:"id"`
	}
	r.decode(t, &created)
	e.waitCaps(created.ID)

	conn := e.openSSEWithin(time.Minute, http.MethodGet, "/api/v1/servers/"+created.ID+"/logs", nil, cookie)
	if conn.status != http.StatusOK {
		t.Fatalf("GET logs = %d, want 200", conn.status)
	}
	// ev holds the first replayed line.
	ev := conn.mustNext()
	// line holds the decoded log line.
	var line struct {
		Line string `json:"line"`
	}
	ev.decode(t, &line)
	if ev.name != "line" || line.Line != "echo-mcp ready" {
		t.Fatalf("first event = %q %+v, want line \"echo-mcp ready\"", ev.name, line)
	}
}
