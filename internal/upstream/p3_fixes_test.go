// Contract: (1) A Ready server whose container died or whose restart was
// requested leaves Ready even when the row load fails at that moment, and a
// wake that carried a disable is not lost to a transient load error. (2) A
// write to a peer that is gone does not count as a protocol rejection, so no
// second container starts. (3) The TTL refresh stays on unless every declared
// list notifies. (4) Auth headers go to the configured origin whether or not
// the URL spells the default port. (5) Container HTTP discovery stops at once
// when the container exited.
// Defects: (1) a dead container stayed Ready with no wake left to handle it;
// (2) a container that exited before the initialize write started a second
// one; (3) a list that never notifies went stale; (4) a same-origin redirect
// or SSE endpoint with :443 lost its auth headers; (5) a crashed container
// was dialed for 60 s.
// No stronger test covers this: the manager tests use rows that always load,
// the handshake tests cover only read-side stream ends, and the discover
// loop tests never close the container signal.
package upstream

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
)

// disabledSpec is a valid spec for the row updates below.
const disabledSpec = `{"kind":"container-stdio","container":{"image":"x"},"env":[]}`

// readyFixture starts the manager with one container server and returns once
// it is Ready.
func readyFixture(t *testing.T) *testFixture {
	t.Helper()
	fx := newTestFixture(t)
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		fx.dials <- 1
		return dialResult{session: &mcp.ClientSession{}, containerID: "cid", containerName: "c-name",
			done: make(chan struct{}), cleanup: func(context.Context) {}}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	t.Cleanup(func() { _ = fx.manager.Stop(context.Background()) })
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	return fx
}

// breakRow makes the next row load fail without deleting the row.
func breakRow(t *testing.T, fx *testFixture) {
	t.Helper()
	if err := fx.store.UpdateServer(context.Background(), "s1", store.UpdateServerParams{
		DisplayName: "Echo", Kind: KindContainerStdio, Enabled: true, Spec: `{not json`, CallTimeoutMs: 120000,
	}); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
}

func TestReadyLeavesReadyOnEvictionDespiteRowLoadError(t *testing.T) {
	// cases picks the cause that the wake carries while the row cannot load.
	cases := map[string]func(fx *testFixture){
		"container died": func(fx *testFixture) { fx.manager.handleDockerEvent("cid") },
		"restart":        func(fx *testFixture) { fx.manager.Restart("s1") },
	}
	// want holds the state each cause ends Ready in.
	want := map[string]State{"container died": StateStarting, "restart": StateStopping}
	for name, cause := range cases {
		t.Run(name, func(t *testing.T) {
			fx := readyFixture(t)
			breakRow(t, fx)
			cause(fx)
			fx.waitState(t, want[name])
		})
	}
}

func TestReadyRetriesWakeAfterRowLoadError(t *testing.T) {
	fx := readyFixture(t)
	breakRow(t, fx)
	// Apply wakes the Ready service with no flag set; the load fails.
	fx.manager.Apply("s1")
	// The service re-arms the wake with a 5 s timer; no other path arms one here.
	for armed := false; !armed; {
		select {
		case <-fx.clock.signals:
		case <-time.After(5 * time.Second):
			t.Fatalf("no 5 s wake retry after a row load error")
		}
		for _, d := range fx.clock.Waits() {
			armed = armed || d == 5*time.Second
		}
	}
	// The row heals as a disable; the retry must find it.
	if err := fx.store.UpdateServer(context.Background(), "s1", store.UpdateServerParams{
		DisplayName: "Echo", Kind: KindContainerStdio, Enabled: false, Spec: disabledSpec, CallTimeoutMs: 120000,
	}); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
	fx.clock.Advance(5 * time.Second)
	fx.waitState(t, StateStopping)
}

func TestLegacyRejectedIgnoresPeerGone(t *testing.T) {
	// cases lists errors and whether a modern-first retry is worthwhile.
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"jsonrpc rejection", errors.New("calling \"initialize\": legacy not supported"), true},
		{"write to exited container", &net.OpError{Op: "write", Err: os.NewSyscallError("write", syscall.EPIPE)}, false},
		{"connection reset", fmt.Errorf("write: %w", syscall.ECONNRESET), false},
		{"closed attach connection", &net.OpError{Op: "write", Err: net.ErrClosed}, false},
		{"flattened broken pipe", errors.New("writing: write unix @->/run/docker.sock: write: broken pipe"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := legacyRejected(tc.err); got != tc.want {
				t.Fatalf("legacyRejected(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestCapsListChangedNeedsEveryDeclaredList(t *testing.T) {
	// notify and quiet are declared lists with and without list-changed.
	notify, quiet := true, false
	// caps builds capabilities from the per-list declarations; nil leaves a list undeclared.
	caps := func(tools, prompts, resources *bool) *mcp.ServerCapabilities {
		c := &mcp.ServerCapabilities{}
		if tools != nil {
			c.Tools = &mcp.ToolCapabilities{ListChanged: *tools}
		}
		if prompts != nil {
			c.Prompts = &mcp.PromptCapabilities{ListChanged: *prompts}
		}
		if resources != nil {
			c.Resources = &mcp.ResourceCapabilities{ListChanged: *resources}
		}
		return c
	}
	cases := []struct {
		name string
		caps *mcp.ServerCapabilities
		want bool
	}{
		{"no capabilities", nil, false},
		{"no list declared", caps(nil, nil, nil), false},
		{"only tools, notifying", caps(&notify, nil, nil), true},
		{"tools notify, prompts do not", caps(&notify, &quiet, nil), false},
		{"all three notify", caps(&notify, &notify, &notify), true},
		{"resources quiet", caps(&notify, &notify, &quiet), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := capsListChanged(tc.caps); got != tc.want {
				t.Fatalf("capsListChanged() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHeaderTransportNormalizesDefaultPorts(t *testing.T) {
	// parse holds the origin of one URL text.
	parse := func(raw string) *url.URL {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("Parse(%q) = %v", raw, err)
		}
		return u
	}
	// cases pairs the configured URL with a request URL and whether it is the same origin.
	cases := []struct {
		name       string
		configured string
		request    string
		same       bool
	}{
		{"https explicit default port", "https://mcp.example.com/mcp", "https://mcp.example.com:443/sse", true},
		{"https configured with port", "https://mcp.example.com:443/mcp", "https://mcp.example.com/sse", true},
		{"http default port", "http://mcp.example.com/mcp", "http://MCP.example.com:80/x", true},
		{"other port", "https://mcp.example.com/mcp", "https://mcp.example.com:8443/x", false},
		{"other scheme", "https://mcp.example.com/mcp", "http://mcp.example.com:443/x", false},
		{"ipv6 default port", "https://[::1]/mcp", "https://[::1]:443/x", true},
		{"ipv6 other host", "https://[::1]/mcp", "https://[::2]/x", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// seen records the headers that the stub transport received.
			var seen http.Header
			ht := &headerTransport{
				header: http.Header{"X-Key": {"k"}}, bearer: "tok", origin: originKey(parse(tc.configured)),
				base: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					seen = r.Header
					return &http.Response{StatusCode: 200, Header: make(http.Header)}, nil
				}),
			}
			req, _ := http.NewRequest(http.MethodGet, tc.request, nil)
			if _, err := ht.RoundTrip(req); err != nil {
				t.Fatalf("RoundTrip() = %v", err)
			}
			if got := seen.Get("Authorization") == "Bearer tok" && seen.Get("X-Key") == "k"; got != tc.same {
				t.Fatalf("headers sent = %v, want %v", got, tc.same)
			}
		})
	}
}

func TestDiscoverLoopStopsWhenContainerExited(t *testing.T) {
	// connect counts attempts; every attempt fails with a real error.
	calls := 0
	connect := func(context.Context) (*mcp.ClientSession, error) {
		calls++
		return nil, errDiscoverBoom
	}
	// exited is closed: the container is gone before the first attempt ends.
	exited := make(chan struct{})
	close(exited)
	// readyCtx is far longer than one attempt, so only the exit can end the loop early.
	readyCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := discoverLoop(context.Background(), readyCtx, "http://x/mcp", time.Second, time.Millisecond, exited, connect)
	if !errors.Is(err, errDiscoverBoom) || calls != 1 {
		t.Fatalf("discoverLoop() = %v after %d attempts, want the attempt error after 1", err, calls)
	}
}
