// Contract: the live state (TDS 5.6.3) reports per-edge calls and errors over
// the last 60 s and 60 min with exact slot rollover, counts errors by the
// outcome rule, takes the p95 from the last 64 durations, keeps the top 50
// tool edges, derives presence from the last request, and publishes deltas
// with increasing Seq that never block the producer. A deleted server or
// client leaves the snapshot together with its edges. A capability change
// must reach subscribers even when the server stays Ready, or tools go stale.
// Counting sessions must not hide a call finished in the next minute.
//
// Defects that fail these tests: a stale ring slot that is reused without
// being cleared or a window off by one slot, cancelled or input_required
// counted as errors, a p95 that includes durations older than 64 calls, an
// unsorted or uncut tool edge list, wrong presence boundaries, a slow
// subscriber that blocks the producer, a subscriber that misses a delta but
// stays open (its state goes stale), a hung channel operation (every one is
// guarded by a deadline), a deleted server or client that stays in /live
// snapshots until restart. Container statistics belong to a Ready server
// only: they reach the snapshot and the next delta, and any other state clears
// them; a sample that arrives late does not bring them back.
//
// No stronger test covers this: the recorder tests only check call_records,
// and no other package computes live state.
package telemetry

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock is a settable clock safe for concurrent reads.
type fakeClock struct {
	// ns holds the current time as Unix nanoseconds.
	ns atomic.Int64
}

// Now returns the fake time.
func (c *fakeClock) Now() time.Time { return time.Unix(0, c.ns.Load()).UTC() }

// Set moves the fake time.
func (c *fakeClock) Set(t time.Time) { c.ns.Store(t.UnixNano()) }

// t0 is aligned to a whole minute (1_700_000_040 s is divisible by 60).
var t0 = time.Unix(1_700_000_040, 0).UTC()

func okCall(client, server, tool string, d time.Duration) Call {
	return Call{ClientID: client, ServerID: server, Kind: "tool", Name: tool, Outcome: "ok", Duration: d}
}

func edgeOf(t *testing.T, snap LiveSnapshot, client, server string) EdgeLive {
	t.Helper()
	for _, e := range snap.Edges {
		if e.ClientID == client && e.ServerID == server {
			return e
		}
	}
	t.Fatalf("edge %s->%s missing in %+v", client, server, snap.Edges)
	return EdgeLive{}
}

func TestLive_WindowsRollOverAtSlotBoundaries(t *testing.T) {
	clock := &fakeClock{}
	l := newLive(clock.Now)
	// at records one call at offset d from t0 and returns the edge after
	// moving the clock to view.
	record := func(d time.Duration, outcome string) {
		clock.Set(t0.Add(d))
		c := okCall("c1", "s1", "echo", time.Millisecond)
		c.Outcome = outcome
		l.recordCall(c)
	}
	view := func(d time.Duration) EdgeStats {
		clock.Set(t0.Add(d))
		return edgeOf(t, l.Snapshot(), "c1", "s1").EdgeStats
	}
	sec := time.Second
	record(0, "ok")
	record(30*sec, "tool_error")
	record(59*sec, "ok")

	// want checks the four window counters.
	want := func(label string, s EdgeStats, c60, e60, c60m, e60m int) {
		t.Helper()
		if s.Calls60s != c60 || s.Errors60s != e60 || s.Calls60m != c60m || s.Errors60m != e60m {
			t.Fatalf("%s: got 60s %d/%d 60m %d/%d, want 60s %d/%d 60m %d/%d", label,
				s.Calls60s, s.Errors60s, s.Calls60m, s.Errors60m, c60, e60, c60m, e60m)
		}
	}
	want("t+59", view(59*sec), 3, 1, 3, 1)
	want("t+60 first call leaves 60 s window", view(60*sec), 2, 1, 3, 1)

	// A call at t+60 reuses the ring slot of the call at t0; the stale
	// contents must be cleared, not added to.
	record(60*sec, "ok")
	want("t+60 after slot reuse", view(60*sec), 3, 1, 4, 1)
	want("t+90 error leaves 60 s window", view(90*sec), 2, 0, 4, 1)
	want("t+3599 still in 60 min window", view(3599*sec), 0, 0, 4, 1)
	want("t+3600 minute 0 leaves 60 min window", view(3600*sec), 0, 0, 1, 0)

	// A call at t+3600 reuses the minute slot of minute 0.
	record(3600*sec, "ok")
	want("t+3600 after minute slot reuse", view(3600*sec), 1, 0, 2, 0)
	want("t+3660 minute 1 leaves 60 min window", view(3660*sec), 0, 0, 1, 0)
}

func TestLive_CallDuringSessionCount(t *testing.T) {
	for _, view := range []string{"snapshot", "delta"} {
		t.Run(view, func(t *testing.T) {
			clock := &fakeClock{}
			clock.Set(t0.Add(-time.Millisecond))
			l := newLive(clock.Now)
			l.sessions = func() map[string]int {
				clock.Set(t0)
				l.recordCall(okCall("c", "s", "echo", time.Millisecond))
				return nil
			}
			var edges []EdgeLive
			if view == "snapshot" {
				edges = l.Snapshot().Edges
			} else {
				deltas, cancel := l.Subscribe()
				defer cancel()
				l.emitDelta()
				select {
				case delta := <-deltas:
					edges = delta.Edges
				default:
					t.Fatal("missing call delta")
				}
			}
			if len(edges) != 1 || edges[0].Calls60s != 1 || edges[0].Calls60m != 1 {
				t.Fatalf("call missing from windows: %+v", edges)
			}
		})
	}
}

func TestLive_ErrorOutcomeRule(t *testing.T) {
	for outcome, wantErr := range map[string]int{
		"ok": 0, "cancelled": 0, "input_required": 0,
		"tool_error": 1, "protocol_error": 1, "denied": 1, "unknown": 1, "not_ready": 1, "timeout": 1,
	} {
		clock := &fakeClock{}
		clock.Set(t0)
		l := newLive(clock.Now)
		c := okCall("c1", "s1", "echo", time.Millisecond)
		c.Outcome = outcome
		l.recordCall(c)
		e := edgeOf(t, l.Snapshot(), "c1", "s1")
		if e.Calls60s != 1 || e.Errors60s != wantErr || e.Errors60m != wantErr {
			t.Errorf("outcome %q: calls %d errors %d/%d, want 1 call and %d errors", outcome, e.Calls60s, e.Errors60s, e.Errors60m, wantErr)
		}
	}
}

func TestLive_P95UsesLast64Durations(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	l := newLive(clock.Now)
	// Ten old slow calls must fall out of the 64-sample ring.
	for i := 0; i < 10; i++ {
		l.recordCall(okCall("c1", "s1", "echo", 1000*time.Millisecond))
	}
	// Durations 64..1 ms: nearest-rank p95 of 1..64 is the 61st value, 61 ms.
	for ms := 64; ms >= 1; ms-- {
		l.recordCall(okCall("c1", "s1", "echo", time.Duration(ms)*time.Millisecond))
	}
	if got := edgeOf(t, l.Snapshot(), "c1", "s1").P95Ms; got != 61 {
		t.Fatalf("p95 = %v ms, want 61", got)
	}
}

func TestLive_TopToolEdgesOrderedAndCutAt50(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	l := newLive(clock.Now)
	// Tool k is called k+1 times, so t00 has 1 call and t59 has 60.
	for k := 0; k < 60; k++ {
		for i := 0; i <= k; i++ {
			l.recordCall(okCall("c1", "s1", fmt.Sprintf("t%02d", k), time.Millisecond))
		}
	}
	// A denied call has no server and must not create an edge.
	l.recordCall(Call{ClientID: "c1", Kind: "tool", Name: "ghost", Outcome: "denied"})
	snap := l.Snapshot()
	if len(snap.ToolEdges) != 50 {
		t.Fatalf("tool edges = %d, want 50", len(snap.ToolEdges))
	}
	for i, te := range snap.ToolEdges {
		wantTool := fmt.Sprintf("t%02d", 59-i)
		if te.Tool != wantTool || te.Calls60m != 60-i {
			t.Fatalf("position %d: got %s/%d, want %s/%d", i, te.Tool, te.Calls60m, wantTool, 60-i)
		}
	}
	if len(snap.Edges) != 1 || snap.Edges[0].Calls60m != 1830 {
		t.Fatalf("edges = %+v, want one edge with 1830 calls", snap.Edges)
	}
	if snap.Edges[0].LastTool != "t59" {
		t.Fatalf("last tool = %q, want t59", snap.Edges[0].LastTool)
	}
}

func TestLive_PresenceBoundaries(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	l := newLive(clock.Now)
	l.recordCall(Call{ClientID: "c1", AgentName: "agent", AgentVersion: "2.0", Era: "legacy", Outcome: "ok"})
	for _, tc := range []struct {
		after time.Duration
		want  string
	}{
		{0, PresenceActive},
		{60*time.Second - time.Nanosecond, PresenceActive},
		{60 * time.Second, PresenceIdle},
		{24*time.Hour - time.Nanosecond, PresenceIdle},
		{24 * time.Hour, PresenceOffline},
	} {
		clock.Set(t0.Add(tc.after))
		snap := l.Snapshot()
		c := snap.Clients[0]
		if c.Presence != tc.want || c.AgentName != "agent" || c.AgentVersion != "2.0" || c.Era != "legacy" {
			t.Fatalf("after %v: %+v, want presence %s", tc.after, c, tc.want)
		}
	}
}

func TestLive_ServerStateInSnapshot(t *testing.T) {
	l := newLive(time.Now)
	l.ServerState("s2", "Connecting", false)
	l.ServerState("s1", "Ready", true)
	l.ServerState("s2", "Ready", true)
	snap := l.Snapshot()
	if len(snap.Servers) != 2 || snap.Servers[0] != (ServerLive{ID: "s1", State: "Ready", Healthy: true}) ||
		snap.Servers[1] != (ServerLive{ID: "s2", State: "Ready", Healthy: true}) {
		t.Fatalf("servers = %+v", snap.Servers)
	}
}

func TestLive_CapabilitiesChangeWhileReady(t *testing.T) {
	l := newLive(func() time.Time { return t0 })
	l.ServerState("a", "Ready", true)
	l.ServerState("b", "Ready", true)
	l.emitDelta()
	deltas, cancel := l.Subscribe()
	defer cancel()
	l.CapabilitiesChanged("a")
	l.CapabilitiesChanged("a")
	l.emitDelta()
	select {
	case d := <-deltas:
		if len(d.Servers) != 1 || d.Servers[0] != (ServerLive{ID: "a", State: "Ready", Healthy: true}) {
			t.Fatalf("server delta = %+v", d.Servers)
		}
	default:
		t.Fatal("no capability delta")
	}
}

func TestLive_ServerStatsFollowReadyState(t *testing.T) {
	l := newLive(time.Now)
	// stats returns the statistics fields of server s1 in the snapshot.
	stats := func() (cpu *float64, mem, limit *uint64) {
		s := l.Snapshot().Servers
		if len(s) != 1 {
			t.Fatalf("servers = %+v, want one", s)
		}
		return s[0].CPUPercent, s[0].MemoryBytes, s[0].MemoryLimitBytes
	}
	// A sample of an unknown server creates nothing.
	l.ServerStats("s1", 5, 1, 2)
	if got := l.Snapshot().Servers; len(got) != 0 {
		t.Fatalf("servers after an unknown sample = %+v, want none", got)
	}
	l.ServerState("s1", "Connecting", false)
	l.ServerStats("s1", 5, 1, 2)
	if cpu, _, _ := stats(); cpu != nil {
		t.Fatalf("cpu while Connecting = %v, want none", *cpu)
	}
	l.ServerState("s1", "Ready", true)
	deltas, cancel := l.Subscribe()
	defer cancel()
	l.ServerStats("s1", 12.5, 300, 1000)
	cpu, mem, limit := stats()
	if cpu == nil || *cpu != 12.5 || mem == nil || *mem != 300 || limit == nil || *limit != 1000 {
		t.Fatalf("stats = %v %v %v, want 12.5 300 1000", cpu, mem, limit)
	}
	// The sample marks the server changed, so the next delta carries it.
	l.emitDelta()
	select {
	case d := <-deltas:
		if len(d.Servers) != 1 || d.Servers[0].CPUPercent == nil || *d.Servers[0].CPUPercent != 12.5 {
			t.Fatalf("delta servers = %+v, want s1 with cpu 12.5", d.Servers)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no delta after a statistics sample")
	}
	// Leaving Ready clears the values and a late sample does not restore them.
	l.ServerState("s1", "Failed", false)
	l.ServerStats("s1", 99, 9, 9)
	if cpu, mem, limit := stats(); cpu != nil || mem != nil || limit != nil {
		t.Fatalf("stats after Failed = %v %v %v, want none", cpu, mem, limit)
	}
	l.emitDelta()
	select {
	case d := <-deltas:
		if len(d.Servers) != 1 || d.Servers[0].State != "Failed" || d.Servers[0].CPUPercent != nil {
			t.Fatalf("delta servers = %+v, want s1 Failed without stats", d.Servers)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no delta after leaving Ready")
	}
}

func TestLive_SlowSubscriberNeverBlocksProducer(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	delta := make(chan time.Time)
	svc, _ := newTestService(t, nil, WithClock(clock.Now))
	svc.tickers.Delta = delta
	ctx := context.Background()
	go svc.Run(ctx)
	t.Cleanup(func() { _ = svc.Close(ctx) })

	fast, cancelFast := svc.Subscribe()
	// slow never reads; no deferred cancel, because a broken producer
	// holds the live lock and cancel would hang the test cleanup.
	slow, _ := svc.Subscribe()

	// 20 windows exceed the slow subscriber buffer of 8. Every step has a
	// deadline, so a producer blocked by the slow subscriber fails the test.
	const windows = 20
	for i := 0; i < windows; i++ {
		within(t, func() {
			svc.Record(okCall("c1", "s1", fmt.Sprintf("tool-%d", i), time.Duration(i)*time.Millisecond))
		})
		send(t, delta, time.Time{})
		d := recv(t, fast)
		if len(d.Calls) != 1 || len(d.Edges) != 1 {
			t.Fatalf("window %d: %d calls, %d edges, want 1 and 1", i, len(d.Calls), len(d.Edges))
		}
		if d.Seq != uint64(i+1) || d.Calls[0].Name != fmt.Sprintf("tool-%d", i) ||
			d.Calls[0].DurationMs != int64(i) || d.Edges[0].Calls60s != i+1 {
			t.Fatalf("window %d: seq %d call %+v edge calls %d", i, d.Seq, d.Calls[0], d.Edges[0].Calls60s)
		}
	}

	// The slow subscriber kept the 8 buffered deltas, then was closed on the
	// first overflow so its consumer reconnects with a fresh snapshot.
	for n := 1; n <= 8; n++ {
		d, ok := recvOK(t, slow)
		if !ok || d.Seq != uint64(n) {
			t.Fatalf("slow delta %d: seq %d open %v, want seq %d open", n, d.Seq, ok, n)
		}
	}
	if _, ok := recvOK(t, slow); ok {
		t.Fatal("slow channel still open after overflow")
	}
	if got := svc.Snapshot().Seq; got != windows {
		t.Fatalf("Snapshot().Seq = %d, want %d", got, windows)
	}

	// The fast subscriber stays subscribed until it cancels; cancel twice is safe.
	cancelFast()
	cancelFast()
	if _, ok := recvOK(t, fast); ok {
		t.Fatal("fast channel still open after cancel")
	}
}

// TestLive_ForgetRemovesDeletedServerAndClientWithTheirEdges checks that a
// deleted server or client leaves the snapshot with its edges, and that
// other entries stay. Defect: deleted entries stay in /live until restart.
func TestLive_ForgetRemovesDeletedServerAndClientWithTheirEdges(t *testing.T) {
	clock := &fakeClock{}
	clock.Set(t0)
	l := newLive(clock.Now)
	l.recordCall(okCall("c1", "s1", "echo", time.Millisecond))
	l.recordCall(okCall("c1", "s2", "echo", time.Millisecond))
	l.recordCall(okCall("c2", "s2", "echo", time.Millisecond))
	l.ServerState("s1", "Ready", true)
	l.ServerState("s2", "Ready", true)

	l.ForgetServer("s1")
	snap := l.Snapshot()
	if len(snap.Servers) != 1 || snap.Servers[0].ID != "s2" {
		t.Fatalf("servers after ForgetServer(s1) = %+v, want only s2", snap.Servers)
	}
	if len(snap.Edges) != 2 || len(snap.ToolEdges) != 2 || len(snap.Clients) != 2 {
		t.Fatalf("after ForgetServer(s1): edges %d, tool edges %d, clients %d; want 2, 2, 2", len(snap.Edges), len(snap.ToolEdges), len(snap.Clients))
	}
	l.ForgetClient("c2")
	snap = l.Snapshot()
	if len(snap.Clients) != 1 || snap.Clients[0].ID != "c1" {
		t.Fatalf("clients after ForgetClient(c2) = %+v, want only c1", snap.Clients)
	}
	if len(snap.Edges) != 1 || snap.Edges[0].ClientID != "c1" || snap.Edges[0].ServerID != "s2" ||
		len(snap.ToolEdges) != 1 || snap.ToolEdges[0].ClientID != "c1" {
		t.Fatalf("after ForgetClient(c2): edges %+v, tool edges %+v; want only c1->s2", snap.Edges, snap.ToolEdges)
	}
	// Reports that arrive after the delete: the supervisor teardown of s1,
	// a call of c2 that was in flight, and in-flight counts of both.
	l.ServerState("s1", "Disabled", false)
	l.InFlight("c2", "s2", -1)
	l.InFlight("c1", "s1", -1)
	l.recordCall(okCall("c2", "s2", "echo", time.Millisecond))
	l.recordCall(okCall("c1", "s1", "echo", time.Millisecond))
	snap = l.Snapshot()
	if len(snap.Servers) != 1 || len(snap.Clients) != 1 || len(snap.Edges) != 1 || len(snap.ToolEdges) != 1 {
		t.Fatalf("after late reports: servers %+v, clients %+v, edges %+v, tool edges %+v; want only s2, c1, c1->s2",
			snap.Servers, snap.Clients, snap.Edges, snap.ToolEdges)
	}
}
