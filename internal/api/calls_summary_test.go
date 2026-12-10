// Contract: GET /api/v1/calls/summary totals the calls of a window per group
// (none, server, client, name) with exact call and error counts, nearest-rank
// p95, distinct client counts, the kind, server, and client filters, and an
// order of most calls first with ties by key; a window without calls still
// returns one item for groupBy none. GET /activity?subjectId= returns only
// the events of that subject. An admin action reaches the live delta as an
// activity item with the stored event.
// Defect: a group key that mixes fields, a cancelled call counted as error,
// a p95 over the wrong rows, a client count that counts calls, a filter that
// is ignored, a window that includes older rows, an unstable order, an
// audit write that skips the live stream.
// No stronger existing test covers this: store tests never run the SQL
// through the HTTP layer, and telemetry tests never see admin actions.
package api

import (
	"database/sql"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"signalbox/internal/store/db"
)

// summaryResult is the decoded summary response.
type summaryResult struct {
	// Window echoes the requested window.
	Window string `json:"window"`
	// Items holds the groups in response order.
	Items []CallSummaryItem `json:"items"`
}

// summary fetches one summary query.
func (e *env) summary(t *testing.T, cookie, query string) summaryResult {
	t.Helper()
	r := e.do(http.MethodGet, "/api/v1/calls/summary?"+query, nil, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("GET /calls/summary?%s = %d: %s", query, r.status, r.body)
	}
	// out holds the decoded summary.
	var out summaryResult
	r.decode(t, &out)
	return out
}

func TestCallSummary_GroupsCountErrorsAndP95(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// at returns the start time of a call that began the given time ago.
	at := func(ago time.Duration) int64 { return time.Now().Add(-ago).UnixMilli() }
	e.insertCalls(
		db.InsertCallRecordParams{ID: "r1", StartedAt: at(10 * time.Minute), DurationMs: 10, ClientID: "c1", ServerID: "s1", Kind: "tool", Name: "echo", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "r2", StartedAt: at(10 * time.Minute), DurationMs: 20, ClientID: "c1", ServerID: "s1", Kind: "tool", Name: "echo", Outcome: "tool_error"},
		db.InsertCallRecordParams{ID: "r3", StartedAt: at(10 * time.Minute), DurationMs: 30, ClientID: "c2", ServerID: "s1", Kind: "tool", Name: "echo", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "r4", StartedAt: at(10 * time.Minute), DurationMs: 40, ClientID: "c2", ServerID: "s1", Kind: "tool", Name: "other", Outcome: "cancelled"},
		db.InsertCallRecordParams{ID: "r5", StartedAt: at(10 * time.Minute), DurationMs: 100, ClientID: "c1", ServerID: "s2", Kind: "prompt", Name: "greet", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "r6", StartedAt: at(10 * time.Minute), DurationMs: 5, ClientID: "c3", ServerID: "", Kind: "tool", Name: "ghost", Outcome: "denied"},
		// r7 is outside the 1 h window and inside the 24 h window.
		db.InsertCallRecordParams{ID: "r7", StartedAt: at(2 * time.Hour), DurationMs: 1000, ClientID: "c1", ServerID: "s1", Kind: "tool", Name: "echo", Outcome: "ok"},
	)
	for _, tc := range []struct {
		query string
		want  summaryResult
	}{
		{"window=1h", summaryResult{Window: "1h", Items: []CallSummaryItem{
			{Calls: 6, Errors: 2, P95Ms: 100, Clients: 3},
		}}},
		{"window=1h&groupBy=server", summaryResult{Window: "1h", Items: []CallSummaryItem{
			{ServerID: "s1", Calls: 4, Errors: 1, P95Ms: 40, Clients: 2},
			{ServerID: "", Calls: 1, Errors: 1, P95Ms: 5, Clients: 1},
			{ServerID: "s2", Calls: 1, Errors: 0, P95Ms: 100, Clients: 1},
		}}},
		{"window=1h&groupBy=client", summaryResult{Window: "1h", Items: []CallSummaryItem{
			{ClientID: "c1", Calls: 3, Errors: 1, P95Ms: 100, Clients: 1},
			{ClientID: "c2", Calls: 2, Errors: 0, P95Ms: 40, Clients: 1},
			{ClientID: "c3", Calls: 1, Errors: 1, P95Ms: 5, Clients: 1},
		}}},
		{"window=1h&groupBy=name", summaryResult{Window: "1h", Items: []CallSummaryItem{
			{ServerID: "s1", Kind: "tool", Name: "echo", Calls: 3, Errors: 1, P95Ms: 30, Clients: 2},
			{ServerID: "", Kind: "tool", Name: "ghost", Calls: 1, Errors: 1, P95Ms: 5, Clients: 1},
			{ServerID: "s1", Kind: "tool", Name: "other", Calls: 1, Errors: 0, P95Ms: 40, Clients: 1},
			{ServerID: "s2", Kind: "prompt", Name: "greet", Calls: 1, Errors: 0, P95Ms: 100, Clients: 1},
		}}},
		{"window=24h", summaryResult{Window: "24h", Items: []CallSummaryItem{
			{Calls: 7, Errors: 2, P95Ms: 1000, Clients: 3},
		}}},
		{"window=1h&kind=prompt", summaryResult{Window: "1h", Items: []CallSummaryItem{
			{Calls: 1, Errors: 0, P95Ms: 100, Clients: 1},
		}}},
		{"window=1h&serverId=s2&groupBy=client", summaryResult{Window: "1h", Items: []CallSummaryItem{
			{ClientID: "c1", Calls: 1, Errors: 0, P95Ms: 100, Clients: 1},
		}}},
		{"window=1h&clientId=nobody", summaryResult{Window: "1h", Items: []CallSummaryItem{
			{Calls: 0, Errors: 0, P95Ms: 0, Clients: 0},
		}}},
		{"window=1h&clientId=nobody&groupBy=server", summaryResult{Window: "1h", Items: []CallSummaryItem{}}},
	} {
		if got := e.summary(t, cookie, tc.query); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("summary %s = %+v, want %+v", tc.query, got, tc.want)
		}
	}
}

func TestCallSummary_CustomRangeAndNameFilter(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// at returns the start time of a call that began the given time ago.
	at := func(ago time.Duration) int64 { return time.Now().Add(-ago).UnixMilli() }
	e.insertCalls(
		// c1 is 3 h old: outside the 1 h window, inside the custom range.
		db.InsertCallRecordParams{ID: "c1", StartedAt: at(3 * time.Hour), DurationMs: 10, ClientID: "a", ServerID: "s", Kind: "tool", Name: "echo", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "c2", StartedAt: at(3 * time.Hour), DurationMs: 20, ClientID: "a", ServerID: "s", Kind: "tool", Name: "other", Outcome: "ok"},
		// c3 is 5 min old: after the custom range ends.
		db.InsertCallRecordParams{ID: "c3", StartedAt: at(5 * time.Minute), DurationMs: 30, ClientID: "a", ServerID: "s", Kind: "tool", Name: "echo", Outcome: "ok"},
	)
	// from and to bracket the 4 h to 2 h range in RFC 3339.
	from := url.QueryEscape(time.Now().Add(-4 * time.Hour).UTC().Format(time.RFC3339))
	to := url.QueryEscape(time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339))
	for _, tc := range []struct {
		query string
		want  summaryResult
	}{
		{"window=1h&from=" + from + "&to=" + to, summaryResult{Window: "custom", Items: []CallSummaryItem{{Calls: 2, P95Ms: 20, Clients: 1}}}},
		{"from=" + from + "&to=" + to + "&name=echo", summaryResult{Window: "custom", Items: []CallSummaryItem{{Calls: 1, P95Ms: 10, Clients: 1}}}},
		// Without to, the range ends now.
		{"from=" + from + "&name=echo", summaryResult{Window: "custom", Items: []CallSummaryItem{{Calls: 2, P95Ms: 30, Clients: 1}}}},
	} {
		if got := e.summary(t, cookie, tc.query); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("summary %s = %+v, want %+v", tc.query, got, tc.want)
		}
	}
}

func TestActivity_SubjectFilter(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// raw opens the harness database for literal activity rows.
	raw, err := sql.Open("sqlite", "file:"+e.dbPath())
	if err != nil {
		t.Fatalf("open database = %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	// ev holds one literal activity row: id, time, subject.
	for _, ev := range []struct {
		id      string
		ts      int64
		subject string
	}{
		{"e1", sec(10), "s1"}, {"e2", sec(20), "s2"}, {"e3", sec(30), "s1"},
	} {
		if _, err := raw.Exec(`INSERT INTO activity_events (id, ts, actor, type, subject_type, subject_id) VALUES (?, ?, 'system', 'server.ready', 'server', ?)`, ev.id, ev.ts, ev.subject); err != nil {
			t.Fatalf("insert activity %s = %v", ev.id, err)
		}
	}
	r := e.do(http.MethodGet, "/api/v1/activity?subjectId=s1", nil, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("GET /activity?subjectId=s1 = %d: %s", r.status, r.body)
	}
	if got := callIDs(t, r.body); !reflect.DeepEqual(got, []string{"e3", "e1"}) {
		t.Errorf("subjectId s1 = %v, want [e3 e1]", got)
	}
}

func TestAudit_ReachesLiveDelta(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	deltas, cancel := e.tel.Subscribe()
	defer cancel()
	r := e.do(http.MethodPost, "/api/v1/profiles", map[string]any{"name": "P", "rules": []any{}}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("POST /profiles = %d: %s", r.status, r.body)
	}
	// created holds the ID of the new profile.
	var created struct {
		ID string `json:"id"`
	}
	r.decode(t, &created)
	e.deltaTick <- time.Now()
	select {
	case d := <-deltas:
		// storedIDs holds the stored profile event IDs, read through the API.
		storedIDs := callIDs(t, e.do(http.MethodGet, "/api/v1/activity?type=profile.created", nil, cookie).body)
		if len(storedIDs) != 1 {
			t.Fatalf("stored profile events = %v, want one", storedIDs)
		}
		stored := storedIDs[0]
		// item holds the streamed profile event, if any.
		for _, item := range d.Activity {
			if item.Type == "profile.created" {
				if item.Actor != "admin" || item.SubjectType != "profile" || item.SubjectID != created.ID || item.ID != stored {
					t.Fatalf("streamed event = %+v, want admin profile %s with stored ID %s", item, created.ID, stored)
				}
				return
			}
		}
		t.Fatalf("delta activity = %+v, want a profile.created item", d.Activity)
	case <-time.After(5 * time.Second):
		t.Fatal("no delta after the admin action")
	}
}
