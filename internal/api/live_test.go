// Contract: GET /api/v1/live requires a session, sends the telemetry
// snapshot first, then only deltas newer than the snapshot Seq, sends
// keep-alive comments on the injected ticker, and ends the response when
// the telemetry subscription closes so the browser reconnects.
// Defect: a stream that forwards deltas at or below the snapshot Seq makes
// the UI apply a change twice or out of order; one that stays open after the
// subscription closed leaves the UI frozen without a reconnect; an
// unauthenticated stream leaks call data; a stream that outlives a logout
// keeps sending call data to a browser whose session was revoked.
// No stronger existing test covers this: telemetry tests stop at the
// Subscribe channel and never see the HTTP stream or its session check.
package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"signalbox/internal/store"
	"signalbox/internal/telemetry"
)

// fakeLive is a LiveSource whose snapshot and delta channel the test owns.
type fakeLive struct {
	// snap is the snapshot that Snapshot returns.
	snap telemetry.LiveSnapshot
	// deltas feeds the subscription; closing it mimics a slow subscriber.
	deltas chan telemetry.LiveDelta
}

// Snapshot returns the fixed snapshot.
func (f *fakeLive) Snapshot() telemetry.LiveSnapshot { return f.snap }

// RecordActivity discards the event; tests that use fakeLive read no activity.
func (f *fakeLive) RecordActivity(context.Context, store.ActivityEvent) error { return nil }

// ForgetServer ignores the removal; fakeLive keeps its fixed snapshot.
func (f *fakeLive) ForgetServer(string) {}

// ForgetClient ignores the removal; fakeLive keeps its fixed snapshot.
func (f *fakeLive) ForgetClient(string) {}

// Subscribe returns the test-owned delta channel.
func (f *fakeLive) Subscribe() (<-chan telemetry.LiveDelta, func()) {
	return f.deltas, func() {}
}

func TestLive_RequiresSession(t *testing.T) {
	e := newEnv(t)
	e.admin()
	// conn reads only the headers, so an open stream fails the check instead of hanging it.
	conn := e.openSSE(http.MethodGet, "/api/v1/live", nil, "")
	if conn.status != http.StatusUnauthorized {
		t.Fatalf("GET /live without cookie status = %d, want 401", conn.status)
	}
}

func TestLive_SnapshotThenDeltaFromRealTelemetry(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// A call before the connection puts the live Seq at 1. The tick send
	// returns before the delta is emitted, so wait for the delta on a
	// separate subscription before the stream takes its snapshot.
	emitted, stopEmitted := e.tel.Subscribe()
	e.tel.Record(telemetry.Call{Started: time.Now(), ClientID: "c1", ServerID: "s1", Kind: "tool", Name: "first", Outcome: "ok"})
	e.deltaTick <- time.Now()
	select {
	case <-emitted:
	case <-time.After(5 * time.Second):
		t.Fatal("first delta was not emitted")
	}
	stopEmitted()

	// conn is the open live stream.
	conn := e.openSSE(http.MethodGet, "/api/v1/live", nil, cookie)
	if conn.status != http.StatusOK || conn.header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("GET /live = %d %q, want 200 text/event-stream", conn.status, conn.header.Get("Content-Type"))
	}
	// first holds the opening event.
	first := conn.mustNext()
	if first.name != "snapshot" {
		t.Fatalf("first event = %q, want snapshot", first.name)
	}
	// snap holds the decoded snapshot.
	var snap struct {
		Seq     uint64 `json:"seq"`
		Clients []struct {
			ID string `json:"id"`
		} `json:"clients"`
	}
	first.decode(t, &snap)
	if snap.Seq != 1 || len(snap.Clients) != 1 || snap.Clients[0].ID != "c1" {
		t.Fatalf("snapshot = %+v, want seq 1 with client c1", snap)
	}

	e.tel.Record(telemetry.Call{Started: time.Now(), ClientID: "c1", ServerID: "s1", Kind: "tool", Name: "second", Outcome: "ok"})
	e.deltaTick <- time.Now()
	// second holds the delta event.
	second := conn.mustNext()
	if second.name != "delta" {
		t.Fatalf("second event = %q, want delta", second.name)
	}
	// delta holds the decoded delta.
	var delta struct {
		Seq   uint64 `json:"seq"`
		Calls []struct {
			Name string `json:"name"`
		} `json:"calls"`
	}
	second.decode(t, &delta)
	if delta.Seq != 2 || len(delta.Calls) != 1 || delta.Calls[0].Name != "second" {
		t.Fatalf("delta = %+v, want seq 2 with call second", delta)
	}

	e.keepAlive <- time.Now()
	if ev := conn.mustNext(); ev.comment == "" || ev.name != "" {
		t.Fatalf("event after keep-alive tick = %+v, want a comment", ev)
	}
}

func TestLive_EndsAfterLogout(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// conn is the open live stream of the session that logs out.
	conn := e.openSSE(http.MethodGet, "/api/v1/live", nil, cookie)
	if ev := conn.mustNext(); ev.name != "snapshot" {
		t.Fatalf("first event = %q, want snapshot", ev.name)
	}
	if r := e.do(http.MethodPost, "/api/v1/auth/logout", nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", r.status)
	}
	e.keepAlive <- time.Now()
	conn.expectEnd()
}

func TestLive_EndsAtServerShutdown(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// conn is the open live stream.
	conn := e.openSSE(http.MethodGet, "/api/v1/live", nil, cookie)
	if ev := conn.mustNext(); ev.name != "snapshot" {
		t.Fatalf("first event = %q, want snapshot", ev.name)
	}
	close(e.shutdown)
	conn.expectEnd()
}

func TestLive_SkipsStaleDeltasAndEndsWhenSubscriptionCloses(t *testing.T) {
	// feed carries deltas to the stream; its snapshot has Seq 5.
	feed := &fakeLive{snap: telemetry.LiveSnapshot{Seq: 5}, deltas: make(chan telemetry.LiveDelta, 4)}
	e := newEnvOpts(t, envOpts{live: feed})
	cookie := e.login()
	feed.deltas <- telemetry.LiveDelta{Seq: 4}
	feed.deltas <- telemetry.LiveDelta{Seq: 5}
	feed.deltas <- telemetry.LiveDelta{Seq: 6}
	// conn is the open live stream.
	conn := e.openSSE(http.MethodGet, "/api/v1/live", nil, cookie)
	if ev := conn.mustNext(); ev.name != "snapshot" {
		t.Fatalf("first event = %q, want snapshot", ev.name)
	}
	// ev holds the first delta that the stream forwarded.
	ev := conn.mustNext()
	// delta holds the decoded forwarded delta.
	var delta struct {
		Seq uint64 `json:"seq"`
	}
	ev.decode(t, &delta)
	if ev.name != "delta" || delta.Seq != 6 {
		t.Fatalf("event after snapshot = %q seq %d, want delta seq 6 (4 and 5 are not newer than the snapshot)", ev.name, delta.Seq)
	}
	close(feed.deltas)
	conn.expectEnd()
}
