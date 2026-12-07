// Contract: (1) A server with traffic still gets health checks once a check
// failed, so a wedged upstream that clients keep calling reaches the restart.
// (2) A Ready exit stops publishing the session and Ready state before the
// slow teardown starts. (3) A dial that the supervisor abandoned cannot
// overwrite the state the supervisor set afterwards. (4) Retry and Restart
// reset the Docker outage backoff. (5) An upstream without
// resources/templates/list has an empty template list, while other list
// errors still fail the refresh.
// Defects: (1) an unhealthy busy server stayed unhealthy forever; (2) clients
// got a dying session for up to 10 s while the container stopped; (3) an old
// dial moved a Disabled or replaced server back to Connecting; (4) a later
// outage started at the old capped wait; (5) one -32601 aborted the whole
// capability refresh, so no tools were cached.
// No stronger test covers this: the other manager tests use idle servers,
// observe state only after teardown, and never abandon a dial that later
// reports state.
package upstream

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/docker"
)

func TestHealthChecksContinueUnderTraffic(t *testing.T) {
	// fx holds the manager with a stable connection.
	fx := newTestFixture(t)
	// dummy stands in for the live session; the scripted health function ignores it.
	dummy := &mcp.ClientSession{}
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		fx.dials <- 1
		return dialResult{session: dummy, done: make(chan struct{}), cleanup: func(context.Context) {}}, nil
	}
	// healthCalls receives one value per health check; every check fails.
	healthCalls := make(chan int, 16)
	fx.manager.healthFn = func(context.Context, *mcp.ClientSession, bool) error {
		healthCalls <- 1
		return errTestBoom
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() { _ = fx.manager.Stop(context.Background()) }()
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	// The first check runs on an idle server and fails: unhealthy.
	fx.waitArmsTotal(t, 2)
	fx.clock.Advance(30 * time.Second)
	<-healthCalls
	fx.waitArmsTotal(t, 3)
	// Two more ticks land right after downstream activity. The server is busy
	// at each tick, yet the unhealthy server is still checked until it fails.
	for tick := 0; tick < 2; tick++ {
		fx.clock.Advance(20 * time.Second)
		fx.manager.MarkActivity("s1")
		fx.clock.Advance(10 * time.Second)
		select {
		case <-healthCalls:
		case <-time.After(5 * time.Second):
			t.Fatalf("no health check for a busy unhealthy server (tick %d)", tick+2)
		}
		// The synced re-arm of the health timer and of the 60 s refresh timer
		// keeps the next advance behind the supervisor.
		fx.waitArmsTotal(t, 4+tick*2)
	}
	fx.waitState(t, StateFailed)
}

func TestReadyExitStopsPublishingSessionBeforeTeardown(t *testing.T) {
	// cases picks how the Ready service ends and the state it must publish first.
	cases := []struct {
		// name identifies the case.
		name string
		// end triggers the exit; lost closes the connection.
		end func(fx *testFixture, lost chan struct{})
		// want is the state published before the teardown runs.
		want State
	}{
		{"restart", func(fx *testFixture, _ chan struct{}) { fx.manager.Restart("s1") }, StateStopping},
		{"connection lost", func(_ *testFixture, lost chan struct{}) { close(lost) }, StateStarting},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newTestFixture(t)
			// lost closes to end the connection.
			lost := make(chan struct{})
			// seen reports the manager view while the teardown runs.
			type seen struct {
				// state is the published state.
				state State
				// sessionOK reports whether Session still serves the session.
				sessionOK bool
				// container is the published container name.
				container string
			}
			// during receives the view from the first cleanup.
			during := make(chan seen, 4)
			// n counts dials; only the first dial's cleanup records.
			n := 0
			fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
				n++
				fx.dials <- n
				// first reports whether this is the dial under test.
				first := n == 1
				res := dialResult{session: &mcp.ClientSession{}, containerID: "cid", containerName: "c-name", done: make(chan struct{})}
				if first {
					res.done = lost
				}
				res.cleanup = func(context.Context) {
					if !first {
						return
					}
					_, ok := fx.manager.Session("s1")
					st, _ := fx.manager.Status("s1")
					during <- seen{state: st.State, sessionOK: ok, container: st.ContainerName}
				}
				return res, nil
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := fx.manager.Start(ctx); err != nil {
				t.Fatalf("Start() = %v", err)
			}
			defer func() { _ = fx.manager.Stop(context.Background()) }()
			fx.waitDial(t)
			fx.waitState(t, StateReady)
			tc.end(fx, lost)
			got := <-during
			if got.sessionOK || got.state != tc.want || got.container != "" {
				t.Fatalf("during teardown: Session ok = %v, state = %q, container = %q; want no session, state %q, no container",
					got.sessionOK, got.state, got.container, tc.want)
			}
		})
	}
}

func TestAbandonedDialCannotOverwriteState(t *testing.T) {
	fx := newTestFixture(t)
	// runCtx bounds the manager-owned contexts.
	runCtx, stopManager := context.WithCancel(context.Background())
	defer stopManager()
	fx.manager.runCtx = runCtx
	// sup holds a supervisor that the user disabled while the dial ran.
	sup := &supervisor{}
	sup.status.State = StateDisabled
	// dialCtx is the dial context; dialWatch cancels it on abandon.
	dialCtx, abandon := context.WithCancel(context.Background())
	abandon()
	fx.manager.setConnState(dialCtx, sup, StateConnecting)
	if sup.status.State != StateDisabled {
		t.Fatalf("state = %q after an abandoned dial, want %q", sup.status.State, StateDisabled)
	}
	// A live dial still reports its handshake state.
	fx.manager.setConnState(context.Background(), sup, StateConnecting)
	if sup.status.State != StateConnecting {
		t.Fatalf("state = %q after a live dial, want %q", sup.status.State, StateConnecting)
	}
}

func TestOutageBackoffResetsOnRetryAndRestart(t *testing.T) {
	for name, reset := range map[string]func(m *Manager){
		"retry":   func(m *Manager) { m.Retry("s1") },
		"restart": func(m *Manager) { m.Restart("s1") },
	} {
		t.Run(name, func(t *testing.T) {
			fx := newTestFixture(t)
			// n counts dial attempts; every dial fails because Docker is down.
			n := 0
			fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
				n++
				fx.dials <- n
				return dialResult{}, docker.ErrNotConnected
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := fx.manager.Start(ctx); err != nil {
				t.Fatalf("Start() = %v", err)
			}
			defer func() { _ = fx.manager.Stop(context.Background()) }()
			fx.waitDial(t)
			fx.waitArmsTotal(t, 1)
			advanceUntil(t, fx, time.Second, "second dial", fx.dials)
			fx.waitArmsTotal(t, 2)
			advanceUntil(t, fx, 2*time.Second, "third dial", fx.dials)
			fx.waitArmsTotal(t, 3)
			// The user resets the server; the next outage starts at 1 s again.
			reset(fx.manager)
			fx.waitDial(t)
			fx.waitArmsTotal(t, 4)
			// want holds the outage backoff: growth, then a restart from 1 s.
			want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, time.Second}
			if got := fx.clock.Waits(); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("waits = %v, want %v", got, want)
			}
		})
	}
}

func TestFetchAllTemplatesTreatsMethodNotFoundAsEmpty(t *testing.T) {
	// cases picks the code that the upstream returns for resources/templates/list.
	cases := []struct {
		// name identifies the case.
		name string
		// code is the JSON-RPC error code.
		code int64
		// wantErr reports whether the fetch must fail.
		wantErr bool
	}{
		{"method not found", jsonrpc.CodeMethodNotFound, false},
		{"internal error", jsonrpc.CodeInternalError, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := mcp.NewServer(&mcp.Implementation{Name: "no-templates", Version: "1"}, nil)
			srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
				return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
					if method == "resources/templates/list" {
						return nil, &jsonrpc.Error{Code: tc.code, Message: "scripted"}
					}
					return next(ctx, method, req)
				}
			})
			ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil))
			defer ts.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			sess, err := (&Manager{}).newUpstreamClient("s1").Connect(ctx,
				&mcp.StreamableClientTransport{Endpoint: ts.URL},
				&mcp.ClientSessionOptions{ProtocolVersion: legacyProtocolVersion})
			if err != nil {
				t.Fatalf("Connect() = %v", err)
			}
			defer func() { _ = sess.Close() }()
			templates, err := fetchAllTemplates(ctx, sess)
			if (err != nil) != tc.wantErr {
				t.Fatalf("fetchAllTemplates() error = %v, wantErr %v", err, tc.wantErr)
			}
			if len(templates) != 0 {
				t.Fatalf("templates = %d, want 0", len(templates))
			}
		})
	}
}
