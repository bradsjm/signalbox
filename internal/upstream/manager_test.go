// Contract: the supervisor state machine retries with 1, 2, 4, 8, 16 s
// backoff and latches Failed after 5 consecutive failures; Retry resets;
// Ready for 5 min resets the counter; health marks unhealthy then Failed;
// list-changed bursts refresh once; the client declares no roots.
// Defect: a wrong transition strands a server, restarts forever, or
// advertises capabilities the gateway must not use.
// No stronger test covers this: integration tests cannot script the clock.
//
// Contract (latch and Apply): a latched supervisor never reports Ready, and
// only a deleted row removes a supervisor (a failed row load keeps it).
// Defect: evictions latched the supervisor while it reported Ready; an
// unparsable spec dropped the supervisor and its volumes.
// No stronger test covers this: the other tests latch through dial failures
// and never corrupt the row.
//
// Contract (docker events): an event evicts a supervisor only when its
// container ID equals the live container's ID. Defect: events matched by
// name, which repeats across restarts of one revision, or an empty ID
// matched a server without a container. No stronger test covers this: other
// tests give each container a distinct name and a non-empty ID.
//
// Contract: short Ready disconnects and evictions back off once per exit.
// Defect: either exit could redial immediately, including when the other
// cause left a wake queued. Dial failure tests never enter Ready first.
//
// Contract (Docker outage): a dial that fails because Docker is not reachable
// retries with its own capped backoff and does not count toward the latch, so
// the server recovers when Docker returns; server failures still latch. Defect: an outage longer than the backoff schedule latched
// every container server in Failed. No stronger test covers this: the latch
// tests use a plain dial error.
package upstream

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/docker"
	"signalbox/internal/store"
	"signalbox/internal/store/db"
	"signalbox/test/fixtures/echoserver"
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
	// healthy is the health flag delivered with the state.
	healthy bool
}

// testFixture wires a manager over a real store with scripted dials.
type testFixture struct {
	// armsWaited counts consumed timer arm signals for waitArmsTotal.
	armsWaited int
	// store holds the fixture server rows for enable and Apply tests.
	store *store.Store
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
		store:     st,
		clock:     newFakeClock(),
		states:    make(chan stateEvent, 128),
		caps:      make(chan string, 16),
		dials:     make(chan int, 64),
		refreshes: make(chan string, 16),
	}
	// m holds the manager with test seams.
	m := New(st, nil, nil,
		func(id string) { fx.caps <- id },
		func(id string, state State, healthy bool) {
			fx.states <- stateEvent{id: id, state: state, healthy: healthy}
		},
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

// waitState waits for one state event with the wanted state and returns it.
func (fx *testFixture) waitState(t *testing.T, want State) stateEvent {
	t.Helper()
	// deadline bounds the wait without sleeping for state.
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-fx.states:
			if ev.state == want {
				return ev
			}
		case <-deadline:
			t.Fatalf("no %q state within 5 s", want)
		}
	}
}

// armsWaited counts consumed timer arm signals.
// waitArmsTotal waits until n total After calls happened since the test
// began, so entry, health, TTL, and backoff arms stay unambiguous.
func (fx *testFixture) waitArmsTotal(t *testing.T, n int) {
	t.Helper()
	for fx.armsWaited < n {
		select {
		case <-fx.clock.signals:
			fx.armsWaited++
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d timer arms, want %d", fx.armsWaited, n)
		}
	}
}

// advanceReadyBackoff checks that the supervisor waits before it dials again.
func (fx *testFixture) advanceReadyBackoff(t *testing.T, want time.Duration) {
	t.Helper()
	for {
		select {
		case n := <-fx.dials:
			t.Fatalf("dial %d before the %s backoff", n, want)
		case <-fx.clock.signals:
			wait := fx.clock.Waits()[fx.armsWaited]
			fx.armsWaited++
			if wait == 30*time.Second || wait == time.Minute {
				continue // Ready health and refresh timers.
			}
			if wait != want {
				t.Fatalf("Ready backoff = %s, want %s", wait, want)
			}
			fx.clock.Advance(want)
			return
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
	// attempts. waitArmsTotal syncs the fifth arm before advancing. The bounded
	// absence covers scheduler latency to the parked wait, not state.
	fx.waitArmsTotal(t, 5)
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

func TestDockerOutageNeverLatches(t *testing.T) {
	fx := newTestFixture(t)
	// outage is the number of dials that fail because Docker is not reachable;
	// it exceeds the latch limit of 5. Every later dial fails for the server.
	const outage = 8
	// n counts dial attempts.
	n := 0
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		n++
		fx.dials <- n
		if n <= outage {
			return dialResult{}, fmt.Errorf("upstream: start %q: %w", "img", docker.ErrNotConnected)
		}
		return dialResult{}, errTestBoom
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	fx.waitDial(t)
	fx.waitState(t, StateFailed)
	// Every outage dial retries, then 5 server failures follow; a supervisor
	// that counted the outage would stop after dial 5.
	for want := 2; want <= outage+5; want++ {
		if got := advanceUntil(t, fx, 60*time.Second, "retry dial", fx.dials); got != want {
			t.Fatalf("dial = %d, want %d", got, want)
		}
	}
	// The fifth server failure latches: no dial follows. The bounded absence
	// covers scheduler latency to the parked wait, as in TestBackoffAndLatch.
	fx.waitArmsTotal(t, outage+5)
	fx.clock.Advance(time.Hour)
	fx.clock.Advance(time.Hour)
	select {
	case got := <-fx.dials:
		t.Fatalf("dial %d after 5 server failures, want the latch", got)
	case <-time.After(100 * time.Millisecond):
	}
	// want holds the outage backoff (1 s doubling to the 60 s cap), then the
	// server failure backoff that starts again at 1 s.
	want := []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second, time.Minute, time.Minute,
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second,
	}
	if waits := fx.clock.Waits(); fmt.Sprint(waits) != fmt.Sprint(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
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
	// Sync the entry health and TTL arms, then advance six stable minutes:
	// both timers fire, the nil session skips the check, and the re-arms
	// prove the skip ran while keeping the backoff arm below unambiguous.
	fx.waitArmsTotal(t, 2)
	fx.clock.Advance(6 * time.Minute)
	fx.waitArmsTotal(t, 4)
	// The connection drops; the 5 min reset clears the counter, so the
	// next dial failure backs off 1 s, not 2 s.
	close(done)
	fx.waitDial(t)
	fx.waitState(t, StateFailed)
	// Sync the backoff arm, then advance exactly 1 s to drive dial 3.
	fx.waitArmsTotal(t, 5)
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
	// The callback carries the health flag, so consumers need no Status call.
	if ev := fx.waitState(t, StateReady); ev.healthy {
		t.Fatalf("onState healthy = true after a failed check, want false")
	}
	if got, _ := fx.manager.Status("s1"); got.State != StateReady || got.Healthy {
		t.Fatalf("Status() = %+v, want Ready and unhealthy", got)
	}
	// A passing check heals the server without leaving Ready.
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	if ev := fx.waitState(t, StateReady); !ev.healthy {
		t.Fatalf("onState healthy = false after a passing check, want true")
	}
	if got, _ := fx.manager.Status("s1"); got.State != StateReady || !got.Healthy {
		t.Fatalf("Status() = %+v, want Ready and healthy", got)
	}
	// Three consecutive failures move the server to Failed; the restart
	// backs off instead of retrying at once.
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	advanceUntil(t, fx, 30*time.Second, "health check", healthCalls)
	fx.waitState(t, StateFailed)
	// Retry steps until the backoff timer fires: orphaned health and TTL
	// timers have no waiter, so only the backoff arm restarts the server.
	advanceUntil(t, fx, time.Hour, "restart dial", fx.dials)
	fx.waitState(t, StateReady)
	if got, _ := fx.manager.Status("s1"); got.State != StateReady || !got.Healthy {
		t.Fatalf("Status() = %+v, want Ready and healthy", got)
	}
	// The recorded waits prove a 1 s backoff preceded the restart.
	found := false
	for _, d := range fx.clock.Waits() {
		if d == time.Second {
			found = true
		}
	}
	if !found {
		t.Fatalf("waits = %v, want a 1 s backoff", fx.clock.Waits())
	}
	// No timer remains due, so no further dial is possible.
	select {
	case n := <-fx.dials:
		t.Fatalf("dial %d after backoff restart, want no more attempts", n)
	default:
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
	// Drain the Ready-entry refresh so only the TTL refresh remains.
	<-fx.refreshes
	// Sync the entry health and TTL arms, then advance twenty idle
	// seconds, land activity, and advance twenty more: the server stayed
	// busy, so the 30 s tick skips the check and re-arms.
	fx.waitArmsTotal(t, 2)
	fx.clock.Advance(20 * time.Second)
	fx.manager.MarkActivity("s1")
	fx.clock.Advance(20 * time.Second)
	fx.waitArmsTotal(t, 3)
	// The synced re-arm proves the skipped tick ran; a non-blocking drain
	// then proves it sent nothing, with no timing involved.
	select {
	case <-healthCalls:
		t.Fatalf("health check ran for a busy server")
	default:
	}
	// The re-armed tick fires into a quiet server and checks health; the
	// TTL timer fires on the same advance and refreshes without a
	// list-changed declaration.
	fx.clock.Advance(30 * time.Second)
	select {
	case <-healthCalls:
	case <-time.After(5 * time.Second):
		t.Fatalf("no health check for an idle server within 5 s")
	}
	advanceUntil(t, fx, time.Second, "TTL refresh", fx.refreshes)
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

func TestStaleDieEventIgnored(t *testing.T) {
	// fx holds the manager with container-named connections.
	fx := newTestFixture(t)
	// done drops the first connection; done2 stays open after the restart.
	done := make(chan struct{})
	done2 := make(chan struct{})
	// stopStarted closes when the first teardown begins stopping.
	stopStarted := make(chan struct{})
	// allowStop gates the first teardown so the test can race a die event.
	allowStop := make(chan struct{})
	// releaseStop frees a blocked teardown if the test fails early.
	defer func() {
		select {
		case <-allowStop:
		default:
			close(allowStop)
		}
	}()
	// n counts dial attempts; the first names its container c-old.
	n := 0
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		n++
		fx.dials <- n
		// attempt holds this dial number for the cleanup below.
		attempt := n
		// name and finished hold the container name and done channel.
		name, finished := "c-old", done
		if n > 1 {
			name, finished = "c-new", done2
		}
		return dialResult{containerID: "id-" + name, containerName: name, done: finished, cleanup: func(context.Context) {
			if attempt == 1 {
				close(stopStarted)
				<-allowStop
			}
		}}, nil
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
	<-fx.refreshes
	// The old container name resolves while the server is Ready.
	if sup := fx.manager.supForContainer("c-old"); sup == nil {
		t.Fatalf("supForContainer(c-old) = nil, want the supervisor")
	}
	if got, _ := fx.manager.Status("s1"); got.ContainerName != "c-old" {
		t.Errorf("Status().ContainerName = %q, want c-old", got.ContainerName)
	}
	// Drop the connection. The test holds the teardown inside its stop so
	// a die event racing the stop finds no owner: the name clears before
	// the container stops.
	close(done)
	select {
	case <-stopStarted:
	case <-time.After(5 * time.Second):
		t.Fatalf("teardown never started within 5 s")
	}
	if sup := fx.manager.supForContainer("c-old"); sup != nil {
		t.Fatalf("supForContainer(c-old) found a supervisor during its stop, want nil")
	}
	if got, _ := fx.manager.Status("s1"); got.ContainerName != "" {
		t.Errorf("Status().ContainerName = %q during the stop, want empty", got.ContainerName)
	}
	close(allowStop)
	fx.advanceReadyBackoff(t, time.Second)
	// The restart proceeds with a fresh container instead of aborting,
	// and no stale eviction tears down the new Ready.
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	<-fx.refreshes
	if sup := fx.manager.supForContainer("c-new"); sup == nil {
		t.Fatalf("supForContainer(c-new) = nil, want the supervisor")
	}
	if sup := fx.manager.supForContainer("c-old"); sup != nil {
		t.Fatalf("supForContainer(c-old) found a supervisor, want nil")
	}
	// A die event for the removed container is ignored: no eviction flag
	// and no restart. The non-blocking drain is sound because an ignored
	// event schedules nothing that could dial later.
	fx.manager.handleDockerEvent("id-c-old")
	fx.manager.mu.Lock()
	evicted := fx.manager.sups["s1"].evicted
	fx.manager.mu.Unlock()
	if evicted {
		t.Fatalf("stale die event for c-old set evicted")
	}
	select {
	case n := <-fx.dials:
		t.Fatalf("dial %d after ignored die event, want no restart", n)
	default:
	}
	// A die event for the live container restarts it through the same path.
	fx.manager.handleDockerEvent("id-c-new")
	fx.advanceReadyBackoff(t, 2*time.Second)
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	<-fx.refreshes
	// Advance past health and TTL ticks. No timer can dial: health skips
	// the nil session and TTL only refreshes, so a non-blocking drain
	// proves no spurious restart without waiting.
	fx.clock.Advance(5 * time.Minute)
	select {
	case n := <-fx.dials:
		t.Fatalf("dial %d after stable Ready, want no more attempts", n)
	default:
	}
	if got, _ := fx.manager.Status("s1"); got.State != StateReady {
		t.Fatalf("Status() = %q, want Ready", got.State)
	}
}

// TestStaleDieEventWithReusedContainerNameIgnored checks that docker events
// match the container ID, not the name. Contract: a die or oom event evicts
// a supervisor only when its ID equals the live container's ID. Defect: the
// container name repeats across restarts of one revision, so a late event
// for the replaced container restarted the healthy replacement. No existing
// test covers this: TestStaleDieEventIgnored gives each container a distinct
// name.
func TestStaleDieEventWithReusedContainerNameIgnored(t *testing.T) {
	// fx holds the manager whose dials all reuse one container name.
	fx := newTestFixture(t)
	// done1 drops the first connection; done2 and done3 stay open.
	done1 := make(chan struct{})
	done2 := make(chan struct{})
	done3 := make(chan struct{})
	// dones and ids script the done channel and ID of each dial.
	dones := []chan struct{}{done1, done2, done3}
	ids := []string{"cid-1", "cid-2", "cid-3"}
	// n counts dial attempts.
	n := 0
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		n++
		fx.dials <- n
		return dialResult{containerID: ids[n-1], containerName: "sb-echo-1", done: dones[n-1], cleanup: func(context.Context) {}}, nil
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
	<-fx.refreshes
	// Dropping the connection replaces cid-1 with cid-2 under the same name.
	close(done1)
	fx.advanceReadyBackoff(t, time.Second)
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	<-fx.refreshes
	// Late events for the replaced container and a malformed event are ignored.
	fx.manager.handleDockerEvent("cid-1")
	fx.manager.handleDockerEvent("")
	fx.manager.mu.Lock()
	evicted, failures := fx.manager.sups["s1"].evicted, fx.manager.sups["s1"].failures
	fx.manager.mu.Unlock()
	if evicted || failures != 1 {
		t.Fatalf("evicted = %v failures = %d after stale events, want false and 1", evicted, failures)
	}
	select {
	case n := <-fx.dials:
		t.Fatalf("dial %d after stale events, want no restart", n)
	default:
	}
	if got, _ := fx.manager.Status("s1"); got.State != StateReady {
		t.Fatalf("Status() = %q, want Ready", got.State)
	}
	// An event for the live container still restarts it.
	fx.manager.handleDockerEvent("cid-2")
	fx.advanceReadyBackoff(t, 2*time.Second)
	if got := fx.waitDial(t); got != 3 {
		t.Fatalf("restart dial = %d, want 3", got)
	}
	fx.waitState(t, StateReady)
}

func TestLatchResetOnReenable(t *testing.T) {
	// fx holds the manager with always-failing dials.
	fx := newTestFixture(t)
	fx.failDialer(100, nil)
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	// Latch the supervisor with five consecutive failures.
	fx.waitDial(t)
	fx.waitState(t, StateFailed)
	for _, d := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
		advanceUntil(t, fx, d, "retry dial", fx.dials)
		fx.waitState(t, StateFailed)
	}
	// Disable parks it; the latch clears on entering Disabled.
	if err := fx.store.SetServerEnabled(ctx, "s1", false); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	fx.manager.Apply("s1")
	fx.waitState(t, StateDisabled)
	// Re-enable restarts through Starting instead of parking in Failed.
	if err := fx.store.SetServerEnabled(ctx, "s1", true); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	fx.manager.Apply("s1")
	fx.waitState(t, StateStarting)
	fx.waitDial(t)
}

func TestRemoteUnauthorizedNeedsAuth(t *testing.T) {
	// fx holds a manager for the dial constructor.
	fx := newTestFixture(t)
	// ts answers every request with HTTP 401.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer ts.Close()
	// row holds a remote server pointing at the 401 endpoint.
	row := serverRow{id: "s9", slug: "remote", spec: ServerSpec{
		Kind:   KindRemote,
		Remote: &RemoteSource{URL: ts.URL, Transport: TransportAuto, Auth: RemoteAuth{Type: AuthTypeNone}},
	}}
	// runCtx bounds manager-owned contexts for the direct dial.
	runCtx, stopManager := context.WithCancel(context.Background())
	defer stopManager()
	fx.manager.runCtx = runCtx
	// ctx bounds the dial.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// err holds the dial outcome.
	_, err := fx.manager.dialRemote(ctx, row, &supervisor{})
	// unauth reports the NeedsAuth classification.
	var unauth *errUnauthorized
	if !errors.As(err, &unauth) {
		t.Fatalf("dialRemote() = %v, want *errUnauthorized", err)
	}
}

func TestHeaderTransportRecords401(t *testing.T) {
	// codes holds the statuses to replay with the expected flag.
	codes := []struct {
		// code is the upstream status.
		code int
		// want reports the expected unauthorized flag.
		want bool
	}{
		{http.StatusUnauthorized, true},
		{http.StatusOK, false},
		{http.StatusInternalServerError, false},
	}
	for _, tc := range codes {
		// rt holds the transport with a stub base.
		rt := &headerTransport{}
		rt.base = roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.code, Header: make(http.Header)}, nil
		})
		// req holds the request to send.
		req, _ := http.NewRequest(http.MethodPost, "https://mcp.example.com/mcp", nil)
		if _, err := rt.RoundTrip(req); err != nil {
			t.Fatalf("RoundTrip() = %v, want nil", err)
		}
		if got := rt.unauthorized(); got != tc.want {
			t.Fatalf("unauthorized() = %v for status %d, want %v", got, tc.code, tc.want)
		}
	}
}

func TestRefreshRetryBackoff(t *testing.T) {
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
	// healthFn succeeds spuriously; the dummy session never reaches it.
	fx.manager.healthFn = func(context.Context, *mcp.ClientSession, bool) error { return nil }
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
	// calls carries fetch attempt numbers.
	calls := make(chan int, 16)
	// n counts fetch attempts; the first two fail.
	n := 0
	fx.manager.fetchFn = func(context.Context, string, *mcp.ClientSession) error {
		n++
		calls <- n
		if n < 3 {
			return errTestBoom
		}
		return nil
	}
	// sup holds the supervisor that owns the retry loop.
	fx.manager.mu.Lock()
	sup := fx.manager.sups["s1"]
	fx.manager.mu.Unlock()
	// finished closes when the retry flight returns.
	finished := startFlight(fx.manager, "s1", true)
	// Two failures back off 1 s and 2 s; the third attempt succeeds.
	advanceUntil(t, fx, time.Second, "refresh attempt", calls)
	advanceUntil(t, fx, 2*time.Second, "refresh attempt", calls)
	advanceUntil(t, fx, 4*time.Second, "refresh attempt", calls)
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatalf("refresh loop did not return after success")
	}
	if n != 3 {
		t.Fatalf("fetch calls = %d, want 3", n)
	}
	// A session change stops the loop: a new loop with failing fetches
	// returns after the backoff instead of retrying forever.
	// n2 counts the second loop attempts; fetchErr records how its
	// blocked fetch ended.
	n2 := 0
	var fetchErr error
	fetchStarted := make(chan struct{})
	fx.manager.fetchFn = func(ctx context.Context, _ string, _ *mcp.ClientSession) error {
		n2++
		calls <- 100 + n2
		close(fetchStarted)
		<-ctx.Done()
		fetchErr = ctx.Err()
		return fetchErr
	}
	// finished2 closes when the second flight returns.
	finished2 := startFlight(fx.manager, "s1", true)
	advanceUntil(t, fx, time.Second, "refresh attempt", calls)
	// End the Ready generation the way runReady exit does: replace the
	// session and cancel its fetch context. The blocked fetch must
	// observe cancellation and the loop must stop without another fetch.
	select {
	case <-fetchStarted:
	case <-time.After(5 * time.Second):
		t.Fatalf("second loop fetch did not start")
	}
	fx.manager.mu.Lock()
	sup.session = &mcp.ClientSession{}
	fx.manager.mu.Unlock()
	fx.manager.cancelReady(sup)
	select {
	case <-finished2:
	case <-time.After(5 * time.Second):
		t.Fatalf("refresh loop did not stop after the session changed")
	}
	if n2 != 1 {
		t.Fatalf("second loop fetch calls = %d, want 1", n2)
	}
	if fetchErr == nil {
		t.Fatalf("blocked fetch did not observe cancellation")
	}
}

func TestRetryBackoffYieldsWake(t *testing.T) {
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
	<-fx.refreshes
	// started carries retry loop fetch attempts.
	started := make(chan struct{}, 8)
	// fetch always fails so the loop backs off with the fake clock stopped.
	fx.manager.fetchFn = func(context.Context, string, *mcp.ClientSession) error {
		started <- struct{}{}
		return errTestBoom
	}
	// finished closes when the retry flight returns.
	finished := startFlight(fx.manager, "s1", true)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("retry fetch did not start")
	}
	// Disable while the retry loop backs off: the wake must reach
	// runReady so the server goes Stopping to Disabled. The loop must
	// not consume the wake from its backoff wait.
	if err := fx.store.SetServerEnabled(ctx, "s1", false); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	fx.manager.Apply("s1")
	fx.waitState(t, StateDisabled)
	// The runReady exit cancels the Ready context, which ends the loop
	// without another fetch.
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatalf("retry loop did not stop after disable")
	}
}

func TestLatchResetOnSpecChange(t *testing.T) {
	// fx holds the manager with always-failing dials.
	fx := newTestFixture(t)
	fx.failDialer(100, nil)
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	// Latch the supervisor with five consecutive failures.
	fx.waitDial(t)
	fx.waitState(t, StateFailed)
	for _, d := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
		advanceUntil(t, fx, d, "retry dial", fx.dials)
		fx.waitState(t, StateFailed)
	}
	// A spec change clears the latch on Apply and restarts immediately.
	if err := fx.store.UpdateServer(ctx, "s1", store.UpdateServerParams{
		DisplayName: "Echo", Kind: KindContainerStdio, Enabled: true,
		Spec:          `{"kind":"container-stdio","container":{"image":"y"},"env":[]}`,
		CallTimeoutMs: 120000,
	}); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
	fx.manager.Apply("s1")
	fx.waitState(t, StateStarting)
	fx.waitDial(t)
}

func TestFetchAndStoreUpdatesMetadata(t *testing.T) {
	// fx holds a manager without the refresh stub so the production fetch runs.
	fx := newTestFixture(t)
	fx.manager.refreshFn = nil
	// mux routes the MCP endpoint path to the fixture era router.
	mux := http.NewServeMux()
	mux.Handle("/mcp", echoserver.Handler(echoserver.New("both"), "both"))
	// ts serves the echo fixture in-process.
	ts := httptest.NewServer(mux)
	defer ts.Close()
	// sess holds the live session for the fetch.
	var sess *mcp.ClientSession
	fx.manager.dialFn = func(ctx context.Context, row serverRow, sup *supervisor) (dialResult, error) {
		fx.dials <- 1
		// mc holds the upstream client.
		mc := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
		// connectedSess holds the established session.
		connectedSess, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
		if err != nil {
			return dialResult{}, err
		}
		sess = connectedSess
		return dialResult{
			session:         connectedSess,
			modern:          true,
			era:             EraModern,
			protocolVersion: "2026-07-28",
			serverInfo:      "{}",
			done:            make(chan struct{}),
			cleanup:         func(context.Context) { _ = connectedSess.Close() },
		}, nil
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
	// caps holds the initial capability notification.
	select {
	case <-fx.caps:
	case <-time.After(30 * time.Second):
		t.Fatalf("no initial capability notification")
	}
	// stored holds the cached row with its content hash.
	stored, err := fx.store.GetServerCapabilities(ctx, "s1")
	if err != nil {
		t.Fatalf("GetServerCapabilities() = %v", err)
	}
	if stored.Hash == "" || stored.Era == "" {
		t.Fatalf("capabilities = %+v, want hash and era", stored)
	}
	// Overwrite the row with a wrong era but the identical hash and lists.
	if err := fx.store.UpsertServerCapabilities(ctx, db.UpsertServerCapabilitiesParams{
		ServerID: stored.ServerID, Tools: stored.Tools, Prompts: stored.Prompts,
		Resources: stored.Resources, Templates: stored.Templates, Hash: stored.Hash,
		Era: "WRONG", ProtocolVersion: "WRONG", ServerInfo: stored.ServerInfo,
		FetchedAt: stored.FetchedAt,
	}); err != nil {
		t.Fatalf("UpsertServerCapabilities() = %v", err)
	}
	// A refresh with unchanged lists repairs the metadata without firing
	// the callback; the callback would already have been sent above.
	if err := fx.manager.fetchAndStore(ctx, "s1", sess); err != nil {
		t.Fatalf("fetchAndStore() = %v", err)
	}
	// repaired holds the row after the refresh.
	repaired, err := fx.store.GetServerCapabilities(ctx, "s1")
	if err != nil {
		t.Fatalf("GetServerCapabilities() = %v", err)
	}
	if repaired.Era == "WRONG" || repaired.ProtocolVersion == "WRONG" {
		t.Fatalf("capabilities = %+v, want repaired era", repaired)
	}
	if repaired.Hash != stored.Hash {
		t.Fatalf("hash changed = %q, want unchanged %q", repaired.Hash, stored.Hash)
	}
	select {
	case id := <-fx.caps:
		t.Fatalf("capability notification for %q on unchanged lists, want none", id)
	default:
	}
}

func TestFetchSkipsUndeclaredLists(t *testing.T) {
	// fx holds a manager without the refresh stub so the production fetch runs.
	fx := newTestFixture(t)
	fx.manager.refreshFn = nil
	// srv holds a tools-only server: no prompts, resources, or templates.
	srv := mcp.NewServer(&mcp.Implementation{Name: "tools-only", Version: "1"}, &mcp.ServerOptions{
		SupportedProtocolVersions: []string{"2025-11-25", "2025-06-18"},
	})
	srv.AddTool(&mcp.Tool{Name: "solo", Description: "The only tool.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "solo"}}}, nil
		})
	// ts serves the tools-only server with legacy sessions.
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil))
	defer ts.Close()
	fx.manager.dialFn = func(ctx context.Context, row serverRow, sup *supervisor) (dialResult, error) {
		fx.dials <- 1
		// mc holds the upstream client.
		mc := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
		// connectedSess holds the established legacy session.
		connectedSess, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL},
			&mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
		if err != nil {
			return dialResult{}, err
		}
		return dialResult{
			session:         connectedSess,
			modern:          false,
			era:             EraLegacy,
			protocolVersion: "2025-11-25",
			serverInfo:      "{}",
			done:            make(chan struct{}),
			cleanup:         func(context.Context) { _ = connectedSess.Close() },
		}, nil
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
	// caps holds the initial capability notification; a tools-only
	// server must not fail prompts/list with -32601 and retry forever.
	select {
	case <-fx.caps:
	case <-time.After(30 * time.Second):
		t.Fatalf("no capability notification from tools-only server")
	}
	// stored holds the cached row: the tool plus empty other lists.
	stored, err := fx.store.GetServerCapabilities(ctx, "s1")
	if err != nil {
		t.Fatalf("GetServerCapabilities() = %v", err)
	}
	// tools holds the decoded cached tools.
	tools, err := store.UnmarshalLists(stored.Tools, stored.Prompts, stored.Resources, stored.Templates)
	if err != nil {
		t.Fatalf("UnmarshalLists() = %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "solo" {
		t.Fatalf("tools = %+v, want the solo tool", tools.Tools)
	}
	for _, column := range []string{stored.Prompts, stored.Resources, stored.Templates} {
		if column != "[]" {
			t.Fatalf("undeclared list column = %q, want []", column)
		}
	}
}

func TestHungFetchDoesNotBlockDisable(t *testing.T) {
	// fx holds a manager without the refresh stub so the production fetch runs.
	fx := newTestFixture(t)
	fx.manager.refreshFn = nil
	// inner serves the echo fixture for non-list methods.
	inner := echoserver.Handler(echoserver.New("both"), "both")
	// ts hangs list calls until the request context ends.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// body holds the JSON-RPC request for the method check.
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		// msg holds the decoded method name.
		var msg struct {
			Method string `json:"method"`
		}
		if err := json.Unmarshal(body, &msg); err != nil {
			return
		}
		switch msg.Method {
		case "tools/list", "prompts/list", "resources/list", "resources/templates/list":
			t.Logf("hanging %s", msg.Method)
			<-r.Context().Done()
			return
		default:
			r.Body = io.NopCloser(bytes.NewReader(body))
			inner.ServeHTTP(w, r)
		}
	}))
	defer ts.Close()
	fx.manager.dialFn = func(ctx context.Context, row serverRow, sup *supervisor) (dialResult, error) {
		fx.dials <- 1
		// mc holds the upstream client.
		mc := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
		// connectedSess holds the established session.
		connectedSess, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
		if err != nil {
			return dialResult{}, err
		}
		return dialResult{
			session:         connectedSess,
			modern:          true,
			era:             EraModern,
			protocolVersion: "2026-07-28",
			serverInfo:      "{}",
			done:            make(chan struct{}),
			cleanup:         func(context.Context) { _ = connectedSess.Close() },
		}, nil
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
	// Sync the entry health and TTL timer arms so the advance below
	// actually fires them; without this the Ready event can arrive
	// before runReady arms its timers.
	fx.waitArmsTotal(t, 2)
	// Fire the TTL refresh; its fetch hangs inside the list calls.
	fx.clock.Advance(61 * time.Second)
	// Disable while the fetch is hung: runReady must still process the
	// wake and move through Stopping to Disabled within the deadline.
	if err := fx.store.SetServerEnabled(ctx, "s1", false); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	fx.manager.Apply("s1")
	fx.waitState(t, StateStopping)
	fx.waitState(t, StateDisabled)
	// The Ready fetch context is cancelled on the way out, which is what
	// unblocks the hung fetch above.
	fx.manager.mu.Lock()
	// readyNil reports the cleared Ready context.
	readyNil := fx.manager.sups["s1"].readyCtx == nil
	fx.manager.mu.Unlock()
	if !readyNil {
		t.Fatalf("sup.readyCtx still set after Disabled")
	}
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

// TestEvictionLatchReportsFailed checks that a supervisor that five Docker
// evictions latched reports Failed. Contract: a latched supervisor never
// reports Ready. Defect: the eviction branch counted the failure but kept
// the state Ready and healthy while the supervisor stopped restarting.
// No existing test covers eviction latching: TestStaleDieEventIgnored
// covers one eviction only.
func TestEvictionLatchReportsFailed(t *testing.T) {
	// fx holds the manager with one container name for every dial.
	fx := newTestFixture(t)
	// n counts dial attempts.
	n := 0
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		n++
		fx.dials <- n
		return dialResult{containerID: "id-evict", containerName: "c-evict", done: make(chan struct{}), cleanup: func(context.Context) {}}, nil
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
	// Five Ready-then-evict cycles inside 5 min of fake time latch the supervisor.
	for i := range 5 {
		fx.waitDial(t)
		fx.waitState(t, StateReady)
		<-fx.refreshes
		fx.manager.handleDockerEvent("id-evict")
		if i < 4 {
			fx.advanceReadyBackoff(t, time.Second<<i)
		}
	}
	// ev holds the Failed event the latch must report.
	ev := fx.waitState(t, StateFailed)
	if ev.healthy {
		t.Fatalf("Failed event healthy = true, want false")
	}
	if got, _ := fx.manager.Status("s1"); got.State != StateFailed || got.Healthy {
		t.Fatalf("Status() = %q healthy=%v, want Failed and unhealthy", got.State, got.Healthy)
	}
}

// TestEvictionWithDisableIsNotAFailure checks that a die event that arrives
// together with a disable ends in Disabled without a Failed state. Contract:
// only a container death with no other cause counts toward the latch.
// Defect: a crash-looping server at four failures that was disabled during a
// die event published Failed and a server.failed event on its way out.
// No stronger test covers this: TestEvictionLatchReportsFailed never mixes an
// eviction with another wake cause.
func TestEvictionWithDisableIsNotAFailure(t *testing.T) {
	fx := newTestFixture(t)
	// n counts dial attempts.
	n := 0
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		n++
		fx.dials <- n
		return dialResult{containerID: "id-evict", containerName: "c-evict", done: make(chan struct{}), cleanup: func(context.Context) {}}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	// Four evictions bring the supervisor one failure short of the latch.
	for i := range 4 {
		fx.waitDial(t)
		fx.waitState(t, StateReady)
		<-fx.refreshes
		fx.manager.handleDockerEvent("id-evict")
		fx.advanceReadyBackoff(t, time.Second<<i)
	}
	fx.waitDial(t)
	fx.waitState(t, StateReady)
	<-fx.refreshes
	// The disable and the fifth eviction reach runReady in one wake.
	if err := fx.store.SetServerEnabled(ctx, "s1", false); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	fx.manager.mu.Lock()
	fx.manager.sups["s1"].evicted = true
	fx.manager.pokeLocked(fx.manager.sups["s1"])
	fx.manager.mu.Unlock()
	// The exit passes through Stopping to Disabled and never reports Failed.
	// deadline bounds the wait for the Disabled event.
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-fx.states:
			if ev.state == StateFailed {
				t.Fatalf("state Failed after a disable with an eviction, want Stopping then Disabled")
			}
			if ev.state == StateDisabled {
				return
			}
		case <-deadline:
			t.Fatalf("no Disabled state within 5 s")
		}
	}
}

// TestApplyKeepsServerOnLoadError checks that a failed row load does not
// delete a server. Contract: only a deleted row removes a server and its
// volumes. Defect: Apply treated an unparsable spec as a deletion and
// dropped the supervisor.
// No existing test covers Apply with a load error.
func TestApplyKeepsServerOnLoadError(t *testing.T) {
	// fx holds the manager with always-failing dials, so the supervisor
	// latches and parks in the wake wait.
	fx := newTestFixture(t)
	fx.failDialer(100, nil)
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
	fx.waitState(t, StateFailed)
	for _, d := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
		advanceUntil(t, fx, d, "retry dial", fx.dials)
		fx.waitState(t, StateFailed)
	}
	// An unparsable spec makes the next row load fail without deleting the row.
	if err := fx.store.UpdateServer(ctx, "s1", store.UpdateServerParams{
		DisplayName: "Echo", Kind: KindContainerStdio, Enabled: true,
		Spec: `{not json`, CallTimeoutMs: 120000,
	}); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
	fx.manager.Apply("s1")
	// A kept supervisor reloads, logs the error, and waits 5 s before the
	// next try; no other code path arms a 5 s timer here.
	for armed := false; !armed; {
		select {
		case <-fx.clock.signals:
		case <-time.After(5 * time.Second):
			t.Fatalf("no 5 s retry timer after Apply with a load error")
		}
		for _, d := range fx.clock.Waits() {
			armed = armed || d == 5*time.Second
		}
	}
	if _, ok := fx.manager.Status("s1"); !ok {
		t.Fatalf("Status(s1) found no supervisor after a load error, want it kept")
	}
}

// TestEmptyDieEventIgnoredForContainerlessServer checks that an event with an
// empty ID matches no supervisor. Contract: a malformed docker event never
// evicts a Ready server that has no container, such as a remote server,
// whose container ID is also empty. Defect: the empty-ID guard was missing,
// so the empty event equaled the empty container ID and evicted and
// restarted every containerless server. No existing test covers this: the
// other docker event tests give every supervisor a non-empty container ID.
// The supervisor loop does not run, so the result is read without a race
// against its reaction to a wake.
func TestEmptyDieEventIgnoredForContainerlessServer(t *testing.T) {
	// sup is a Ready remote server without a container.
	sup := &supervisor{id: "s1", wake: make(chan struct{}, 1), status: Status{State: StateReady}}
	m := &Manager{sups: map[string]*supervisor{"s1": sup}}
	m.handleDockerEvent("")
	m.mu.Lock()
	defer m.mu.Unlock()
	if sup.evicted || len(sup.wake) != 0 || sup.status.State != StateReady {
		t.Fatalf("evicted = %v, wakes = %d, state = %q, want false, 0, Ready", sup.evicted, len(sup.wake), sup.status.State)
	}
}
