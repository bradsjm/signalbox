// Contract: pumpEvents grows the reconnect wait across stream failures and
// resets it on each received message and when a stream stayed open for a
// while, so a flapping daemon does not hot-spin and a recovered stream
// reconnects fast. A reconnect replays from the last moment the stream was
// known good, so a cut does not lose die events.
// Defect: missing growth hot-spins against a dead daemon; a missing reset
// keeps waits at 30 s after every idle proxy cut; a missing Since loses the
// events that happen between the cut and the reconnect. No stronger test
// covers this: the integration events case only sees one healthy stream.
//
// Contract: RemoveOrphans removes stranded labeled containers but skips the
// ones this runtime tracks. Defect: a late Docker connect removes containers
// that supervisors just started. No stronger test covers this: the
// integration test only removes containers of another runtime.
package docker

import (
	"context"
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

// TestPumpEventsBackoff scripts two subscribe failures, one message stream,
// then a stop, and asserts the recorded waits grow and reset.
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
	r.pumpEvents(ctx, subscribe, client.EventsResult{}, false, out)
	// want holds the expected waits: growth across failures, reset on the
	// message, then growth again after the stream ends.
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, time.Second, 2 * time.Second}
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

// TestPumpEventsReconnectAfterStableStream scripts two failed subscribes, a
// short stream with one event, and a quiet stream that stays open 10 min and
// ends. It asserts the quiet stream resets the backoff and each reconnect
// replays from the right time.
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
	// now is the fake clock; every reading moves it forward by step.
	now := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	// step is the time that passes at each clock reading.
	step := 10 * time.Minute
	eventsNow = func() time.Time {
		now = now.Add(step)
		return now
	}
	// ctx bounds the scripted pump run.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// sinces records the Since value of each subscribe call.
	var sinces []string
	// endedStream returns a stream that delivers its messages and then closes.
	endedStream := func(msgs ...events.Message) client.EventsResult {
		msgCh := make(chan events.Message, len(msgs))
		for _, m := range msgs {
			msgCh <- m
		}
		close(msgCh)
		return client.EventsResult{Messages: msgCh, Err: make(chan error)}
	}
	// subscribe scripts: two failures, a stream with one event, a quiet stream, then the end.
	subscribe := func(ctx context.Context, since string) (client.EventsResult, bool) {
		sinces = append(sinces, since)
		switch len(sinces) {
		case 1, 2:
			return client.EventsResult{}, false
		case 3:
			// The event stream is short, so only the event time moves Since.
			step = time.Millisecond
			return endedStream(events.Message{Type: "container", Action: "die", TimeNano: 1700000000123456789,
				Actor: events.Actor{ID: "cid-1", Attributes: map[string]string{"name": "c1"}}}), true
		case 4:
			step = 10 * time.Minute
			return endedStream(), true
		default:
			cancel()
			return client.EventsResult{}, false
		}
	}
	// out carries the pumped events.
	out := make(chan Event, 8)
	// r holds a runtime that never dials the daemon in this test.
	r := New("stable-test")
	r.pumpEvents(ctx, subscribe, client.EventsResult{}, false, out)
	// wantWaits holds growth across the failures, a reset after the event,
	// a reset after the long quiet stream, and the final wait that the
	// cancelled context ends.
	wantWaits := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, time.Second, time.Second, 2 * time.Second}
	if !reflect.DeepEqual(waits, wantWaits) {
		t.Fatalf("waits = %v, want %v", waits, wantWaits)
	}
	if len(sinces) != 5 {
		t.Fatalf("subscribe calls = %d, want 5", len(sinces))
	}
	// The first three attempts have no healthy stream behind them; the
	// reconnect after the stream with an event replays from that event.
	if sinces[0] != "" || sinces[1] != "" || sinces[2] != "" {
		t.Fatalf("early sinces = %q, want empty", sinces[:3])
	}
	if want := "1700000000.123456789"; sinces[3] != want {
		t.Fatalf("since after event = %q, want %q", sinces[3], want)
	}
	// The quiet stream delivered nothing; the reconnect replays from its end,
	// a fake-clock time in 2001, never from the empty or the event value.
	if !strings.HasPrefix(sinces[4], "981") {
		t.Fatalf("since after quiet stream = %q, want a 2001 fake-clock timestamp", sinces[4])
	}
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
	r.pumpEvents(ctx, subscribe, client.EventsResult{Messages: msgCh, Err: make(chan error)}, true, out)
	// got holds any wrongly forwarded event.
	for got := range out {
		t.Fatalf("forwarded action %q, want only die and oom", got.Action)
	}
}

// TestRemoveOrphansSkipsTracked lists two labeled containers from a fake
// daemon, tracks one, and asserts that only the untracked one is removed.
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
	if want := []string{"stranded-id"}; !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
}
