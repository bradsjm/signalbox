// Contract: an on-demand capability refresh that is requested while another
// refresh runs is not lost: exactly one more fetch runs after the current
// one, however many requests arrived, no fetch runs in parallel, and no
// pending fetch runs after Ready ends. A failure reason longer than the byte
// cap keeps both its start (the failed step) and its end (the newest stderr).
// Defect: a list_changed during a running fetch is dropped, so the cache and
// every client tool list stay stale; or a long reason loses its first line.
// No stronger test covers this: the manager tests stub the refresh path, and
// the integration tests cannot place a notification inside a running fetch.
//
// Contract (serialization): one fetch runs at a time per server, and a refresh
// request made for a new session after a reconnect runs on that session.
// Defect: the Ready-entry retry loop and the on-demand flight fetched in
// parallel, so an older slow fetch overwrote newer lists; a flight kept the
// fetch closure of the old session. No stronger test covers this: the manager
// tests stub the refresh path and never overlap fetches.
//
// Contract: without a TTL refresh, even a queued notification must retry
// until success or cancellation. A successful first fetch could clear the
// retry for the next one. Other flight tests never fail a queued fetch.
//
// Contract (pagination): a list fetch stops with an error after 100 pages.
// Defect: an upstream that never ends its cursor chain loops the refresh
// forever. No stronger test covers this: no other test pages a list.
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
)

// startFlight claims and runs one refresh flight the way refreshFor does, and
// returns a channel that closes when the flight exits.
func startFlight(m *Manager, id string, retry bool) <-chan struct{} {
	m.mu.Lock()
	m.sups[id].refreshActive = true
	m.sups[id].refreshRetry = retry
	m.mu.Unlock()
	// done closes when runRefreshFlight returns.
	done := make(chan struct{})
	go func() {
		m.runRefreshFlight(id)
		close(done)
	}()
	return done
}

// flagsIdle reports whether the flight flags of a server are all clear.
func flagsIdle(m *Manager, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	sup := m.sups[id]
	return !sup.refreshActive && !sup.refreshPending && !sup.refreshRetry
}

// flightFixture runs one claimed flight in a goroutine; fetches block until
// the test releases them, and done closes when runRefreshFlight returns.
type flightFixture struct {
	m        *Manager
	sess     *mcp.ClientSession
	started  chan int
	release  chan struct{}
	done     <-chan struct{}
	calls    int
	inFlight atomic.Int32
	maxIn    atomic.Int32
	cancelRC context.CancelFunc
}

func newFlightFixture(t *testing.T) *flightFixture {
	t.Helper()
	readyCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	fx := &flightFixture{
		sess:     &mcp.ClientSession{},
		started:  make(chan int, 8),
		release:  make(chan struct{}),
		cancelRC: cancel,
	}
	fx.m = &Manager{runCtx: context.Background(), fetchFn: fx.fetch, sups: map[string]*supervisor{
		"s1": {id: "s1", session: fx.sess, readyCtx: readyCtx},
	}}
	return fx
}

func (fx *flightFixture) fetch(context.Context, string, *mcp.ClientSession) error {
	fx.calls++
	now := fx.inFlight.Add(1)
	defer fx.inFlight.Add(-1)
	if now > fx.maxIn.Load() {
		fx.maxIn.Store(now)
	}
	fx.started <- fx.calls
	<-fx.release
	return nil
}

func (fx *flightFixture) run(retry bool) {
	fx.done = startFlight(fx.m, "s1", retry)
}

// TestNotificationRetry checks the only recovery path for notifying lists.
func TestNotificationRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fx := newFlightFixture(t)
		clock := newFakeClock()
		fx.m.after = clock.After
		sup := fx.m.sups["s1"]
		sup.status.State, sup.listChanged = StateReady, true
		calls := 0
		fx.m.fetchFn = func(context.Context, string, *mcp.ClientSession) error {
			calls++
			switch calls {
			case 1:
				<-fx.release
				return nil
			case 3:
				return nil
			}
			return errTestBoom
		}
		fx.m.refreshFor("s1", fx.sess, true)
		synctest.Wait()
		fx.m.scheduleRefresh("s1")
		synctest.Wait()
		clock.Advance(500 * time.Millisecond)
		synctest.Wait()
		close(fx.release)
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("before backoff: %d fetches, want 2", calls)
		}
		clock.Advance(time.Second)
		synctest.Wait()
		if calls != 3 || !flagsIdle(fx.m, "s1") {
			t.Fatalf("after backoff: %d fetches, want 3 and idle", calls)
		}
		fx.m.scheduleRefresh("s1")
		synctest.Wait()
		clock.Advance(500 * time.Millisecond)
		synctest.Wait()
		fx.cancelRC()
		synctest.Wait()
		clock.Advance(time.Minute)
		synctest.Wait()
		if calls != 4 || !flagsIdle(fx.m, "s1") {
			t.Fatalf("after cancellation: %d fetches, want 4 and idle", calls)
		}
	})
}

func TestRefreshOnDemandRunsPendingOnce(t *testing.T) {
	fx := newFlightFixture(t)
	fx.run(false)
	if got := <-fx.started; got != 1 {
		t.Fatalf("first fetch = call %d, want 1", got)
	}
	// Three requests during the flight collapse into one pending refresh and
	// start no parallel fetch.
	for range 3 {
		fx.m.refreshFor("s1", fx.sess, false)
	}
	fx.release <- struct{}{}
	if got := <-fx.started; got != 2 {
		t.Fatalf("follow-up fetch = call %d, want 2", got)
	}
	fx.release <- struct{}{}
	<-fx.done
	if fx.calls != 2 {
		t.Fatalf("fetch calls = %d, want 2", fx.calls)
	}
	if !flagsIdle(fx.m, "s1") {
		t.Fatal("flight flags set after the flight ended")
	}
}

func TestRefreshOnDemandStopsWhenReadyEnds(t *testing.T) {
	fx := newFlightFixture(t)
	fx.run(false)
	<-fx.started
	fx.m.refreshFor("s1", fx.sess, false)
	// The server leaves Ready while the first fetch runs: the pending
	// refresh must not run against a finished Ready generation.
	fx.cancelRC()
	fx.release <- struct{}{}
	<-fx.done
	if fx.calls != 1 {
		t.Fatalf("fetch calls = %d, want 1", fx.calls)
	}
	if !flagsIdle(fx.m, "s1") {
		t.Fatal("flight flags set after the flight ended")
	}
}

// TestRefreshSerializesRetryAndOnDemand checks that a request during a
// Ready-entry fetch waits for it. Contract: one fetch runs at a time per
// server, and stored lists follow request order. Defect: the Ready-entry
// retry loop and the on-demand flight fetched in parallel, so a slow older
// fetch overwrote the newer lists in SQLite. No existing test covers this:
// the older tests stub the fetch and never read the store.
func TestRefreshSerializesRetryAndOnDemand(t *testing.T) {
	t.Run("never two fetches at once", func(t *testing.T) {
		fx := newFlightFixture(t)
		// The Ready-entry fetch starts through refreshFor, so the retry path
		// must claim the flight itself; a hand-set claim would hide a retry
		// path that starts a fetch without one.
		fx.m.refreshFor("s1", fx.sess, true)
		if got := <-fx.started; got != 1 {
			t.Fatalf("first fetch = call %d, want 1", got)
		}
		fx.m.refreshFor("s1", fx.sess, false)
		// The request must queue behind the running fetch. Checking the queue
		// mark here is deterministic; a second fetch that started in parallel
		// would only show as a scheduling-dependent overlap.
		fx.m.mu.Lock()
		queued := fx.m.sups["s1"].refreshPending
		fx.m.mu.Unlock()
		if !queued {
			t.Fatal("request during a running fetch was not queued behind it")
		}
		fx.release <- struct{}{}
		if got := <-fx.started; got != 2 {
			t.Fatalf("follow-up fetch = call %d, want 2", got)
		}
		fx.release <- struct{}{}
		if got := fx.maxIn.Load(); got != 1 {
			t.Fatalf("max concurrent fetches = %d, want 1", got)
		}
	})
	t.Run("newer lists win in the store", func(t *testing.T) {
		// fx holds a manager that runs the production fetch.
		fx := newTestFixture(t)
		fx.manager.refreshFn = nil
		// entered closes when the first tools/list arrives; release1 holds it.
		entered := make(chan struct{})
		release1 := make(chan struct{})
		// listCalls counts tools/list requests.
		var listCalls atomic.Int32
		// inList counts tools/list requests in the handler now; maxInList is
		// the highest value it reached.
		var inList, maxInList atomic.Int32
		srv := mcp.NewServer(&mcp.Implementation{Name: "slow-list", Version: "1"}, &mcp.ServerOptions{
			SupportedProtocolVersions: []string{"2025-11-25", "2025-06-18"},
		})
		srv.AddTool(&mcp.Tool{Name: "decl", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{}, nil
			})
		srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
			return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
				if method != "tools/list" {
					return next(ctx, method, req)
				}
				// now counts the tools/list calls inside the handler.
				now := inList.Add(1)
				defer inList.Add(-1)
				if now > maxInList.Load() {
					maxInList.Store(now)
				}
				// name holds the single tool this call serves.
				name := "new"
				if listCalls.Add(1) == 1 {
					close(entered)
					<-release1
					name = "old"
				}
				return &mcp.ListToolsResult{Tools: []*mcp.Tool{{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)}}}, nil
			}
		})
		ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil))
		defer ts.Close()
		// releaseOnce frees the held fetch on every exit path, so a failed
		// assertion cannot leave ts.Close waiting on the held handler.
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(release1) }) }
		defer release()
		// sessCh hands the dialed session to the test.
		sessCh := make(chan *mcp.ClientSession, 1)
		fx.manager.dialFn = func(ctx context.Context, _ serverRow, _ *supervisor) (dialResult, error) {
			fx.dials <- 1
			mc := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
			sess, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL},
				&mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
			if err != nil {
				return dialResult{}, err
			}
			sessCh <- sess
			return dialResult{
				session: sess, era: EraLegacy, protocolVersion: "2025-11-25", serverInfo: "{}",
				done: make(chan struct{}), cleanup: func(context.Context) { _ = sess.Close() },
			}, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if err := fx.manager.Start(ctx); err != nil {
			t.Fatalf("Start() = %v", err)
		}
		defer func() { _ = fx.manager.Stop(context.Background()) }()
		fx.waitDial(t)
		sess := <-sessCh
		// A list_changed arrives while the Ready-entry fetch holds the old list.
		<-entered
		fx.manager.refreshFor("s1", sess, false)
		// The request must queue behind the held fetch: the queue mark is set
		// and no second tools/list has reached the server. Both are read
		// before the release, so they do not depend on scheduling.
		fx.manager.mu.Lock()
		queued := fx.manager.sups["s1"].refreshPending
		fx.manager.mu.Unlock()
		if !queued || listCalls.Load() != 1 {
			t.Fatalf("pending = %v, tools/list calls = %d, want true and 1", queued, listCalls.Load())
		}
		release()
		for range 2 {
			select {
			case <-fx.caps:
			case <-time.After(5 * time.Second):
				t.Fatal("capability notification missing within 5 s")
			}
		}
		stored, err := fx.store.GetServerCapabilities(ctx, "s1")
		if err != nil {
			t.Fatalf("GetServerCapabilities() = %v", err)
		}
		lists, err := store.UnmarshalLists(stored.Tools, stored.Prompts, stored.Resources, stored.Templates)
		if err != nil {
			t.Fatalf("UnmarshalLists() = %v", err)
		}
		if len(lists.Tools) != 1 || lists.Tools[0].Name != "new" {
			t.Fatalf("stored tools = %+v, want the single tool new", lists.Tools)
		}
		if got := maxInList.Load(); got != 1 {
			t.Fatalf("max concurrent tools/list calls = %d, want 1", got)
		}
	})
}

// fetchCall records one scripted fetch of the rotation test.
type fetchCall struct {
	// sess is the session the fetch ran on.
	sess *mcp.ClientSession
	// ctxErr is the fetch context error at the start of the fetch.
	ctxErr error
}

// TestRefreshFlightUsesNewSessionAfterReconnect checks that a request for a
// new session survives a running flight of the old one. Contract: every
// fetch runs on the session that is live when it starts. Defect: the flight
// kept the fetch closure of the old session and dropped the closure of the
// new one, so the new session was never refreshed. No existing test covers
// this: the older tests use one session.
func TestRefreshFlightUsesNewSessionAfterReconnect(t *testing.T) {
	// setup builds a manager with session s1 live and a flight on s1 blocked in
	// its first fetch; later fetches return at once with the scripted errors.
	setup := func(t *testing.T, retry bool, errs map[int]error) (m *Manager, clock *fakeClock, s2 *mcp.ClientSession, rotate func(), started chan fetchCall, release chan struct{}, finished <-chan struct{}) {
		t.Helper()
		s1, s2 := &mcp.ClientSession{}, &mcp.ClientSession{}
		ctx1, cancel1 := context.WithCancel(context.Background())
		ctx2, cancel2 := context.WithCancel(context.Background())
		t.Cleanup(cancel1)
		t.Cleanup(cancel2)
		clock = newFakeClock()
		sup := &supervisor{id: "s1", session: s1, readyCtx: ctx1, readyCancel: cancel1}
		started = make(chan fetchCall, 8)
		release = make(chan struct{})
		// n counts fetches; only the flight goroutine runs them.
		n := 0
		m = &Manager{runCtx: context.Background(), after: clock.After, sups: map[string]*supervisor{"s1": sup}}
		m.fetchFn = func(ctx context.Context, _ string, sess *mcp.ClientSession) error {
			n++
			started <- fetchCall{sess: sess, ctxErr: ctx.Err()}
			if n == 1 {
				<-release
				return ctx.Err()
			}
			return errs[n]
		}
		rotate = func() {
			m.cancelReady(sup)
			m.mu.Lock()
			sup.session, sup.readyCtx, sup.readyCancel = s2, ctx2, cancel2
			m.mu.Unlock()
		}
		finished = startFlight(m, "s1", retry)
		return m, clock, s2, rotate, started, release, finished
	}
	t.Run("pending request runs on the new session", func(t *testing.T) {
		m, _, s2, rotate, started, release, finished := setup(t, false, nil)
		<-started
		rotate()
		m.refreshFor("s1", s2, false)
		release <- struct{}{}
		call := <-started
		<-finished
		if call.sess != s2 || call.ctxErr != nil {
			t.Fatalf("second fetch on session %p (want %p) with ctx error %v, want the new session and nil", call.sess, s2, call.ctxErr)
		}
		if !flagsIdle(m, "s1") {
			t.Fatal("flight flags set after the flight ended")
		}
	})
	t.Run("retry runs at once on the new session and backs off on failure", func(t *testing.T) {
		m, clock, s2, rotate, started, release, finished := setup(t, true, map[int]error{2: errTestBoom})
		<-started
		rotate()
		m.refreshFor("s1", s2, true)
		release <- struct{}{}
		call2 := <-started
		if call2.sess != s2 || call2.ctxErr != nil {
			t.Fatalf("second fetch on session %p (want %p) with ctx error %v, want the new session and nil", call2.sess, s2, call2.ctxErr)
		}
		// The old generation's cancel error must not cost a backoff wait; the
		// new generation's own failure must.
		<-clock.signals
		if got := clock.Waits(); len(got) != 1 || got[0] != time.Second {
			t.Fatalf("waits = %v, want one 1 s backoff after the new session failed", got)
		}
		clock.Advance(time.Second)
		call3 := <-started
		<-finished
		if call3.sess != s2 {
			t.Fatalf("retry fetch on session %p, want the new session %p", call3.sess, s2)
		}
		if !flagsIdle(m, "s1") {
			t.Fatal("flight flags set after the flight ended")
		}
	})
}

func TestCompactErrorKeepsStartAndEnd(t *testing.T) {
	head := "dial container: exit status 1"
	tail := "panic: newest stderr line"
	long := head + "\n" + strings.Repeat("x", 10000) + "\n" + tail
	got := compactError(errors.New(long))
	if len(got) > 4096 {
		t.Fatalf("len = %d, want <= 4096", len(got))
	}
	if !strings.HasPrefix(got, head) || !strings.HasSuffix(got, tail) {
		t.Fatalf("reason lost its start or end: %q ... %q", got[:40], got[len(got)-40:])
	}
}

// TestFetchPagesStopsAtLimit checks that a list that never ends returns an
// error. Contract: pagination stops after 100 pages. Defect: the fetch
// followed NextCursor without a bound and looped forever on a hostile
// upstream. No existing test covers pagination.
func TestFetchPagesStopsAtLimit(t *testing.T) {
	// calls counts page function runs.
	calls := 0
	_, err := fetchPages(context.Background(), func(context.Context, string) ([]int, string, error) {
		calls++
		return []int{calls}, "next", nil
	})
	if err == nil {
		t.Fatalf("fetchPages() = nil, want an error for an endless list")
	}
	if calls != 100 {
		t.Fatalf("page function ran %d times, want 100", calls)
	}
}
