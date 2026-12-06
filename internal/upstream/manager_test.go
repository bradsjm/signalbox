// Contract: the supervisor state machine retries with 1, 2, 4, 8, 16 s
// backoff and latches Failed after 5 consecutive failures; Retry resets;
// Ready for 5 min resets the counter; health marks unhealthy then Failed;
// list-changed bursts refresh once; the client declares no roots.
// Defect: a wrong transition strands a server, restarts forever, or
// advertises capabilities the gateway must not use.
// No stronger test covers this: integration tests cannot script the clock.
package upstream

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
)

// fakeClock is a manual clock for the manager after hook.
type fakeClock struct {
	// mu guards now, timers, and waits.
	mu sync.Mutex
	// now is the current fake time.
	now time.Time
	// timers holds pending timer channels by generation.
	timers map[int]fakeTimer
	// next assigns timer generations.
	next int
	// waits records every requested duration in order.
	waits []time.Duration
	// signals fires once per After call for arm synchronization.
	signals chan struct{}
}

// fakeTimer is one pending After channel.
type fakeTimer struct {
	// at is the fire time.
	at time.Time
	// ch receives the fire time.
	ch chan time.Time
}

// newFakeClock returns a clock fixed at the Unix epoch.
func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(0, 0), timers: map[int]fakeTimer{}, signals: make(chan struct{}, 4096)}
}

// Now returns the current fake time.
func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// After records d and returns a channel that fires on Advance.
func (f *fakeClock) After(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	select {
	case f.signals <- struct{}{}:
	default:
	}
	f.waits = append(f.waits, d)
	// ch holds the timer channel, buffered for stale fires.
	ch := make(chan time.Time, 1)
	f.timers[f.next] = fakeTimer{at: f.now.Add(d), ch: ch}
	f.next++
	return ch
}

// Advance moves the clock forward and fires due timers.
func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	// id holds one timer generation for the due check.
	for id, t := range f.timers {
		if !t.at.After(f.now) {
			select {
			case t.ch <- f.now:
			default:
			}
			delete(f.timers, id)
		}
	}
}

// Waits returns a copy of the recorded durations.
func (f *fakeClock) Waits() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration{}, f.waits...)
}

// stateEvent is one OnStateChanged callback.
type stateEvent struct {
	// id is the server ID.
	id string
	// state is the new state.
	state State
}

// testFixture wires a manager over a real store with scripted dials.
type testFixture struct {
	// manager is the unit under test.
	manager *Manager
	// clock is the injected fake clock.
	clock *fakeClock
	// states carries OnStateChanged callbacks.
	states chan stateEvent
	// caps carries OnCapabilitiesChanged callbacks.
	caps chan string
	// dials carries dial attempt numbers.
	dials chan int
	// refreshes carries refresh calls.
	refreshes chan string
}

// newTestFixture opens a store with one enabled server and a manager with
// scripted dial, health, and refresh seams.
func newTestFixture(t *testing.T) *testFixture {
	t.Helper()
	// ctx bounds the store setup.
	ctx := context.Background()
	t.Setenv("SIGNALBOX_MASTER_KEY", testMasterKey())
	// st holds a store with one enabled stdio server.
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.CreateServer(ctx, store.CreateServerParams{
		ID: "s1", Slug: "echo", DisplayName: "Echo", Kind: KindContainerStdio,
		Enabled: true, Spec: `{"kind":"container-stdio","container":{"image":"x"},"env":[]}`,
		CallTimeoutMs: 120000,
	}); err != nil {
		t.Fatalf("CreateServer() = %v", err)
	}
	// fx holds the fixture under construction.
	fx := &testFixture{
		clock:     newFakeClock(),
		states:    make(chan stateEvent, 128),
		caps:      make(chan string, 16),
		dials:     make(chan int, 64),
		refreshes: make(chan string, 16),
	}
	// m holds the manager with test seams.
	m := New(st, nil, nil,
		func(id string) { fx.caps <- id },
		func(id string, state State) { fx.states <- stateEvent{id: id, state: state} },
	)
	m.now = fx.clock.Now
	m.after = fx.clock.After
	m.refreshFn = func(id string, sess *mcp.ClientSession) { fx.refreshes <- id }
	fx.manager = m
	return fx
}

// testMasterKey returns a base64 32-byte zero key.
func testMasterKey() string {
	return base64.StdEncoding.EncodeToString(make([]byte, 32))
}

// waitDial waits for one dial attempt, reporting its number.
func (fx *testFixture) waitDial(t *testing.T) int {
	t.Helper()
	select {
	case n := <-fx.dials:
		return n
	case <-time.After(5 * time.Second):
		t.Fatalf("no dial attempt within 5 s")
		return 0
	}
}

// waitState waits for one state event with the wanted state.
func (fx *testFixture) waitState(t *testing.T, want State) {
	t.Helper()
	// deadline bounds the wait without sleeping for state.
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-fx.states:
			if ev.state == want {
				return
			}
		case <-deadline:
			t.Fatalf("no %q state within 5 s", want)
		}
	}
}

// waitArms waits for n timer arms.
func (fx *testFixture) waitArms(t *testing.T, n int) {
	t.Helper()
	for range n {
		select {
		case <-fx.clock.signals:
		case <-time.After(5 * time.Second):
			t.Fatalf("missing timer arm")
		}
	}
}

// advanceUntil advances the fake clock in steps until one signal arrives on
// ch. Steps retry the race between Advance and the supervisor arming its
// next timer; each step waits for the event, never a fixed delay for state.
func advanceUntil[T any](t *testing.T, fx *testFixture, step time.Duration, what string, ch <-chan T) T {
	t.Helper()
	for range 30 {
		fx.clock.Advance(step)
		select {
		case v := <-ch:
			return v
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatalf("no %s after clock steps", what)
	// unreachable reports the zero value after Fatalf.
	var unreachable T
	return unreachable
}

// failDialer scripts consecutive dial failures, then successes with a done
// channel the test controls.
func (fx *testFixture) failDialer(failures int, done chan struct{}) {
	// n counts dial attempts.
	n := 0
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		n++
		fx.dials <- n
		if n <= failures {
			return dialResult{}, errTestBoom
		}
		return dialResult{done: done, cleanup: func(context.Context) {}}, nil
	}
}

// errTestBoom is the scripted dial failure.
var errTestBoom = errBoom()

// errBoom builds the scripted dial failure value.
func errBoom() error {
	return errString("boom")
}

// errString is a static test error.
type errString string

// Error returns the test error message.
func (e errString) Error() string { return string(e) }

func TestBackoffAndLatch(t *testing.T) {
	// fx holds the manager with always-failing dials.
	fx := newTestFixture(t)
	fx.failDialer(100, nil)
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	// stop ends the supervisors at the end of the test.
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	// Attempt 1 runs without any clock advance; literal backoff steps drive
	// attempts 2-5 (steps only move the fake clock; the waits assertion
	// below checks the schedule against literals).
	fx.waitDial(t)
	fx.waitState(t, StateFailed)
	for _, d := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
		advanceUntil(t, fx, d, "retry dial", fx.dials)
		fx.waitState(t, StateFailed)
	}
	// The 16 s wait fires, then the supervisor latches Failed with no more
	// attempts. waitArms syncs the fifth arm before advancing. The bounded
	// absence covers scheduler latency to the parked wait, not state.
	fx.waitArms(t, 5)
	fx.clock.Advance(16 * time.Second)
	fx.clock.Advance(time.Hour)
	select {
	case n := <-fx.dials:
		t.Fatalf("dial %d after latch, want no more attempts", n)
	case <-time.After(100 * time.Millisecond):
	}
	// waits holds the recorded backoff durations in order.
	waits := fx.clock.Waits()
	// want holds the expected backoff schedule.
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits = %v, want %v", waits, want)
		}
	}
	if got, _ := fx.manager.Status("s1"); got.State != StateFailed {
		t.Fatalf("Status() = %q, want Failed", got.State)
	}
	// Retry resets the counter and dials again.
	fx.manager.Retry("s1")
	fx.waitDial(t)
}

func TestReadyResetAfterFiveMinutes(t *testing.T) {
	// fx holds the manager with first-attempt success.
	fx := newTestFixture(t)
	// done closes to drop the first connection.
	done := make(chan struct{})
	// n counts dial attempts.
	n := 0
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		n++
		fx.dials <- n
		if n == 1 {
			return dialResult{done: done, cleanup: func(context.Context) {}}, nil
		}
		return dialResult{}, errTestBoom
	}
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	// Six stable minutes pass, then the connection drops. The reset clears
	// the counter, so the next dial failure backs off 1 s, not 2 s: one
	// 1 s step drives dial 3.
	fx.clock.Advance(6 * time.Minute)
	close(done)
	fx.waitDial(t)
	fx.waitState(t, StateFailed)
	fx.clock.Advance(time.Second)
	fx.waitDial(t)
}

func TestHealthTransitions(t *testing.T) {
	// fx holds the manager with a stable connection.
	fx := newTestFixture(t)
	// done stays open for the test.
	done := make(chan struct{})
	// dummy stands in for the live session; the scripted health function
	// ignores it, and only its non-nil presence drives the health gate.
	dummy := &mcp.ClientSession{}
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		fx.dials <- 1
		return dialResult{session: dummy, done: done, cleanup: func(context.Context) {}}, nil
	}
	// healthCalls counts health check calls.
	healthCalls := make(chan int, 16)
	// n counts health outcomes: #1 fails, #2 heals, #3-#5 fail consecutively.
	n := 0
	fx.manager.healthFn = func(context.Context, *mcp.ClientSession, bool) error {
		n++
		healthCalls <- n
		if n == 2 {
			return nil
		}
		return errTestBoom
	}
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	// The first failure marks the server unhealthy without leaving Ready.
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	fx.waitState(t, StateReady)
	if got, _ := fx.manager.Status("s1"); got.State != StateReady || got.Healthy {
		t.Fatalf("Status() = %+v, want Ready and unhealthy", got)
	}
	// A passing check heals the server without leaving Ready.
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	fx.waitState(t, StateReady)
	if got, _ := fx.manager.Status("s1"); got.State != StateReady || !got.Healthy {
		t.Fatalf("Status() = %+v, want Ready and healthy", got)
	}
	// Three consecutive failures move the server to Failed and restart it.
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	fx.waitState(t, StateFailed)
	// The restart succeeds with a healthy Ready.
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	if got, _ := fx.manager.Status("s1"); got.State != StateReady || !got.Healthy {
		t.Fatalf("Status() = %+v, want Ready and healthy", got)
	}
}

func TestMarkActivitySkipsBusyServer(t *testing.T) {
	// fx holds the manager with a stable connection.
	fx := newTestFixture(t)
	// done stays open for the test.
	done := make(chan struct{})
	// dummy stands in for the live session.
	dummy := &mcp.ClientSession{}
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		fx.dials <- 1
		return dialResult{session: dummy, done: done, cleanup: func(context.Context) {}}, nil
	}
	// healthCalls counts health check calls.
	healthCalls := make(chan int, 16)
	fx.manager.healthFn = func(context.Context, *mcp.ClientSession, bool) error {
		healthCalls <- 1
		return nil
	}
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	// Sync the entry health arm, then advance twenty idle seconds, land
	// activity, and advance twenty more: the server stayed busy, so the
	// 30 s tick skips the check and re-arms.
	fx.waitArms(t, 1)
	fx.clock.Advance(20 * time.Second)
	fx.manager.MarkActivity("s1")
	fx.clock.Advance(20 * time.Second)
	fx.waitArms(t, 1)
	// The synced re-arm proves the skipped tick ran; a non-blocking drain
	// then proves it sent nothing, with no timing involved.
	select {
	case <-healthCalls:
		t.Fatalf("health check ran for a busy server")
	default:
	}
	// The re-armed tick fires into a quiet server and checks health.
	fx.clock.Advance(30 * time.Second)
	select {
	case <-healthCalls:
	case <-time.After(5 * time.Second):
		t.Fatalf("no health check for an idle server within 5 s")
	}
}

func TestListChangedDebounce(t *testing.T) {
	// fx holds the manager with a stable connection.
	fx := newTestFixture(t)
	// done stays open for the test.
	done := make(chan struct{})
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		fx.dials <- 1
		return dialResult{done: done, cleanup: func(context.Context) {}}, nil
	}
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	// The Ready entry refreshes once; drain it.
	<-fx.refreshes
	// Five burst notifications refresh once.
	for range 5 {
		fx.manager.scheduleRefresh("s1")
	}
	advanceUntil(t, fx, 500*time.Millisecond, "debounced refresh", fx.refreshes)
	// All burst timers fired and only the latest generation proceeds, so no
	// further send is possible; a non-blocking drain proves exactly one.
	select {
	case id := <-fx.refreshes:
		t.Fatalf("extra refresh for %q, want exactly one", id)
	default:
	}
	// One more notification refreshes once more.
	fx.manager.scheduleRefresh("s1")
	advanceUntil(t, fx, 500*time.Millisecond, "debounced refresh", fx.refreshes)
}

func TestClientDeclaresNoRoots(t *testing.T) {
	// fx holds a manager for the client constructor.
	fx := newTestFixture(t)
	// srv holds a legacy-only server for the initialize handshake.
	srv := mcp.NewServer(&mcp.Implementation{Name: "probe", Version: "1"}, &mcp.ServerOptions{
		SupportedProtocolVersions: []string{"2025-11-25", "2025-06-18"},
	})
	// ts serves the probe server with legacy sessions.
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil))
	defer ts.Close()
	// ctx bounds the handshake.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// sess holds the legacy-first session built by the manager constructor.
	sess, err := fx.manager.newUpstreamClient("s1").Connect(ctx,
		&mcp.StreamableClientTransport{Endpoint: ts.URL},
		&mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		t.Fatalf("Connect() = %v", err)
	}
	defer sess.Close()
	// got holds the server-observed client capabilities.
	var got *mcp.ClientCapabilities
	for ss := range srv.Sessions() {
		got = ss.InitializeParams().Capabilities
		break
	}
	if got == nil {
		t.Fatalf("no server session observed")
	}
	if got.RootsV2 != nil || got.Roots.ListChanged {
		t.Fatalf("capabilities declare roots: %+v", got)
	}
	if got.Elicitation != nil || got.Sampling != nil {
		t.Fatalf("capabilities declare elicitation or sampling: %+v", got)
	}
}
