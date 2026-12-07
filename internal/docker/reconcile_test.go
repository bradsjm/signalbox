// Contract: pumpEvents grows the reconnect wait across stream failures and
// resets it on each received message, so a flapping daemon does not hot-spin
// and a recovered stream reconnects fast.
// Defect: missing growth hot-spins against a dead daemon; a missing reset
// keeps waits long after recovery. No stronger test covers this: the
// integration events case only sees one healthy stream.
package docker

import (
	"context"
	"reflect"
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
	subscribe := func(ctx context.Context) (client.EventsResult, bool) {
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
	subscribe := func(ctx context.Context) (client.EventsResult, bool) {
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
