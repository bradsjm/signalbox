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
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/docker"
	"signalbox/internal/policy"
	"signalbox/internal/store"
)

// fixtureImage is the tested echo-mcp image built from test/fixtures.
const fixtureImage = "sb-echo-mcp-it:latest"

// ensureFixtureImage builds the echo image once, reusing a present tag.
func ensureFixtureImage(t *testing.T) string {
	t.Helper()
	if err := exec.Command("docker", "image", "inspect", fixtureImage).Run(); err == nil {
		return fixtureImage
	}
	// root holds the repository root for the build context.
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	// build holds the image build with the repo root context.
	build := exec.Command("docker", "build", "-t", fixtureImage,
		"-f", "test/fixtures/echo-mcp/Dockerfile", ".")
	build.Dir = root
	// out holds the build output for the failure report.
	out, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("docker build fixture: %v\n%s", err, out)
	}
	return fixtureImage
}

// probeRemote starts a modern-only in-process remote with two tools.
func probeRemote(t *testing.T) string {
	t.Helper()
	// srv holds the probe server.
	srv := mcp.NewServer(&mcp.Implementation{Name: "probe-remote", Version: "1"}, nil)
	// ping answers liveness checks.
	ping := &mcp.Tool{Name: "ping", Description: "Answers pong.", InputSchema: json.RawMessage(`{"type":"object"}`)}
	srv.AddTool(ping, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil
	})
	// ts serves the probe over modern Streamable HTTP.
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true}))
	t.Cleanup(ts.Close)
	return ts.URL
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

// waitCaps polls until the capability row for one server exists.
func waitCaps(t *testing.T, ctx context.Context, st *store.Store, id string) {
	t.Helper()
	// deadline bounds the capability store wait.
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := st.GetServerCapabilities(ctx, id); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no capability row for %q within 60 s", id)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no capability row for %q: %v", id, ctx.Err())
		case <-time.After(500 * time.Millisecond):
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
	// image holds the tested echo image.
	image := ensureFixtureImage(t)
	// remoteURL holds the in-process modern remote.
	remoteURL := probeRemote(t)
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
		{"it-stdio", "upstdio", KindContainerStdio, `{"kind":"container-stdio","container":{"image":"` + image + `"},"env":[]}`},
		{"it-http", "uphttp", KindContainerHTTP, `{"kind":"container-http","container":{"image":"` + image + `","port":8080,"path":"/mcp","args":["-transport","http","-addr",":8080","-path","/mcp"]},"env":[]}`},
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
	// connectCtx bounds the daemon dial.
	connectCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	if err := rt.Connect(connectCtx); err != nil {
		t.Fatalf("Connect() = %v", err)
	}
	t.Cleanup(func() {
		// stopCtx bounds test shutdown cleanup.
		stopCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_ = rt.StopAll(stopCtx)
		_ = rt.Close()
	})
	// states collects state events; caps collects capability changes.
	states := newStateWait()
	// caps carries capability change notifications.
	caps := make(chan string, 64)
	// m holds the manager under test.
	m := New(st, rt, st.RevealSecret,
		func(id string) { caps <- id },
		func(id string, state State) { states.record(id, state) },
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
	// want holds the five echo tool names.
	want := []string{"add_tool", "ask_name", "echo", "fail", "slow"}
	for _, id := range []string{"it-stdio", "it-http"} {
		waitCaps(t, ctx, st, id)
		// row holds the cached capabilities for the tool check.
		row, err := st.GetServerCapabilities(ctx, id)
		if err != nil {
			t.Fatalf("GetServerCapabilities(%s) = %v", id, err)
		}
		// lists holds the decoded cached lists.
		lists, err := policy.UnmarshalLists(row.Tools, row.Prompts, row.Resources, row.Templates)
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
	// Drain the initial capability notifications.
	for range 3 {
		select {
		case <-caps:
		case <-time.After(60 * time.Second):
			t.Fatalf("initial capability notification missing")
		}
	}
	// Call add_tool through the stdio session to trigger list_changed.
	// sess holds the live stdio session.
	sess, ok := m.Session("it-stdio")
	if !ok {
		t.Fatalf("Session(it-stdio) = false, want true")
	}
	// callCtx bounds the add_tool call.
	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if _, err := sess.CallTool(callCtx, &mcp.CallToolParams{Name: "add_tool", Arguments: map[string]any{"name": "extra"}}); err != nil {
		t.Fatalf("CallTool(add_tool) = %v", err)
	}
	// changedCtx bounds the capability change wait.
	changedCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	select {
	case id := <-caps:
		if id != "it-stdio" {
			t.Fatalf("capabilities changed for %q, want it-stdio", id)
		}
	case <-changedCtx.Done():
		t.Fatalf("OnCapabilitiesChanged missing after add_tool: %v", changedCtx.Err())
	}
	// updated holds the refreshed capability row with the new tool.
	updated, err := st.GetServerCapabilities(ctx, "it-stdio")
	if err != nil {
		t.Fatalf("GetServerCapabilities() = %v", err)
	}
	// lists holds the decoded refreshed lists.
	lists, err := policy.UnmarshalLists(updated.Tools, updated.Prompts, updated.Resources, updated.Templates)
	if err != nil {
		t.Fatalf("UnmarshalLists() = %v", err)
	}
	// found reports the runtime-added tool in the cache.
	found := false
	for _, tool := range lists.Tools {
		if tool.Name == "extra" {
			found = true
		}
	}
	if !found {
		t.Fatalf("refreshed tools lack extra")
	}
	// Exactly one notification fires for the burst.
	select {
	case id := <-caps:
		t.Fatalf("extra capability notification for %q, want exactly one", id)
	case <-time.After(4 * time.Second):
	}
	// Killing the stdio container restarts it to Ready again.
	// readyBefore counts Ready entries before the kill.
	readyBefore := states.countState("it-stdio", StateReady)
	// killOut holds the docker kill output for the failure report.
	killOut, err := exec.CommandContext(ctx, "docker", "kill", "sb-upstdio-1").CombinedOutput()
	if err != nil {
		t.Fatalf("docker kill: %v\n%s", err, killOut)
	}
	// restartCtx bounds the restart wait for one more Ready entry.
	restartCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	states.waitForCount(t, restartCtx, "it-stdio", StateReady, readyBefore+1)
	t.Logf("restart after kill took effect; total elapsed %s", time.Since(started).Round(time.Millisecond))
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
	// labelOut holds the labeled container list for the leak check.
	labelOut, err := exec.CommandContext(ctx, "docker", "ps", "-a", "--filter", "label=dev.signalbox.install=it-upstream-manager", "--format", "{{.Names}}").CombinedOutput()
	if err != nil {
		t.Fatalf("docker ps: %v", err)
	}
	if trimmed := strings.TrimSpace(string(labelOut)); trimmed != "" {
		t.Fatalf("leaked containers: %q", trimmed)
	}
	t.Logf("integration run took %s", time.Since(started).Round(time.Millisecond))
}
