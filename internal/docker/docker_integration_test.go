//go:build integration

// Contract: the runtime drives a real daemon through the full stdio and
// HTTP lifecycles against the echo-mcp fixture, and reconciliation removes
// only this installation's objects.
// Defect: a broken attach flow, URL rule, or label filter would strand or
// misroute server containers while unit tests still pass. No stronger test
// covers this: unit tests never touch the daemon.
// Requires SIGNALBOX_IT=1 with DOCKER_HOST pointed at a daemon or proxy.
package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fixtureImage is the base image that receives the test-built fixture binary.
const fixtureImage = "gcr.io/distroless/static-debian13:nonroot"

// itRuntime connects a Runtime for one test installation.
func itRuntime(t *testing.T, ctx context.Context, installID string) *Runtime {
	t.Helper()
	// r holds the runtime under test.
	r := New(installID)
	// connectCtx bounds the daemon dial.
	connectCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	if err := r.Connect(connectCtx); err != nil {
		t.Fatalf("Connect() = %v", err)
	}
	t.Cleanup(func() {
		// stopCtx bounds test shutdown cleanup.
		stopCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_ = r.StopAll(stopCtx)
		_ = r.Close()
	})
	return r
}

// itBinary builds the echo-mcp fixture for the daemon platform.
func itBinary(t *testing.T) string {
	t.Helper()
	// dir holds the built binary.
	dir := t.TempDir()
	// out holds the binary path.
	out := dir + "/echo-mcp"
	// cmd builds the fixture without cgo for linux.
	cmd := exec.Command("go", "build", "-o", out, "./test/fixtures/echo-mcp")
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build echo-mcp: %v\n%s", err, out)
	}
	return out
}

// itHook returns the pre-start hook that copies the fixture binary in.
func itHook(t *testing.T, binPath string) func(context.Context, *client.Client, string) error {
	t.Helper()
	// data holds the fixture binary bytes.
	data, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("read fixture binary: %v", err)
	}
	return func(ctx context.Context, cli *client.Client, id string) error {
		// buf holds the tar archive with the binary at mode 0755.
		var buf bytes.Buffer
		// tw writes the single-file archive.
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
		_, err = cli.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: &buf})
		return err
	}
}

// itSpec returns a fixture container spec for one test.
func itSpec(slug string, cmd []string, httpPort int) ContainerSpec {
	return ContainerSpec{
		Slug: "it" + slug, Revision: "1", Image: fixtureImage,
		Cmd: cmd, CPUs: 0.5, MemoryMiB: 128, Network: "network",
		HTTPPort: httpPort,
	}
}

// waitReadyLine waits for the fixture ready marker on the log stream.
func waitReadyLine(t *testing.T, ctx context.Context, logs *LogRing) {
	t.Helper()
	// sub receives live log lines.
	sub, cancel := logs.Subscribe()
	defer cancel()
	for _, line := range logs.Lines() {
		if strings.Contains(line, "echo-mcp ready") {
			return
		}
	}
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("ready marker missing in logs: %q", strings.Join(logs.Lines(), "\n"))
		case line, ok := <-sub:
			if !ok {
				t.Fatalf("log stream ended before ready marker")
			}
			if strings.Contains(line, "echo-mcp ready") {
				return
			}
		}
	}
}

// primeHTTP dials the container address until one dial succeeds, proving the
// data path to a freshly started container before the single handshake.
// Fresh containers on a recycled IP sometimes lose the first SYN to a stale
// neighbor entry; a blocking client connect would then pay kernel retransmit
// backoff, while a fresh dial right after succeeds. Attempts are gated only
// by their own dial timeouts and the TDS 5.4.5 deadline, with no fixed delay.
func primeHTTP(t *testing.T, ctx context.Context, addr string, deadline time.Duration) {
	t.Helper()
	// giveUp bounds priming to the TDS 5.4.5 readiness maximum.
	giveUp := time.Now().Add(deadline)
	for {
		// conn holds the short-timeout dial probe result.
		conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(giveUp) || ctx.Err() != nil {
			t.Fatalf("dial(%s): %v", addr, err)
		}
	}
}

// toolNames returns the sorted tool names of a session.
func toolNames(t *testing.T, ctx context.Context, sess *mcp.ClientSession) []string {
	t.Helper()
	// res holds the tools list result.
	res, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools() = %v", err)
	}
	// names holds the tool names in sorted order.
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

// TestIntegrationDockerModes runs the daemon lifecycle cases.
func TestIntegrationDockerModes(t *testing.T) {
	if os.Getenv("SIGNALBOX_IT") != "1" {
		t.Skip("set SIGNALBOX_IT=1 to run daemon integration tests")
	}
	// ctx bounds the whole integration run.
	ctx := context.Background()
	// bin holds the fixture binary copied into every test container.
	bin := itBinary(t)

	t.Run("stdio", func(t *testing.T) {
		// r holds the runtime under test.
		r := itRuntime(t, ctx, "it-stdio")
		r.preStartHook = itHook(t, bin)
		// started marks the case start for the timing report.
		started := time.Now()
		// c holds the running stdio container.
		c, err := r.StartStdio(ctx, itSpec("stdio", []string{"/echo-mcp"}, 0))
		if err != nil {
			t.Fatalf("StartStdio() = %v", err)
		}
		// mc holds the upstream client over the attach stream.
		mc := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
		// sess holds the legacy-first session.
		sess, err := mc.Connect(ctx, &mcp.IOTransport{Reader: c.Stdout, Writer: c.Stdin},
			&mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
		if err != nil {
			t.Fatalf("Connect() = %v", err)
		}
		if got := sess.InitializeResult().ProtocolVersion; got != "2025-11-25" {
			t.Fatalf("protocol = %q, want 2025-11-25", got)
		}
		// want holds the five fixture tool names.
		want := []string{"add_tool", "ask_name", "echo", "fail", "slow"}
		if got := toolNames(t, ctx, sess); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("tools = %v, want %v", got, want)
		}
		// res holds the echo call result.
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "hi"}})
		if err != nil {
			t.Fatalf("CallTool(echo) = %v", err)
		}
		if tc, ok := res.Content[0].(*mcp.TextContent); !ok || tc.Text != "hi" {
			t.Fatalf("echo result = %+v, want text hi", res.Content)
		}
		// readyCtx bounds the ready marker wait.
		readyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		waitReadyLine(t, readyCtx, c.Logs)
		_ = sess.Close()
		// stopCtx bounds container teardown.
		stopCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := c.Stop(stopCtx); err != nil {
			t.Fatalf("Stop() = %v", err)
		}
		// cli holds the engine client for the gone check.
		cli, _ := r.client()
		if _, err := cli.ContainerInspect(ctx, c.ID, client.ContainerInspectOptions{}); err == nil {
			t.Fatalf("container %q still present after Stop", c.ID)
		}
		t.Logf("stdio case took %s", time.Since(started).Round(time.Millisecond))
	})

	t.Run("http", func(t *testing.T) {
		// r holds the runtime under test.
		r := itRuntime(t, ctx, "it-http")
		r.preStartHook = itHook(t, bin)
		// started marks the case start for the timing report.
		started := time.Now()
		// c holds the running HTTP container.
		c, err := r.StartHTTP(ctx, itSpec("http",
			[]string{"/echo-mcp", "-transport", "http", "-addr", ":8080", "-path", "/mcp"}, 8080))
		if err != nil {
			t.Fatalf("StartHTTP() = %v", err)
		}
		if !strings.HasPrefix(c.URL, "http://") {
			t.Fatalf("URL = %q, want http:// prefix", c.URL)
		}
		// readyCtx bounds the ready marker wait.
		readyCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		waitReadyLine(t, readyCtx, c.Logs)
		cancel()
		// primeHTTP proves the data path before the single handshake.
		primeHTTP(t, ctx, strings.TrimPrefix(c.URL, "http://"), 60*time.Second)
		// mc holds the modern-first upstream client.
		mc := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
		// sess holds the modern session from the single handshake.
		sess, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: c.URL + "/mcp"}, nil)
		if err != nil {
			t.Fatalf("Connect() = %v", err)
		}
		if got := sess.InitializeResult().ProtocolVersion; got != "2026-07-28" {
			t.Fatalf("protocol = %q, want 2026-07-28", got)
		}
		// res holds the echo call result.
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "hey"}})
		if err != nil {
			t.Fatalf("CallTool(echo) = %v", err)
		}
		if tc, ok := res.Content[0].(*mcp.TextContent); !ok || tc.Text != "hey" {
			t.Fatalf("echo result = %+v, want text hey", res.Content)
		}
		_ = sess.Close()
		// stopCtx bounds container and network teardown.
		stopCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := c.Stop(stopCtx); err != nil {
			t.Fatalf("Stop() = %v", err)
		}
		// cli holds the engine client for the gone checks.
		cli, _ := r.client()
		if _, err := cli.ContainerInspect(ctx, c.ID, client.ContainerInspectOptions{}); err == nil {
			t.Fatalf("container %q still present after Stop", c.ID)
		}
		if _, err := cli.NetworkInspect(ctx, networkName("ithttp"), client.NetworkInspectOptions{}); err == nil {
			t.Fatalf("network %q still present after Stop", networkName("ithttp"))
		}
		t.Logf("http case took %s", time.Since(started).Round(time.Millisecond))
	})

	t.Run("legacy-era", func(t *testing.T) {
		// r holds the runtime under test.
		r := itRuntime(t, ctx, "it-legacy")
		r.preStartHook = itHook(t, bin)
		// started marks the case start for the timing report.
		started := time.Now()
		// c holds the running legacy-only container.
		c, err := r.StartStdio(ctx, itSpec("legacy", []string{"/echo-mcp", "-era", "legacy"}, 0))
		if err != nil {
			t.Fatalf("StartStdio() = %v", err)
		}
		// mc holds the upstream client over the attach stream.
		mc := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
		// sess holds the legacy session.
		sess, err := mc.Connect(ctx, &mcp.IOTransport{Reader: c.Stdout, Writer: c.Stdin},
			&mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
		if err != nil {
			t.Fatalf("Connect() = %v", err)
		}
		if got := sess.InitializeResult().ProtocolVersion; got != "2025-11-25" {
			t.Fatalf("protocol = %q, want 2025-11-25", got)
		}
		_ = sess.Close()
		// stopCtx bounds container teardown.
		stopCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := c.Stop(stopCtx); err != nil {
			t.Fatalf("Stop() = %v", err)
		}
		t.Logf("legacy-era case took %s", time.Since(started).Round(time.Millisecond))
	})

	t.Run("orphans", func(t *testing.T) {
		// prev holds the runtime that strands a container.
		prev := itRuntime(t, ctx, "it-orphan")
		prev.preStartHook = itHook(t, bin)
		// stranded holds the container left behind for the next runtime.
		stranded, err := prev.StartStdio(ctx, itSpec("orphan", []string{"/echo-mcp"}, 0))
		if err != nil {
			t.Fatalf("StartStdio() = %v", err)
		}
		// other holds a runtime with another install ID that must be kept.
		other := itRuntime(t, ctx, "it-other")
		other.preStartHook = itHook(t, bin)
		// kept holds the container that RemoveOrphans must not touch.
		kept, err := other.StartStdio(ctx, itSpec("kept", []string{"/echo-mcp"}, 0))
		if err != nil {
			t.Fatalf("StartStdio() = %v", err)
		}
		// next holds a fresh runtime with the stranded install ID.
		next := itRuntime(t, ctx, "it-orphan")
		if err := next.RemoveOrphans(ctx); err != nil {
			t.Fatalf("RemoveOrphans() = %v", err)
		}
		// cli holds the engine client for the presence checks.
		cli, _ := next.client()
		if _, err := cli.ContainerInspect(ctx, stranded.ID, client.ContainerInspectOptions{}); err == nil {
			t.Fatalf("orphan %q still present after RemoveOrphans", stranded.ID)
		}
		if _, err := cli.ContainerInspect(ctx, kept.ID, client.ContainerInspectOptions{}); err != nil {
			t.Fatalf("other install container %q removed: %v", kept.ID, err)
		}
	})

	t.Run("events", func(t *testing.T) {
		// r holds the runtime under test.
		r := itRuntime(t, ctx, "it-events")
		r.preStartHook = itHook(t, bin)
		// evCtx bounds the event wait.
		evCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		// events carries daemon die and oom events.
		events := r.Events(evCtx)
		// c holds the container whose die event ends the wait.
		c, err := r.StartStdio(ctx, itSpec("events", []string{"/echo-mcp"}, 0))
		if err != nil {
			t.Fatalf("StartStdio() = %v", err)
		}
		// stopCtx bounds container teardown.
		stopCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := c.Stop(stopCtx); err != nil {
			t.Fatalf("Stop() = %v", err)
		}
		for {
			select {
			case <-evCtx.Done():
				t.Fatalf("no die event for %q before deadline", c.Name)
			case ev, ok := <-events:
				if !ok {
					t.Fatalf("event stream ended before die event")
				}
				if ev.Container == c.Name && ev.Action == "die" {
					return
				}
			}
		}
	})
}
