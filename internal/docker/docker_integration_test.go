//go:build integration

// Contract: the runtime drives a real daemon through the full stdio and
// HTTP lifecycles against the echo-mcp fixture, reconciliation removes
// only this installation's objects, and a start that fails because its
// context was cancelled (a wizard test client that left) still removes the
// container it created.
// Defect: a broken attach flow, URL rule, or label filter would strand or
// misroute server containers while unit tests still pass; failure cleanup
// that reuses the cancelled start context leaves an untracked test
// container behind. A package cache volume must carry the install and
// server labels, and removing the volumes of one server must leave the
// same-named server of another installation alone; an unlabeled volume
// would leak on every server delete. A statistics sample of a running
// container must carry the CPU counters, the CPU count, and the configured
// memory limit; a daemon response shape that the decoder misreads would show
// empty or wrong server meters while the fake-daemon unit tests still pass.
// No stronger test covers this: unit tests never touch the daemon, so the
// cancelled-context removal, the volume labels, and the real statistics
// record are unreachable there.
// Requires SIGNALBOX_IT=1 with DOCKER_HOST pointed at a daemon or proxy.
package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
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
	backlog, sub, cancel := logs.Follow()
	defer cancel()
	for _, line := range backlog {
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
		// want holds the six fixture tool names.
		want := []string{"add_tool", "ask_name", "echo", "fail", "progress", "slow"}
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
		// mc holds the modern-first upstream client.
		mc := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
		// sess holds the modern session, retried with short attempts: the
		// first connection to a fresh container IP can stall on this host
		// (TDS 5.4.5), and a stalled discover falls back to a legacy
		// session instead of failing.
		var sess *mcp.ClientSession
		// attemptCtx bounds the whole readiness window.
		attemptCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		for {
			// tryCtx bounds one discovery attempt.
			tryCtx, tryCancel := context.WithTimeout(attemptCtx, 10*time.Second)
			// tryErr reports one attempt outcome.
			trySess, tryErr := mc.Connect(tryCtx, &mcp.StreamableClientTransport{Endpoint: c.URL + "/mcp"}, nil)
			tryCancel()
			if tryErr == nil && trySess.InitializeResult().ProtocolVersion == "2026-07-28" {
				sess = trySess
				break
			}
			if trySess != nil {
				_ = trySess.Close()
			}
			if attemptCtx.Err() != nil {
				t.Fatalf("Connect() = %v, want a modern session within 60 s", tryErr)
			}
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
		if _, err := cli.NetworkInspect(ctx, r.networkName("ithttp"), client.NetworkInspectOptions{}); err == nil {
			t.Fatalf("network %q still present after Stop", r.networkName("ithttp"))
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

// TestIntegrationCancelledStartLeavesNoContainer cancels the start context
// after create and requires that the failure cleanup still removes the
// container, which the cancelled context alone could not do.
func TestIntegrationCancelledStartLeavesNoContainer(t *testing.T) {
	if os.Getenv("SIGNALBOX_IT") != "1" {
		t.Skip("set SIGNALBOX_IT=1 to run daemon integration tests")
	}
	// cases holds one start path per container kind.
	cases := []struct {
		name  string
		start func(ctx context.Context, r *Runtime, spec ContainerSpec) error
		port  int
	}{
		{"stdio", func(ctx context.Context, r *Runtime, spec ContainerSpec) error {
			_, err := r.StartStdio(ctx, spec)
			return err
		}, 0},
		{"http", func(ctx context.Context, r *Runtime, spec ContainerSpec) error {
			_, err := r.StartHTTP(ctx, spec)
			return err
		}, 8080},
	}
	// c holds one start path.
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// r holds the runtime under test.
			r := itRuntime(t, context.Background(), "it-cancel-"+c.name)
			// A container that an earlier failed run left behind must not count as a leak of this run.
			if err := r.RemoveOrphans(context.Background()); err != nil {
				t.Fatalf("RemoveOrphans() = %v", err)
			}
			// ctx is cancelled by the hook, like a client that leaves mid-test.
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r.preStartHook = func(hookCtx context.Context, _ *client.Client, _ string) error {
				cancel()
				return hookCtx.Err()
			}
			// spec is a test-labeled container, as the wizard test starts it.
			spec := itSpec("cancel"+c.name, []string{"/echo-mcp"}, c.port)
			spec.Test = true
			if err := c.start(ctx, r, spec); err == nil {
				t.Fatal("start with a cancelled context = nil, want an error")
			}
			// cli holds the engine client for the list.
			cli, _ := r.client()
			// found holds the containers that remain with the install label.
			found, err := cli.ContainerList(context.Background(), client.ContainerListOptions{
				All: true, Filters: make(client.Filters).Add("label", LabelInstall+"="+r.installID),
			})
			if err != nil {
				t.Fatalf("ContainerList() = %v", err)
			}
			if len(found.Items) != 0 {
				t.Fatalf("containers left after a cancelled start: %d, want 0", len(found.Items))
			}
		})
	}
}

// TestIntegrationCacheVolumeLifecycle starts a stdio container with a cache
// volume, checks the volume labels, and removes the volumes of the server
// while a same-slug volume of another installation stays.
func TestIntegrationCacheVolumeLifecycle(t *testing.T) {
	if os.Getenv("SIGNALBOX_IT") != "1" {
		t.Skip("set SIGNALBOX_IT=1 to run daemon integration tests")
	}
	ctx := context.Background()
	r := itRuntime(t, ctx, "it-volume")
	r.preStartHook = itHook(t, itBinary(t))
	other := itRuntime(t, ctx, "it-volume-other")
	cli, _ := r.client()
	spec := itSpec("volume", []string{"/echo-mcp"}, 0)
	spec.CacheVolume = "sb-cache-it-volume-" + fmt.Sprint(time.Now().UnixNano())
	t.Cleanup(func() {
		// A failed test can leave the container running; it must go before its volume.
		_ = r.StopAll(context.Background())
		_, _ = cli.VolumeRemove(context.Background(), spec.CacheVolume, client.VolumeRemoveOptions{Force: true})
	})
	// The other installation owns a volume for the same server slug.
	foreign := spec.CacheVolume + "-other"
	if _, err := cli.VolumeCreate(ctx, client.VolumeCreateOptions{Name: foreign, Labels: other.volumeLabels(spec.Slug)}); err != nil {
		t.Fatalf("VolumeCreate(other) = %v", err)
	}
	t.Cleanup(func() {
		_, _ = cli.VolumeRemove(context.Background(), foreign, client.VolumeRemoveOptions{Force: true})
	})

	c, err := r.StartStdio(ctx, spec)
	if err != nil {
		t.Fatalf("StartStdio() = %v", err)
	}
	insp, err := cli.VolumeInspect(ctx, spec.CacheVolume, client.VolumeInspectOptions{})
	if err != nil {
		t.Fatalf("VolumeInspect() = %v", err)
	}
	want := map[string]string{
		LabelManaged: "true",
		LabelInstall: "it-volume",
		LabelServer:  "itvolume",
	}
	for key, value := range want {
		if got := insp.Volume.Labels[key]; got != value {
			t.Fatalf("volume label %s = %q, want %q", key, got, value)
		}
	}

	if err := c.Stop(ctx); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	if err := r.RemoveServerVolumes(ctx, spec.Slug); err != nil {
		t.Fatalf("RemoveServerVolumes() = %v", err)
	}
	if _, err := cli.VolumeInspect(ctx, spec.CacheVolume, client.VolumeInspectOptions{}); err == nil {
		t.Fatalf("volume %s still exists after RemoveServerVolumes", spec.CacheVolume)
	}
	if _, err := cli.VolumeInspect(ctx, foreign, client.VolumeInspectOptions{}); err != nil {
		t.Fatalf("volume of the other installation was removed: %v", err)
	}
}

// TestIntegrationContainerStats samples a running echo-mcp container and
// requires the CPU counters, the CPU count, and the configured memory limit.
func TestIntegrationContainerStats(t *testing.T) {
	if os.Getenv("SIGNALBOX_IT") != "1" {
		t.Skip("set SIGNALBOX_IT=1 to run daemon integration tests")
	}
	ctx := context.Background()
	r := itRuntime(t, ctx, "it-stats")
	r.preStartHook = itHook(t, itBinary(t))
	c, err := r.StartStdio(ctx, itSpec("stats", []string{"/echo-mcp"}, 0))
	if err != nil {
		t.Fatalf("StartStdio() = %v", err)
	}
	// readyCtx bounds the ready marker wait.
	readyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	waitReadyLine(t, readyCtx, c.Logs)
	// sample holds one statistics sample of the running container.
	sample, err := r.ContainerStats(ctx, c.Name)
	if err != nil {
		t.Fatalf("ContainerStats() = %v", err)
	}
	if sample.CPUTotal == 0 || sample.SystemTotal == 0 || sample.OnlineCPUs == 0 {
		t.Fatalf("CPU counters = %+v, want all above 0", sample)
	}
	// itSpec sets a 128 MiB memory limit.
	if want := uint64(128 << 20); sample.MemoryLimit != want {
		t.Fatalf("MemoryLimit = %d, want %d", sample.MemoryLimit, want)
	}
	if err := c.Stop(ctx); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
}
