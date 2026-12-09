//go:build integration

// Contract: the manager drives a real daemon and a real store end to end:
// a container-stdio echo server reaches Ready in the legacy era with cached
// tools, a container-http echo server in the modern era, an in-process
// remote, list_changed refreshes the cache once, a missing secret parks the
// server in NeedsConfig, and killing the stdio container restarts it.
// Defect: a broken dial, cache, or restart path that unit tests with
// scripted dials cannot see.
// No stronger test covers this: unit tests never touch the daemon.
// Requires SIGNALBOX_IT=1 with DOCKER_HOST pointed at a daemon or proxy.
package upstream

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/docker"
	"signalbox/internal/store"
	"signalbox/test/fixtures/echoserver"
)

// fixtureImage is the tested echo-mcp image built from test/fixtures.
const fixtureImage = "gcr.io/distroless/static-debian13:nonroot"

// itBinary builds the echo-mcp fixture binary for the daemon platform.
func itBinary(t *testing.T) string {
	t.Helper()
	// out holds the binary path in a temp dir.
	out := filepath.Join(t.TempDir(), "echo-mcp")
	// cmd builds the fixture without cgo for linux.
	cmd := exec.Command("go", "build", "-o", out, "signalbox/test/fixtures/echo-mcp")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build echo-mcp: %v\n%s", err, out)
	}
	return out
}

// itHook returns the pre-start hook that copies the fixture binary into a container.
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

// echoRemote serves the echo fixture in-process with httptest, without a container.
func echoRemote(t *testing.T) string {
	t.Helper()
	// mux routes the MCP endpoint path to the fixture era router.
	mux := http.NewServeMux()
	mux.Handle("/mcp", echoserver.Handler(echoserver.New("both"), "both"))
	// ts serves the fixture over HTTP.
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts.URL + "/mcp"
}

// stateWait collects state events per server for deadline waits.
type stateWait struct {
	// mu guards the per-server event lists.
	mu sync.Mutex
	// events holds state events in arrival order per server.
	events map[string][]State
	// notify wakes waiters on every event.
	notify chan struct{}
}

// newStateWait returns an empty collector.
func newStateWait() *stateWait {
	return &stateWait{events: map[string][]State{}, notify: make(chan struct{}, 1024)}
}

// record appends one event.
func (w *stateWait) record(id string, st State) {
	w.mu.Lock()
	w.events[id] = append(w.events[id], st)
	w.mu.Unlock()
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

// waitForState waits until the server reaches one of the wanted states.
func (w *stateWait) waitForState(t *testing.T, ctx context.Context, id string, wanted ...State) State {
	t.Helper()
	for {
		w.mu.Lock()
		// hist holds the events recorded for the server so far.
		hist := append([]State{}, w.events[id]...)
		w.mu.Unlock()
		// st holds one recorded state for the match check.
		for _, st := range hist {
			for _, want := range wanted {
				if st == want {
					return st
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("server %q never reached %v (history %v): %v", id, wanted, hist, ctx.Err())
			return ""
		case <-w.notify:
		}
	}
}

// waitForCount waits until the server recorded n occurrences of one state.
func (w *stateWait) waitForCount(t *testing.T, ctx context.Context, id string, want State, n int) {
	t.Helper()
	for w.countState(id, want) < n {
		select {
		case <-ctx.Done():
			t.Fatalf("server %q reached %d %q, want %d: %v", id, w.countState(id, want), want, n, ctx.Err())
		case <-w.notify:
		}
	}
}

// capsWait collects capability change notifications per server for
// deadline-bounded waits. The store write precedes the callback, so a
// collected event implies a readable row.
type capsWait struct {
	// mu guards the per-server event counts.
	mu sync.Mutex
	// counts holds the notification count per server.
	counts map[string]int
	// notify wakes waiters on every event.
	notify chan struct{}
}

// newCapsWait returns an empty collector.
func newCapsWait() *capsWait {
	return &capsWait{counts: map[string]int{}, notify: make(chan struct{}, 1024)}
}

// record counts one event.
func (w *capsWait) record(id string) {
	w.mu.Lock()
	w.counts[id]++
	w.mu.Unlock()
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

// count returns the events recorded for one server.
func (w *capsWait) count(id string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.counts[id]
}

// waitForCount waits until a server reaches n notifications.
func (w *capsWait) waitForCount(t *testing.T, ctx context.Context, id string, n int) {
	t.Helper()
	for w.count(id) < n {
		select {
		case <-ctx.Done():
			t.Fatalf("server %q reached %d capability changes, want %d: %v", id, w.count(id), n, ctx.Err())
		case <-w.notify:
		}
	}
}

// countState counts recorded occurrences of one state.
func (w *stateWait) countState(id string, want State) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	// n counts matching events.
	n := 0
	for _, st := range w.events[id] {
		if st == want {
			n++
		}
	}
	return n
}

func TestIntegrationUpstreamManager(t *testing.T) {
	if os.Getenv("SIGNALBOX_IT") != "1" {
		t.Skip("set SIGNALBOX_IT=1 to run daemon integration tests")
	}
	// ctx bounds the whole integration run.
	ctx := context.Background()
	// started marks the run start for the timing report.
	started := time.Now()
	// image holds the stock image; the hook copies the fixture binary in.
	image := fixtureImage
	// bin holds the test-built fixture binary for the hook.
	bin := itBinary(t)
	// remoteURL holds the in-process echo fixture remote.
	remoteURL := echoRemote(t)
	t.Setenv("SIGNALBOX_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	// st holds a store with four servers.
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// servers holds the rows under test.
	servers := []struct {
		id, slug, kind, spec string
	}{
		{"it-stdio", "upstdio", KindContainerStdio, `{"kind":"container-stdio","container":{"image":"` + image + `","command":["/echo-mcp"]},"env":[]}`},
		{"it-http", "uphttp", KindContainerHTTP, `{"kind":"container-http","container":{"image":"` + image + `","port":8080,"path":"/mcp","command":["/echo-mcp"],"args":["-transport","http","-addr",":8080","-path","/mcp"]},"env":[]}`},
		{"it-remote", "upremote", KindRemote, `{"kind":"remote","remote":{"url":"` + remoteURL + `","transport":"auto","headers":[],"auth":{"type":"none"}}}`},
		{"it-needscfg", "upneedscfg", KindContainerStdio, `{"kind":"container-stdio","container":{"image":"` + image + `"},"env":[{"name":"MISSING","secretId":"no-such-secret"}]}`},
	}
	for _, s := range servers {
		if err := st.CreateServer(ctx, store.CreateServerParams{
			ID: s.id, Slug: s.slug, DisplayName: s.slug, Kind: s.kind,
			Enabled: true, Spec: s.spec, CallTimeoutMs: 120000,
		}); err != nil {
			t.Fatalf("CreateServer(%s) = %v", s.id, err)
		}
	}
	// rt holds the runtime for this installation.
	rt := docker.New("it-upstream-manager")
	rt.SetPreStartHook(itHook(t, bin))
	// connectCtx bounds the daemon dial.
	connectCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	if err := rt.Connect(connectCtx); err != nil {
		t.Fatalf("Connect() = %v", err)
	}
	// cli is a separate engine client for the kill and the leak check. It
	// reads the same environment as rt, so it reaches the same daemon.
	cli, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatalf("client.New() = %v", err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	t.Cleanup(func() {
		// stopCtx bounds test shutdown cleanup.
		stopCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_ = rt.StopAll(stopCtx)
		_ = rt.Close()
	})
	// states collects state events; changes collects capability changes.
	states := newStateWait()
	changes := newCapsWait()
	// m holds the manager under test.
	m := New(st, rt, st.RevealSecret,
		func(id string) { changes.record(id) },
		func(id string, state State, _ bool) { states.record(id, state) },
	)
	// runCtx ends the manager at test end.
	runCtx, stopManager := context.WithCancel(ctx)
	defer stopManager()
	if err := m.Start(runCtx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		// stopCtx bounds manager shutdown.
		stopCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_ = m.Stop(stopCtx)
	}()
	// readyCtx bounds the Ready waits.
	readyCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	states.waitForState(t, readyCtx, "it-stdio", StateReady)
	states.waitForState(t, readyCtx, "it-http", StateReady)
	states.waitForState(t, readyCtx, "it-remote", StateReady)
	states.waitForState(t, readyCtx, "it-needscfg", StateNeedsConfig)
	t.Logf("all servers settled in %s", time.Since(started).Round(time.Millisecond))
	// stdioStatus holds the stdio status for the era check.
	stdioStatus, _ := m.Status("it-stdio")
	if stdioStatus.Era != EraLegacy || stdioStatus.ProtocolVersion != "2025-11-25" {
		t.Fatalf("stdio era = %q %q, want legacy 2025-11-25", stdioStatus.Era, stdioStatus.ProtocolVersion)
	}
	// httpStatus holds the HTTP status for the era check.
	httpStatus, _ := m.Status("it-http")
	if httpStatus.Era != EraModern || httpStatus.ProtocolVersion != "2026-07-28" {
		t.Fatalf("http era = %q %q, want modern 2026-07-28", httpStatus.Era, httpStatus.ProtocolVersion)
	}
	// The initial refresh stores and reports each ready server once.
	// capsCtx bounds the initial capability waits.
	capsCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	changes.waitForCount(t, capsCtx, "it-stdio", 1)
	changes.waitForCount(t, capsCtx, "it-http", 1)
	changes.waitForCount(t, capsCtx, "it-remote", 1)
	// want holds the six echo tool names.
	want := []string{"add_tool", "ask_name", "echo", "fail", "progress", "slow"}
	for _, id := range []string{"it-stdio", "it-http", "it-remote"} {
		// row holds the cached capabilities for the tool check.
		row, err := st.GetServerCapabilities(ctx, id)
		if err != nil {
			t.Fatalf("GetServerCapabilities(%s) = %v", id, err)
		}
		// lists holds the decoded cached lists.
		lists, err := store.UnmarshalLists(row.Tools, row.Prompts, row.Resources, row.Templates)
		if err != nil {
			t.Fatalf("UnmarshalLists(%s) = %v", id, err)
		}
		// names holds the cached tool names in sorted order.
		var names []string
		for _, tool := range lists.Tools {
			names = append(names, tool.Name)
		}
		sort.Strings(names)
		if fmt.Sprint(names) != fmt.Sprint(want) {
			t.Fatalf("%s tools = %v, want %v", id, names, want)
		}
	}
	// Call add_tool through the remote session to trigger list_changed.
	// sess holds the live remote session.
	sess, ok := m.Session("it-remote")
	if !ok {
		t.Fatalf("Session(it-remote) = false, want true")
	}
	// callCtx bounds the add_tool call.
	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if _, err := sess.CallTool(callCtx, &mcp.CallToolParams{Name: "add_tool", Arguments: map[string]any{"name": "extra-remote"}}); err != nil {
		t.Fatalf("CallTool(add_tool) = %v", err)
	}
	// The remote refresh reports once more with the new tool in the cache.
	// changedCtx bounds the capability change wait.
	changedCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	changes.waitForCount(t, changedCtx, "it-remote", 2)
	// updated holds the refreshed capability row with the new tool.
	updated, err := st.GetServerCapabilities(ctx, "it-remote")
	if err != nil {
		t.Fatalf("GetServerCapabilities() = %v", err)
	}
	// lists holds the decoded refreshed lists.
	lists, err := store.UnmarshalLists(updated.Tools, updated.Prompts, updated.Resources, updated.Templates)
	if err != nil {
		t.Fatalf("UnmarshalLists() = %v", err)
	}
	// found reports the runtime-added tool in the cache.
	found := false
	for _, tool := range lists.Tools {
		if tool.Name == "extra-remote" {
			found = true
		}
	}
	if !found {
		t.Fatalf("refreshed tools lack extra-remote")
	}
	// Killing the stdio container restarts it to Ready again.
	// readyBefore counts Ready entries before the kill.
	readyBefore := states.countState("it-stdio", StateReady)
	if _, err := cli.ContainerKill(ctx, stdioStatus.ContainerName, client.ContainerKillOptions{}); err != nil {
		t.Fatalf("ContainerKill() = %v", err)
	}
	// restartCtx bounds the restart wait for one more Ready entry.
	restartCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	states.waitForCount(t, restartCtx, "it-stdio", StateReady, readyBefore+1)
	t.Logf("restart after kill took effect; total elapsed %s", time.Since(started).Round(time.Millisecond))
	// The unchanged refresh after the restart still stores era metadata.
	// row holds the refreshed capability row.
	row, err := st.GetServerCapabilities(ctx, "it-stdio")
	if err != nil {
		t.Fatalf("GetServerCapabilities() = %v", err)
	}
	if row.Era != EraLegacy || row.ProtocolVersion != "2025-11-25" {
		t.Fatalf("capabilities era = %q %q, want legacy 2025-11-25", row.Era, row.ProtocolVersion)
	}
	// Disable and re-enable the remote server through Apply.
	if err := st.SetServerEnabled(ctx, "it-remote", false); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	m.Apply("it-remote")
	// disableCtx bounds the Disabled wait.
	disableCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	states.waitForState(t, disableCtx, "it-remote", StateDisabled)
	if _, ok := m.Session("it-remote"); ok {
		t.Fatalf("Session(it-remote) = true after disable, want false")
	}
	if err := st.SetServerEnabled(ctx, "it-remote", true); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	m.Apply("it-remote")
	// enableCtx bounds the re-enable Ready wait.
	enableCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	states.waitForState(t, enableCtx, "it-remote", StateReady)
	// Capability notifications are exact: one initial refresh per ready
	// server, one more for the remote add_tool, and no refresh without a
	// content change. All triggers ran, so the counts are final.
	if got := changes.count("it-stdio"); got != 1 {
		t.Fatalf("it-stdio changes = %d, want 1", got)
	}
	if got := changes.count("it-http"); got != 1 {
		t.Fatalf("it-http changes = %d, want 1", got)
	}
	if got := changes.count("it-remote"); got != 2 {
		t.Fatalf("it-remote changes = %d, want 2", got)
	}
	if got := changes.count("it-needscfg"); got != 0 {
		t.Fatalf("it-needscfg changes = %d, want 0", got)
	}
	// Explicit stops before the leak check; the deferred stops stay as backup.
	// stopCtx bounds the explicit manager and runtime shutdown.
	stopCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := m.Stop(stopCtx); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	if err := rt.StopAll(stopCtx); err != nil {
		t.Fatalf("StopAll() = %v", err)
	}
	// Label filter check: shutdown removes every container of this install.
	// labeled holds the containers that remain with the install label.
	labeled, err := cli.ContainerList(ctx, client.ContainerListOptions{
		All: true, Filters: make(client.Filters).Add("label", "dev.signalbox.install=it-upstream-manager"),
	})
	if err != nil {
		t.Fatalf("ContainerList() = %v", err)
	}
	if len(labeled.Items) != 0 {
		t.Fatalf("leaked containers: %d, first %v", len(labeled.Items), labeled.Items[0].Names)
	}
	t.Logf("integration run took %s", time.Since(started).Round(time.Millisecond))
}
