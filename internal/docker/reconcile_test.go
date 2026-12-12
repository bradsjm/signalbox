// Contract: pumpEvents grows the reconnect wait across stream ends and
// resets it only when a stream stayed open for a while, so a flapping daemon
// does not hot-spin, also when it replays events, and an idle proxy cut
// reconnects fast. A reconnect replays from the last delivered event, or
// from the open of the first healthy stream, so a cut never skips a die
// event.
// Defect: missing growth hot-spins against a dead daemon; a reset on replayed
// messages hot-spins a flapping stream; a missing reset keeps waits at 30 s
// after every idle proxy cut; a Since that moves past the last delivered
// event loses the events in the gap. No stronger test covers this: the
// integration events case only sees one healthy stream.
//
// Contract: RemoveOrphans removes stranded labeled containers but skips the
// ones this runtime tracks. Defect: a late Docker connect removes containers
// that supervisors just started. No stronger test covers this: the
// integration test only removes containers of another runtime.
//
// Contract: Sweep retries abandoned containers of this install without
// disturbing active or starting servers or young wizard tests. A failed
// Stop can leave a running container tracked after its supervisor forgets
// it. A stalled stop must not keep an expired wizard test alive. The
// startup and StopAll tests do not exercise that recovery path.
package docker

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

// TestPumpEventsBackoff scripts two subscribe failures, one short message
// stream, then a stop, and asserts the recorded waits keep growing.
func TestPumpEventsBackoff(t *testing.T) {
	// oldSleep holds the real sleeper restored after the test.
	oldSleep := eventsSleep
	t.Cleanup(func() { eventsSleep = oldSleep })
	// waits records requested reconnect waits without waiting.
	var waits []time.Duration
	eventsSleep = func(ctx context.Context, d time.Duration) bool {
		waits = append(waits, d)
		return ctx.Err() == nil
	}
	// ctx bounds the scripted pump run.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// msgCh carries one scripted die message, then ends the stream.
	msgCh := make(chan events.Message, 1)
	msgCh <- events.Message{Type: "container", Action: "die", Actor: events.Actor{Attributes: map[string]string{"name": "c1", "exitCode": "3"}, ID: "cid-1"}}
	close(msgCh)
	// calls counts subscribe attempts for the script.
	calls := 0
	// subscribe scripts two failures, one message stream, then ends the run.
	subscribe := func(ctx context.Context, since string) (client.EventsResult, bool) {
		calls++
		switch calls {
		case 1, 2:
			return client.EventsResult{}, false
		case 3:
			return client.EventsResult{Messages: msgCh, Err: make(chan error)}, true
		default:
			cancel()
			return client.EventsResult{}, false
		}
	}
	// out carries the pumped events for the assertion.
	out := make(chan Event, 8)
	// r holds a runtime that never dials the daemon in this test.
	r := New("backoff-test")
	r.pumpEvents(ctx, subscribe, client.EventsResult{}, false, time.Time{}, out)
	// want holds the expected waits: growth across the failures and across
	// the short stream, which a message does not reset.
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	if !reflect.DeepEqual(waits, want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	// got holds the single pumped event before the channel closes.
	got, ok := <-out
	if !ok {
		t.Fatalf("out closed without the die event")
	}
	if got != (Event{ContainerID: "cid-1", Container: "c1", Action: "die", ExitCode: 3}) {
		t.Fatalf("event = %+v, want c1 die exit 3", got)
	}
	// _, ok reports whether the pump closed the channel on return.
	if _, ok := <-out; ok {
		t.Fatalf("out not closed after pump return")
	}
}

// TestPumpEventsReconnectAfterStableStream drives the pump through a failed
// subscribe, a short stream with one die event, a quiet stream that stays
// open 10 min, and a final subscribe. It asserts that the short stream does
// not reset the backoff, the quiet stream does, and both reconnects replay
// from the delivered event.
func TestPumpEventsReconnectAfterStableStream(t *testing.T) {
	// oldSleep and oldNow hold the real seams restored after the test.
	oldSleep, oldNow := eventsSleep, eventsNow
	t.Cleanup(func() { eventsSleep, eventsNow = oldSleep, oldNow })
	// waits records requested reconnect waits without waiting.
	var waits []time.Duration
	eventsSleep = func(ctx context.Context, d time.Duration) bool {
		waits = append(waits, d)
		return ctx.Err() == nil
	}
	// mu guards now, the fake clock that the test sets.
	var mu sync.Mutex
	// t0 is the start of the fake clock.
	t0 := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	now := t0
	eventsNow = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	// setNow moves the fake clock.
	setNow := func(t time.Time) {
		mu.Lock()
		now = t
		mu.Unlock()
	}
	// reply is the scripted outcome of one subscribe call.
	type reply struct {
		// res holds the stream of a successful subscribe.
		res client.EventsResult
		// ok reports a successful subscribe.
		ok bool
	}
	// calls carries the Since of each subscribe; replies answers it.
	calls, replies := make(chan string), make(chan reply)
	subscribe := func(_ context.Context, since string) (client.EventsResult, bool) {
		calls <- since
		r := <-replies
		return r.res, r.ok
	}
	// ctx bounds the pump run.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// out carries the pumped events; done closes when the pump returns.
	out, done := make(chan Event, 8), make(chan struct{})
	// r holds a runtime that never dials the daemon in this test.
	r := New("stable-test")
	go func() {
		r.pumpEvents(ctx, subscribe, client.EventsResult{}, false, time.Time{}, out)
		close(done)
	}()
	// stream opens one scripted stream and returns its message channel.
	stream := func() chan events.Message {
		msgs := make(chan events.Message)
		replies <- reply{res: client.EventsResult{Messages: msgs, Err: make(chan error)}, ok: true}
		return msgs
	}
	// eventAt is the daemon time of the one die event.
	eventAt := t0.Add(time.Second)
	if since := <-calls; since != "" {
		t.Fatalf("first since = %q, want empty", since)
	}
	replies <- reply{}
	if since := <-calls; since != "" {
		t.Fatalf("second since = %q, want empty", since)
	}
	short := stream()
	short <- events.Message{Type: "container", Action: "die", TimeNano: eventAt.UnixNano(),
		Actor: events.Actor{ID: "cid-1", Attributes: map[string]string{"name": "c1"}}}
	if ev := <-out; ev.ContainerID != "cid-1" {
		t.Fatalf("event = %+v, want cid-1", ev)
	}
	close(short)
	// The reconnect after the short stream replays from the delivered event.
	if since, want := <-calls, "981173107.000000000"; since != want {
		t.Fatalf("since after event = %q, want %q", since, want)
	}
	quiet := stream()
	setNow(t0.Add(10 * time.Minute))
	close(quiet)
	// The quiet stream delivered nothing, so the replay point stays at the event.
	if since, want := <-calls, "981173107.000000000"; since != want {
		t.Fatalf("since after quiet stream = %q, want %q", since, want)
	}
	cancel()
	replies <- reply{}
	<-done
	// wantWaits holds growth across the failure and the short stream, the
	// reset after the 10 min stream, and the final wait that ctx ends.
	wantWaits := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, time.Second, 2 * time.Second}
	if !reflect.DeepEqual(waits, wantWaits) {
		t.Fatalf("waits = %v, want %v", waits, wantWaits)
	}
}

// TestPumpEventsQuietFirstStreamReplaysFromOpen opens one quiet stream after
// a failed subscribe, cuts it, and asserts that the reconnect replays from
// the moment that stream was requested.
func TestPumpEventsQuietFirstStreamReplaysFromOpen(t *testing.T) {
	// oldSleep and oldNow hold the real seams restored after the test.
	oldSleep, oldNow := eventsSleep, eventsNow
	t.Cleanup(func() { eventsSleep, eventsNow = oldSleep, oldNow })
	eventsSleep = func(ctx context.Context, _ time.Duration) bool { return ctx.Err() == nil }
	// opened is the fake clock reading when the healthy stream is requested.
	opened := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	eventsNow = func() time.Time { return opened }
	// calls carries the Since of each subscribe; replies answers it.
	calls, replies := make(chan string), make(chan client.EventsResult)
	// attempt counts subscribe calls; only the second one opens a stream.
	attempt := 0
	subscribe := func(ctx context.Context, since string) (client.EventsResult, bool) {
		attempt++
		select {
		case calls <- since:
		case <-ctx.Done():
			return client.EventsResult{}, false
		}
		if attempt != 2 {
			return client.EventsResult{}, false
		}
		return <-replies, true
	}
	// ctx bounds the pump run.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// done closes when the pump returns.
	done := make(chan struct{})
	go func() {
		New("quiet-test").pumpEvents(ctx, subscribe, client.EventsResult{}, false, time.Time{}, make(chan Event, 1))
		close(done)
	}()
	if since := <-calls; since != "" {
		t.Fatalf("first since = %q, want empty", since)
	}
	<-calls
	// quiet is the healthy stream that delivers nothing before the cut.
	quiet := make(chan events.Message)
	replies <- client.EventsResult{Messages: quiet, Err: make(chan error)}
	close(quiet)
	if since, want := <-calls, "981173106.000000000"; since != want {
		t.Fatalf("since after quiet stream = %q, want %q", since, want)
	}
	cancel()
	<-done
}

// TestPumpEventsDropsOtherActions checks that only die and oom reach out.
func TestPumpEventsDropsOtherActions(t *testing.T) {
	// oldSleep holds the real sleeper restored after the test.
	oldSleep := eventsSleep
	t.Cleanup(func() { eventsSleep = oldSleep })
	// firstCall ends the run after the first reconnect wait.
	firstCall := true
	eventsSleep = func(ctx context.Context, d time.Duration) bool {
		if firstCall {
			firstCall = false
			return true
		}
		return false
	}
	// msgCh carries one non-die non-oom message, then ends the stream.
	msgCh := make(chan events.Message, 1)
	msgCh <- events.Message{Type: "container", Action: "start", Actor: events.Actor{Attributes: map[string]string{"name": "c1"}}}
	close(msgCh)
	// ctx bounds the scripted pump run.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// subscribe keeps the runtime offline after the scripted stream.
	subscribe := func(ctx context.Context, since string) (client.EventsResult, bool) {
		return client.EventsResult{}, false
	}
	// out carries the pumped events for the assertion.
	out := make(chan Event, 8)
	// r holds a runtime that never dials the daemon in this test.
	r := New("drop-test")
	r.pumpEvents(ctx, subscribe, client.EventsResult{Messages: msgCh, Err: make(chan error)}, true, time.Now(), out)
	// got holds any wrongly forwarded event.
	for got := range out {
		t.Fatalf("forwarded action %q, want only die and oom", got.Action)
	}
}

// TestRemoveOrphansSkipsTracked lists two labeled containers from a fake
// daemon, tracks one, and asserts that only the untracked one is removed. It
// also lists one empty managed network with a pre-upgrade name and asserts
// that the connect-time pass removes it, so its address pool is free before
// the first server network is created.
func TestRemoveOrphansSkipsTracked(t *testing.T) {
	// removed records the container IDs that the fake daemon received DELETE for.
	var removed []string
	// mu guards removed against the server goroutines.
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/containers/json"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"Id":"tracked-id"},{"Id":"stranded-id"}]`))
		case req.Method == http.MethodDelete && strings.Contains(req.URL.Path, "/containers/"):
			mu.Lock()
			removed = append(removed, path.Base(req.URL.Path))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/networks"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"Id":"old-net-id","Name":"sb-net-echo"}]`))
		case req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/networks/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"old-net-id","Name":"sb-net-echo","Containers":{}}`))
		case req.Method == http.MethodDelete && strings.Contains(req.URL.Path, "/networks/"):
			mu.Lock()
			removed = append(removed, "network:"+path.Base(req.URL.Path))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	// cli dials the fake daemon with a pinned API version, so no ping runs.
	cli, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithAPIVersion("1.43"))
	if err != nil {
		t.Fatalf("client.New() = %v", err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	// r holds a connected runtime that owns one of the listed containers.
	r := New("orphan-test")
	r.cli, r.connected = cli, true
	r.track("tracked-id", func(context.Context) error { return nil })
	if err := r.RemoveOrphans(context.Background()); err != nil {
		t.Fatalf("RemoveOrphans() = %v", err)
	}
	if want := []string{"stranded-id", "network:old-net-id"}; !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
}

// TestSweepRecoversAbandonedContainers leaves both transports running after
// a failed stop and lists a running orphan from a previous gateway process.
func TestSweepRecoversAbandonedContainers(t *testing.T) {
	r := New("sweep")
	// mu protects the daemon's cleanup failures and successful removals.
	var mu sync.Mutex
	var removed []string
	unavailable := true
	r.cli = newFakeDaemon(t, func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/stop"):
			w.WriteHeader(http.StatusInternalServerError)
		case req.Method == http.MethodDelete && strings.Contains(req.URL.Path, "/containers/"):
			if unavailable {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			removed = append(removed, path.Base(req.URL.Path))
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(req.URL.Path, "/containers/json"):
			unavailable = false
			_, _ = fmt.Fprintf(w, `[
				{"Id":"stdio","State":"running","Labels":{"dev.signalbox.install":"sweep"}},
				{"Id":"http","State":"running","Labels":{"dev.signalbox.install":"sweep"}},
				{"Id":"old","State":"running","Labels":{"dev.signalbox.install":"sweep"}},
				{"Id":"tracked","State":"running","Labels":{"dev.signalbox.install":"sweep"}},
				{"Id":"starting","Names":["/starting"],"State":"created","Labels":{"dev.signalbox.install":"sweep"}},
				{"Id":"live","Names":["/alias","/live"],"State":"running","Labels":{"dev.signalbox.install":"sweep"}},
				{"Id":"other","State":"running","Labels":{"dev.signalbox.install":"elsewhere"}},
				{"Id":"new-test","State":"running","Created":%d,"Labels":{"dev.signalbox.install":"sweep","dev.signalbox.role":"test"}},
				{"Id":"starting-test","Names":["/starting"],"State":"running","Created":1,"Labels":{"dev.signalbox.install":"sweep","dev.signalbox.role":"test"}},
				{"Id":"old-test","State":"running","Created":1,"Labels":{"dev.signalbox.install":"sweep","dev.signalbox.role":"test"}}
			]`, time.Now().Unix())
		case strings.HasSuffix(req.URL.Path, "/networks"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(req.URL.Path, "/volumes"):
			_, _ = w.Write([]byte(`{"Volumes":[]}`))
		default:
			http.NotFound(w, req)
		}
	})
	r.connected = true
	// Both handles use the real stop path against the unavailable daemon.
	pr, pw := io.Pipe()
	sc := &StdioContainer{
		ID: "stdio", Stdout: pr, Stdin: pw,
		stop: func(ctx context.Context) error { return r.stopContainer(ctx, "stdio") },
	}
	r.trackStdio(sc)
	// trackHTTP publishes a handle with the same stop path as StartHTTP.
	trackHTTP := func(id string) *HTTPContainer {
		c := &HTTPContainer{
			ID:   id,
			stop: func(ctx context.Context) error { return r.stopHTTP(ctx, id, "sb-net-sweep-"+id) },
		}
		r.trackHTTP(c)
		return c
	}
	hc := trackHTTP("http")
	if sc.Stop(t.Context()) == nil || hc.Stop(t.Context()) == nil {
		t.Fatal("expected both stops to fail")
	}
	// The active handle must survive the sweep and be the only stop at shutdown.
	trackHTTP("tracked")
	trackHTTP("old-test")
	defer r.beginStart("starting")()
	got, err := r.Sweep(t.Context(), func(name string) bool { return name == "live" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.StopAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"stdio", "http", "old", "old-test", "tracked"}; got.Containers != 4 || !reflect.DeepEqual(removed, want) {
		t.Fatalf("Sweep() = %+v, removals through shutdown = %v, want %v", got, removed, want)
	}
}
