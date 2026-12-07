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
// Contract (pagination): a list fetch stops with an error after 100 pages.
// Defect: an upstream that never ends its cursor chain loops the refresh
// forever. No stronger test covers this: no other test pages a list.
package upstream

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// flightFixture runs one claimed flight in a goroutine; fetches block until
// the test releases them, and done closes when runFlight returns.
type flightFixture struct {
	m        *Manager
	started  chan int
	release  chan struct{}
	done     chan struct{}
	calls    int
	cancelRC context.CancelFunc
}

func newFlightFixture(t *testing.T) *flightFixture {
	t.Helper()
	readyCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	fx := &flightFixture{
		m: &Manager{runCtx: context.Background(), sups: map[string]*supervisor{
			"s1": {id: "s1", readyCtx: readyCtx, refreshActive: true},
		}},
		started:  make(chan int, 8),
		release:  make(chan struct{}),
		done:     make(chan struct{}),
		cancelRC: cancel,
	}
	return fx
}

func (fx *flightFixture) fetch(context.Context) error {
	fx.calls++
	fx.started <- fx.calls
	<-fx.release
	return nil
}

func (fx *flightFixture) run() {
	go func() {
		fx.m.runFlight("s1", fx.fetch)
		close(fx.done)
	}()
}

func TestRefreshOnDemandRunsPendingOnce(t *testing.T) {
	fx := newFlightFixture(t)
	fx.run()
	if got := <-fx.started; got != 1 {
		t.Fatalf("first fetch = call %d, want 1", got)
	}
	// Three requests during the flight collapse into one pending refresh and
	// start no parallel fetch.
	for range 3 {
		fx.m.refreshOnDemand("s1", fx.fetch)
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
	sup := fx.m.sups["s1"]
	if sup.refreshActive || sup.refreshPending {
		t.Fatalf("flags after flight: active=%v pending=%v, want both false", sup.refreshActive, sup.refreshPending)
	}
}

func TestRefreshOnDemandStopsWhenReadyEnds(t *testing.T) {
	fx := newFlightFixture(t)
	fx.run()
	<-fx.started
	fx.m.refreshOnDemand("s1", fx.fetch)
	// The server leaves Ready while the first fetch runs: the pending
	// refresh must not run against a finished Ready generation.
	fx.cancelRC()
	fx.release <- struct{}{}
	<-fx.done
	if fx.calls != 1 {
		t.Fatalf("fetch calls = %d, want 1", fx.calls)
	}
	if fx.m.sups["s1"].refreshActive {
		t.Fatal("refreshActive = true after the flight ended")
	}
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
