// Contract: Record never blocks the caller and every accepted call reaches
// call_records exactly once with its field values: batches insert when 200 rows
// are buffered (without waiting for a tick) and on each flush tick, a full
// queue drops and counts rows, Close inserts the remainder, and Prune deletes
// call records older than 14 d and activity events older than 90 d. A call's
// captured arguments and result reach call_records.payload as
// {"arguments","result","truncated"} JSON text, each part capped at 65 536
// bytes, and stay an empty string when the call has no captured parts.
//
// Defects that fail these tests: no size trigger (the first flush waits for the
// tick), a batch that loses or duplicates rows, a field mapped to the wrong
// column, Record blocking on a full queue, Close dropping buffered rows, a
// wrong retention cutoff or table, a payload that is not stored, not capped
// (unbounded database growth), or stored for a call without capture.
//
// No stronger test covers this: the store tests do not touch call_records and
// the gateway tests stop at the CallEvent callback.
package telemetry

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"signalbox/internal/store"
)

// newTestService opens a real store in a temp dir and returns a service on a
// fixed clock with tickers that never fire, plus a raw handle on the database.
func newTestService(t *testing.T, flush chan time.Time, opts ...Option) (*Service, *sql.DB) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "signalbox.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if flush == nil {
		flush = make(chan time.Time)
	}
	opts = append([]Option{WithTickers(Tickers{
		Flush: flush, Delta: make(chan time.Time), Prune: make(chan time.Time),
	})}, opts...)
	return New(st, opts...), raw
}

// countRows returns the row count of a table.
func countRows(t *testing.T, raw *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := raw.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// guard is the deadline for every channel operation in these tests; a
// broken implementation fails after it instead of hanging the package.
const guard = 5 * time.Second

// recvOK receives from ch or fails the test after the guard time. The bool
// is false when ch is closed.
func recvOK[T any](t *testing.T, ch <-chan T) (T, bool) {
	t.Helper()
	select {
	case v, ok := <-ch:
		return v, ok
	case <-time.After(guard):
		t.Fatal("timed out waiting for channel")
		panic("unreachable")
	}
}

// recv receives one value from ch or fails the test after the guard time.
func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	v, _ := recvOK(t, ch)
	return v
}

// send sends v on ch or fails the test after the guard time.
func send[T any](t *testing.T, ch chan<- T, v T) {
	t.Helper()
	select {
	case ch <- v:
	case <-time.After(guard):
		t.Fatal("timed out sending on channel")
	}
}

// within runs fn on its own goroutine and fails the test when it does not
// return within the guard time.
func within(t *testing.T, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	recv(t, done)
}

func TestRecorder_BatchesBySizeThenTick(t *testing.T) {
	flush := make(chan time.Time)
	svc, raw := newTestService(t, flush)
	flushed := make(chan int, 10)
	svc.afterFlush = func(n int) { flushed <- n }
	ctx := context.Background()
	go svc.Run(ctx)
	t.Cleanup(func() { _ = svc.Close(ctx) })

	started := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for i := 0; i < 250; i++ {
		svc.Record(Call{
			Started: started.Add(time.Duration(i) * time.Second), Duration: 1500 * time.Millisecond,
			ClientID: "c1", AgentName: "agent", AgentVersion: "1.2", Era: "modern",
			ServerID: "s1", Kind: "tool", Name: "tool-" + string(rune('A'+i%26)),
			Outcome: "tool_error", Error: "boom",
		})
	}
	if got := recv(t, flushed); got != 200 {
		t.Fatalf("first flush rows = %d, want 200 (size trigger)", got)
	}
	if got := countRows(t, raw, "call_records"); got != 200 {
		t.Fatalf("rows after size flush = %d, want 200", got)
	}
	send(t, flush, time.Time{})
	if got := recv(t, flushed); got != 50 {
		t.Fatalf("second flush rows = %d, want 50 (tick)", got)
	}
	if got := countRows(t, raw, "call_records"); got != 250 {
		t.Fatalf("rows after tick flush = %d, want 250", got)
	}

	// Row 0 is the earliest call; check every column against literals.
	var id, clientID, agentName, agentVersion, era, serverID, kind, name, outcome, errText string
	var startedAt, durationMs int64
	err := raw.QueryRow(`SELECT id, started_at, duration_ms, client_id, agent_name, agent_version,
		era, server_id, kind, name, outcome, error FROM call_records ORDER BY started_at LIMIT 1`).
		Scan(&id, &startedAt, &durationMs, &clientID, &agentName, &agentVersion, &era, &serverID, &kind, &name, &outcome, &errText)
	if err != nil {
		t.Fatal(err)
	}
	if startedAt != 1772600767000 || durationMs != 1500 || clientID != "c1" || agentName != "agent" ||
		agentVersion != "1.2" || era != "modern" || serverID != "s1" || kind != "tool" ||
		name != "tool-A" || outcome != "tool_error" || errText != "boom" {
		t.Fatalf("row mismatch: %d %d %s %s %s %s %s %s %s %s %s", startedAt, durationMs, clientID,
			agentName, agentVersion, era, serverID, kind, name, outcome, errText)
	}
	if len(id) != 26 {
		t.Fatalf("id %q is not a 26-char ULID", id)
	}
	var distinct int
	if err := raw.QueryRow("SELECT COUNT(DISTINCT id) FROM call_records").Scan(&distinct); err != nil || distinct != 250 {
		t.Fatalf("distinct ids = %d (%v), want 250", distinct, err)
	}
}

func TestRecorder_FullQueueDropsWithoutBlocking(t *testing.T) {
	svc, raw := newTestService(t, nil)
	// A tiny queue makes "full" reachable; nothing reads it because Run is not started.
	svc.queue = make(chan Call, 3)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 8; i++ {
			svc.Record(Call{ClientID: "c1", ServerID: "s1", Kind: "tool", Name: "t", Outcome: "ok"})
		}
	}()
	recv(t, done)
	if got := svc.Dropped(); got != 5 {
		t.Fatalf("Dropped() = %d, want 5", got)
	}
	// Close inserts what the queue still holds.
	if err := svc.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, raw, "call_records"); got != 3 {
		t.Fatalf("rows after Close = %d, want 3", got)
	}
}

func TestRecorder_CloseFlushesRemainderOfRunningService(t *testing.T) {
	svc, raw := newTestService(t, nil)
	ctx := context.Background()
	go svc.Run(ctx)
	for i := 0; i < 5; i++ {
		svc.Record(Call{ClientID: "c1", ServerID: "s1", Kind: "tool", Name: "t", Outcome: "ok"})
	}
	if err := svc.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, raw, "call_records"); got != 5 {
		t.Fatalf("rows after Close = %d, want 5", got)
	}
	// A call after Close is ignored: not queued for a flush that never
	// comes, not counted as dropped, not added to the live state.
	svc.Record(Call{ClientID: "late", ServerID: "s1", Kind: "tool", Name: "t", Outcome: "ok"})
	if got := len(svc.queue); got != 0 {
		t.Fatalf("queue length after Close = %d, want 0", got)
	}
	if got := svc.Dropped(); got != 0 {
		t.Fatalf("Dropped() = %d, want 0", got)
	}
	for _, c := range svc.Snapshot().Clients {
		if c.ID == "late" {
			t.Fatal("client recorded after Close is in the live state")
		}
	}
}

func TestPrune_DeletesOnlyRowsPastRetention(t *testing.T) {
	prune := make(chan time.Time)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	svc, raw := newTestService(t, nil, WithClock(func() time.Time { return now }))
	svc.tickers.Prune = prune
	day := 24 * time.Hour
	for _, r := range []struct {
		id  string
		age time.Duration
	}{{"c13", 13 * day}, {"c15", 15 * day}} {
		if _, err := raw.Exec("INSERT INTO call_records (id, started_at) VALUES (?, ?)", r.id, now.Add(-r.age).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []struct {
		id  string
		age time.Duration
	}{{"a89", 89 * day}, {"a91", 91 * day}} {
		if _, err := raw.Exec("INSERT INTO activity_events (id, ts, actor, type) VALUES (?, ?, 'x', 'y')", r.id, now.Add(-r.age).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}

	// The prune loop runs on the injected ticker: the loop takes a second
	// tick only after the first prune finished.
	ctx := context.Background()
	go svc.Run(ctx)
	t.Cleanup(func() { _ = svc.Close(ctx) })
	send(t, prune, time.Time{})
	send(t, prune, time.Time{})

	var ids []string
	rows, err := raw.Query("SELECT id FROM call_records UNION ALL SELECT id FROM activity_events ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if len(ids) != 2 || ids[0] != "a89" || ids[1] != "c13" {
		t.Fatalf("remaining ids = %v, want [a89 c13]", ids)
	}
}

func TestRecorder_PayloadStoredCappedOrEmpty(t *testing.T) {
	svc, raw := newTestService(t, nil)
	ctx := context.Background()
	// big exceeds the 65 536-byte cap of one payload part; it is a valid JSON string.
	big := `"` + strings.Repeat("x", 70000) + `"`
	started := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	svc.Record(Call{Started: started, ID: "off", Name: "t"})
	svc.Record(Call{Started: started, ID: "small", Name: "t",
		Arguments: json.RawMessage(`{"a":1}`), Result: json.RawMessage(`{"ok":true}`)})
	svc.Record(Call{Started: started, ID: "argsonly", Name: "t", Arguments: json.RawMessage(`{"a":1}`)})
	svc.Record(Call{Started: started, ID: "big", Name: "t",
		Arguments: json.RawMessage(`{"a":1}`), Result: json.RawMessage(big)})
	// flags holds the live hasPayload flag of each recorded call by ID.
	flags := map[string]bool{}
	svc.live.mu.Lock()
	for _, c := range svc.live.pending {
		flags[c.ID] = c.HasPayload
	}
	svc.live.mu.Unlock()
	if want := map[string]bool{"off": false, "small": true, "argsonly": true, "big": true}; !reflect.DeepEqual(flags, want) {
		t.Errorf("live hasPayload = %v, want %v", flags, want)
	}
	if err := svc.Close(ctx); err != nil {
		t.Fatal(err)
	}
	// payload returns the stored payload text of one record.
	payload := func(id string) string {
		var p string
		if err := raw.QueryRow("SELECT payload FROM call_records WHERE id = ?", id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got := payload("off"); got != "" {
		t.Errorf("payload without capture = %q, want empty", got)
	}
	if got, want := payload("small"), `{"arguments":{"a":1},"result":{"ok":true},"truncated":false}`; got != want {
		t.Errorf("payload = %q, want %q", got, want)
	}
	if got, want := payload("argsonly"), `{"arguments":{"a":1},"result":null,"truncated":false}`; got != want {
		t.Errorf("payload without result = %q, want %q", got, want)
	}
	// cut holds the decoded stored payload of the oversized call.
	var cut struct {
		Arguments json.RawMessage `json:"arguments"`
		Result    string          `json:"result"`
		Truncated bool            `json:"truncated"`
	}
	if err := json.Unmarshal([]byte(payload("big")), &cut); err != nil {
		t.Fatalf("decode big payload: %v", err)
	}
	// The result is the first 65 536 bytes of the raw text: the opening quote and 65 535 x.
	if want := `"` + strings.Repeat("x", 65535); cut.Result != want || !cut.Truncated || string(cut.Arguments) != `{"a":1}` {
		t.Errorf("big payload: result len %d (want %d), truncated %v, arguments %s", len(cut.Result), len(want), cut.Truncated, cut.Arguments)
	}
}
