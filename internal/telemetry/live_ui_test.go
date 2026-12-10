// Contract: the live state serves the live UI. Any request marks a client
// seen without losing its label, in-flight counts and the 5-minute window
// reach the edges, a request without an address or protocol version keeps
// the stored ones, open sessions keep a client active, tool edges and
// activity events travel in deltas, a streamed call carries the ID of its
// stored row, and client presence survives a restart through the clients table.
//
// Defects that fail these tests: a label-less request that erases the stored
// agent name or source address, an in-flight count that goes negative or never reaches a delta,
// a 5-minute window of 4 or 6 slots, presence that ignores open sessions,
// tool edges that appear only in snapshots, an activity event that is stored
// but never streamed (or the reverse), a streamed call whose ID differs from
// its row, a restart that forgets every client, a flush loop that never
// writes the last seen time.
//
// No stronger test covers this: live_test.go and recorder_test.go predate
// these features and cover only call counters and call_records.
package telemetry

import (
	"context"
	"testing"
	"time"

	"signalbox/internal/store"
)

// drained reports whether ch holds no delta right now.
func drained(ch <-chan LiveDelta) bool {
	select {
	case <-ch:
		return false
	default:
		return true
	}
}

func TestLive_SeenKeepsLabelAndMarksActive(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	l := newLive(clock.Now)
	l.Seen("c1", "agent", "2.0", "legacy", "192.0.2.7", "2025-11-25")
	clock.Set(t0.Add(10 * time.Second))
	// A later request without clientInfo or address must not erase them.
	l.Seen("c1", "", "", "", "", "")
	got := l.Snapshot().Clients
	if len(got) != 1 {
		t.Fatalf("clients = %+v, want one", got)
	}
	want := ClientLive{ID: "c1", AgentName: "agent", AgentVersion: "2.0", Era: "legacy", SourceIP: "192.0.2.7", ProtocolVersion: "2025-11-25", Presence: PresenceActive, LastSeen: t0.Add(10 * time.Second)}
	if got[0] != want {
		t.Fatalf("client = %+v, want %+v", got[0], want)
	}
}

func TestLive_InFlightReachesDeltaAndStopsAtZero(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	l := newLive(clock.Now)
	deltas, cancel := l.Subscribe()
	defer cancel()
	// inFlight returns the in-flight count of the one edge in the next delta.
	inFlight := func() int {
		t.Helper()
		l.emitDelta()
		d := recv(t, deltas)
		if len(d.Edges) != 1 || d.Edges[0].ClientID != "c1" || d.Edges[0].ServerID != "s1" {
			t.Fatalf("delta edges = %+v, want the edge c1 to s1", d.Edges)
		}
		return d.Edges[0].InFlight
	}
	l.InFlight("c1", "s1", 1)
	l.InFlight("c1", "s1", 1)
	if got := inFlight(); got != 2 {
		t.Fatalf("in flight = %d, want 2", got)
	}
	l.InFlight("c1", "s1", -1)
	l.InFlight("c1", "s1", -1)
	l.InFlight("c1", "s1", -1)
	if got := inFlight(); got != 0 {
		t.Fatalf("in flight after one release too many = %d, want 0", got)
	}
}

func TestLive_FiveMinuteWindowCountsFiveSlots(t *testing.T) {
	clock := &fakeClock{}
	l := newLive(clock.Now)
	// One call per minute for minutes 0 to 4; the first is an error.
	for m := 0; m < 5; m++ {
		clock.Set(t0.Add(time.Duration(m) * time.Minute))
		c := okCall("c1", "s1", "echo", time.Millisecond)
		if m == 0 {
			c.Outcome = "tool_error"
		}
		l.recordCall(c)
	}
	for _, tc := range []struct {
		at              time.Duration
		calls, errs, hr int
	}{
		{4 * time.Minute, 5, 1, 5},
		{5*time.Minute - time.Second, 5, 1, 5},
		{5 * time.Minute, 4, 0, 5},
		{8 * time.Minute, 1, 0, 5},
		{9 * time.Minute, 0, 0, 5},
	} {
		clock.Set(t0.Add(tc.at))
		s := edgeOf(t, l.Snapshot(), "c1", "s1").EdgeStats
		if s.Calls5m != tc.calls || s.Errors5m != tc.errs || s.Calls60m != tc.hr {
			t.Fatalf("at %v: 5m %d/%d 60m %d, want 5m %d/%d 60m %d", tc.at, s.Calls5m, s.Errors5m, s.Calls60m, tc.calls, tc.errs, tc.hr)
		}
	}
}

func TestLive_OpenSessionsKeepClientActive(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	l := newLive(clock.Now)
	// open is the session count that the fake counter reports for c1.
	open := 0
	l.sessions = func() map[string]int { return map[string]int{"c1": open} }
	l.Seen("c1", "agent", "1", "legacy", "", "")
	deltas, cancel := l.Subscribe()
	defer cancel()
	l.emitDelta()
	recv(t, deltas)

	// Two hours later the client is idle without sessions: no delta change
	// beyond the presence step, and no sessions in the view.
	clock.Set(t0.Add(2 * time.Hour))
	if c := l.Snapshot().Clients[0]; c.Presence != PresenceIdle || c.OpenSessions != 0 {
		t.Fatalf("without sessions: %+v, want idle and 0 sessions", c)
	}
	l.emitDelta()
	recv(t, deltas)

	// A session opens: the client turns active and appears in the next delta.
	open = 1
	if c := l.Snapshot().Clients[0]; c.Presence != PresenceActive || c.OpenSessions != 1 {
		t.Fatalf("with a session: %+v, want active and 1 session", c)
	}
	l.emitDelta()
	d := recv(t, deltas)
	if len(d.Clients) != 1 || d.Clients[0].Presence != PresenceActive || d.Clients[0].OpenSessions != 1 {
		t.Fatalf("delta clients = %+v, want c1 active with 1 session", d.Clients)
	}
	// Nothing changed since: no delta.
	l.emitDelta()
	if !drained(deltas) {
		t.Fatal("unchanged state produced a delta")
	}
}

func TestLive_ToolEdgesTravelInDeltas(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	l := newLive(clock.Now)
	deltas, cancel := l.Subscribe()
	defer cancel()
	l.recordCall(okCall("c1", "s1", "echo", time.Millisecond))
	l.recordCall(okCall("c1", "s1", "echo", time.Millisecond))
	l.recordCall(okCall("c1", "s1", "other", time.Millisecond))
	l.emitDelta()
	d := recv(t, deltas)
	if len(d.ToolEdges) != 2 || d.ToolEdges[0].Tool != "echo" || d.ToolEdges[0].Calls60s != 2 ||
		d.ToolEdges[1].Tool != "other" || d.ToolEdges[1].Calls60s != 1 {
		t.Fatalf("delta tool edges = %+v, want echo with 2 calls then other with 1", d.ToolEdges)
	}
	// Only the changed tool edge is announced.
	l.recordCall(okCall("c1", "s1", "other", time.Millisecond))
	l.emitDelta()
	d = recv(t, deltas)
	if len(d.ToolEdges) != 1 || d.ToolEdges[0].Tool != "other" || d.ToolEdges[0].Calls60s != 2 {
		t.Fatalf("second delta tool edges = %+v, want only other with 2 calls", d.ToolEdges)
	}
}

func TestService_RecordActivityStoredAndStreamed(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	svc, raw := newTestService(t, nil, WithClock(clock.Now))
	deltas, cancel := svc.Subscribe()
	defer cancel()
	err := svc.RecordActivity(context.Background(), store.ActivityEvent{
		Actor: "system", Type: "server.ready", SubjectType: "server", SubjectID: "s1", Summary: "Server alpha is ready",
	})
	if err != nil {
		t.Fatal(err)
	}
	// The delta holds only the activity event.
	svc.emitDelta()
	d := recv(t, deltas)
	if len(d.Activity) != 1 || len(d.Calls) != 0 || len(d.Edges) != 0 {
		t.Fatalf("delta = %+v, want one activity item and nothing else", d)
	}
	item := d.Activity[0]
	if item.Actor != "system" || item.Type != "server.ready" || item.SubjectType != "server" ||
		item.SubjectID != "s1" || item.Summary != "Server alpha is ready" {
		t.Fatalf("activity item = %+v", item)
	}
	// The stored row has the same ID and time as the streamed item.
	var id string
	var ts int64
	if err := raw.QueryRow(`SELECT id, ts FROM activity_events WHERE type = 'server.ready'`).Scan(&id, &ts); err != nil {
		t.Fatal(err)
	}
	if id != item.ID || ts != item.At.UnixMilli() {
		t.Fatalf("stored %s at %d, streamed %s at %d", id, ts, item.ID, item.At.UnixMilli())
	}
	// The event is not repeated.
	svc.emitDelta()
	if !drained(deltas) {
		t.Fatal("activity event streamed twice")
	}
}

func TestService_RecordStreamsStoredCallID(t *testing.T) {
	svc, raw := newTestService(t, nil)
	deltas, cancel := svc.Subscribe()
	defer cancel()
	svc.Record(Call{ClientID: "c1", ServerID: "s1", Kind: "tool", Name: "echo", Outcome: "ok", AgentName: "agent", Era: "modern"})
	svc.emitDelta()
	d := recv(t, deltas)
	if len(d.Calls) != 1 || len(d.Calls[0].ID) != 26 || d.Calls[0].AgentName != "agent" || d.Calls[0].Era != "modern" {
		t.Fatalf("delta calls = %+v, want one call with a 26-char ID and the agent label", d.Calls)
	}
	if err := svc.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM call_records WHERE id = ?`, d.Calls[0].ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows with the streamed ID = %d (%v), want 1", n, err)
	}
}

func TestService_LoadRestoresPresenceFromStore(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	svc, _ := newTestService(t, nil, WithClock(clock.Now))
	// The seed client "anonymous" exists in every database.
	seen := t0.Add(-2 * time.Hour)
	if err := svc.store.UpdateClientSeen(context.Background(), "anonymous", seen, "agent", "3.1", "modern", "198.51.100.4", "2026-07-28"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := svc.Snapshot().Clients
	want := ClientLive{ID: "anonymous", AgentName: "agent", AgentVersion: "3.1", Era: "modern", SourceIP: "198.51.100.4", ProtocolVersion: "2026-07-28", Presence: PresenceIdle, LastSeen: seen}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("clients = %+v, want [%+v]", got, want)
	}
}

func TestService_FlushTickPersistsSeenClient(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	flush := make(chan time.Time)
	svc, raw := newTestService(t, flush, WithClock(clock.Now))
	ctx := context.Background()
	go svc.Run(ctx)
	t.Cleanup(func() { _ = svc.Close(ctx) })
	svc.Seen("anonymous", "agent", "3.1", "legacy", "203.0.113.9", "2025-06-18")
	// The second send completes only after the loop finished the first tick.
	send(t, flush, time.Time{})
	send(t, flush, time.Time{})
	var lastSeen int64
	var name, version, era, ip, protocol string
	if err := raw.QueryRow(`SELECT last_seen_at, agent_name, agent_version, era, source_ip, protocol_version FROM clients WHERE id = 'anonymous'`).
		Scan(&lastSeen, &name, &version, &era, &ip, &protocol); err != nil {
		t.Fatal(err)
	}
	if lastSeen != t0.UnixMilli() || name != "agent" || version != "3.1" || era != "legacy" || ip != "203.0.113.9" || protocol != "2025-06-18" {
		t.Fatalf("stored client = %d %s %s %s %s %s, want %d agent 3.1 legacy 203.0.113.9 2025-06-18", lastSeen, name, version, era, ip, protocol, t0.UnixMilli())
	}
}
