// Contract: GET /api/v1/calls, /calls/{id}, /calls/stats, and /activity
// filter by each documented field, page newest first with an opaque cursor
// so every row appears exactly once across pages (also rows that share a
// timestamp across a page boundary), and bucket statistics with exact
// counts, error counts, and p95. GET /docker reports mode none without a
// runtime and prune-orphans answers 409. The OpenAPI document registers the
// SSE payload types as components. Lists report hasPayload without the payload;
// GET /calls/{id} returns the stored payload with exact numbers; the name filter
// and a custom summary range select exact rows.
// Defect (payload): a list that returns payloads (large responses), a get that
// omits them or rounds large integers, a name filter that is ignored, or a
// custom range that falls back to the window.
// Defect: a filter that is ignored or applied to the wrong column, a cursor
// on the timestamp alone (skips or repeats tied rows), an error rule that
// counts cancelled calls, or a missing component breaks the Activity page,
// the charts, and the generated web client.
// No stronger existing test covers this: store tests never run the SQL
// through the HTTP layer, and no test reads the OpenAPI components.
package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"signalbox/internal/store/db"
)

// callIDs returns the record IDs of a call page body, in order.
func callIDs(t *testing.T, body []byte) []string {
	t.Helper()
	// page holds the decoded page.
	var page struct {
		Items      []struct{ ID string } `json:"items"`
		NextCursor string                `json:"nextCursor"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatalf("decode page %q = %v", body, err)
	}
	// ids holds the IDs in page order; never nil, so empty compares equal.
	ids := []string{}
	for _, it := range page.Items {
		ids = append(ids, it.ID)
	}
	return ids
}

// nextCursor returns the continuation cursor of a page body.
func nextCursor(t *testing.T, body []byte) string {
	t.Helper()
	// page holds the decoded cursor.
	var page struct {
		NextCursor string `json:"nextCursor"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatalf("decode page %q = %v", body, err)
	}
	return page.NextCursor
}

// insertCalls stores literal call rows.
func (e *env) insertCalls(rows ...db.InsertCallRecordParams) {
	e.t.Helper()
	if err := e.st.InsertCallRecords(e.ctx, rows); err != nil {
		e.t.Fatalf("InsertCallRecords() = %v", err)
	}
}

// sec returns Unix milliseconds of one second after the fixed epoch 1700000000.
func sec(n int64) int64 { return (1700000000 + n) * 1000 }

func TestCalls_FiltersEachField(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.insertCalls(
		db.InsertCallRecordParams{ID: "r1", StartedAt: sec(10), ClientID: "cA", ServerID: "sA", Kind: "tool", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "r2", StartedAt: sec(20), ClientID: "cB", ServerID: "sA", Kind: "prompt", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "r3", StartedAt: sec(30), ClientID: "cA", ServerID: "sB", Kind: "tool", Outcome: "timeout"},
		db.InsertCallRecordParams{ID: "r4", StartedAt: sec(40), ClientID: "cB", ServerID: "sB", Kind: "resource", Outcome: "denied"},
	)
	// from and to bracket seconds 20 to 30 in RFC 3339 UTC.
	from := time.UnixMilli(sec(20)).UTC().Format(time.RFC3339)
	to := time.UnixMilli(sec(30)).UTC().Format(time.RFC3339)
	// cases holds each query with the exact record IDs, newest first.
	cases := []struct {
		query string
		want  []string
	}{
		{"", []string{"r4", "r3", "r2", "r1"}},
		{"clientId=cA", []string{"r3", "r1"}},
		{"serverId=sB", []string{"r4", "r3"}},
		{"outcome=timeout", []string{"r3"}},
		{"kind=prompt", []string{"r2"}},
		{"from=" + url.QueryEscape(from), []string{"r4", "r3", "r2"}},
		{"to=" + url.QueryEscape(to), []string{"r3", "r2", "r1"}},
		{"clientId=cB&kind=resource&from=" + url.QueryEscape(from) + "&to=" + url.QueryEscape(to), []string{}},
		{"clientId=cB&from=" + url.QueryEscape(from) + "&to=" + url.QueryEscape(to), []string{"r2"}},
	}
	// c holds one query case.
	for _, c := range cases {
		r := e.do(http.MethodGet, "/api/v1/calls?"+c.query, nil, cookie)
		if r.status != http.StatusOK {
			t.Fatalf("GET /calls?%s = %d: %s", c.query, r.status, r.body)
		}
		if got := callIDs(t, r.body); !reflect.DeepEqual(got, c.want) {
			t.Errorf("GET /calls?%s = %v, want %v", c.query, got, c.want)
		}
	}
	// one holds the single record fetch.
	var one struct {
		ID, Outcome, ServerID string
	}
	r := e.do(http.MethodGet, "/api/v1/calls/r3", nil, cookie)
	r.decode(t, &one)
	if r.status != http.StatusOK || one.ID != "r3" || one.Outcome != "timeout" || one.ServerID != "sB" {
		t.Fatalf("GET /calls/r3 = %d %+v, want r3 timeout sB", r.status, one)
	}
	if r := e.do(http.MethodGet, "/api/v1/calls/none", nil, cookie); r.status != http.StatusNotFound {
		t.Fatalf("GET /calls/none = %d, want 404", r.status)
	}
	if r := e.do(http.MethodGet, "/api/v1/calls?cursor=%21%21", nil, cookie); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("GET /calls with a garbage cursor = %d, want 422", r.status)
	}
}

// TestCalls_OutcomeErrorKeepsErrorOutcomes protects the "Any error" filter:
// outcome=error must return every outcome that counts as an error and nothing
// else, and a single code must still match exactly.
func TestCalls_OutcomeErrorKeepsErrorOutcomes(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.insertCalls(
		db.InsertCallRecordParams{ID: "r1", StartedAt: sec(10), Kind: "tool", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "r2", StartedAt: sec(20), Kind: "tool", Outcome: "cancelled"},
		db.InsertCallRecordParams{ID: "r3", StartedAt: sec(30), Kind: "tool", Outcome: "input_required"},
		db.InsertCallRecordParams{ID: "r4", StartedAt: sec(40), Kind: "tool", Outcome: "tool_error"},
		db.InsertCallRecordParams{ID: "r5", StartedAt: sec(50), Kind: "tool", Outcome: "timeout"},
		db.InsertCallRecordParams{ID: "r6", StartedAt: sec(60), Kind: "tool", Outcome: "protocol_error"},
		db.InsertCallRecordParams{ID: "r7", StartedAt: sec(70), Kind: "tool", Outcome: "denied"},
	)
	// cases holds each outcome value with the exact record IDs, newest first.
	cases := []struct {
		outcome string
		want    []string
	}{
		{"error", []string{"r7", "r6", "r5", "r4"}},
		{"", []string{"r7", "r6", "r5", "r4", "r3", "r2", "r1"}},
		{"tool_error", []string{"r4"}},
		{"cancelled", []string{"r2"}},
	}
	// c holds one case.
	for _, c := range cases {
		r := e.do(http.MethodGet, "/api/v1/calls?outcome="+c.outcome, nil, cookie)
		if r.status != http.StatusOK {
			t.Fatalf("GET /calls?outcome=%s = %d: %s", c.outcome, r.status, r.body)
		}
		if got := callIDs(t, r.body); !reflect.DeepEqual(got, c.want) {
			t.Errorf("GET /calls?outcome=%s = %v, want %v", c.outcome, got, c.want)
		}
	}
}

func TestCalls_PayloadOnGetOnlyAndNameFilter(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.insertCalls(
		db.InsertCallRecordParams{ID: "p1", StartedAt: sec(10), Kind: "tool", Name: "s__echo", Outcome: "ok",
			Payload: `{"arguments":{"id":12345678901234567890},"result":{"ok":true},"truncated":true}`},
		db.InsertCallRecordParams{ID: "p2", StartedAt: sec(20), Kind: "tool", Name: "s__other", Outcome: "ok"},
	)
	// list holds the decoded list items with the fields under test.
	var list struct {
		Items []map[string]any `json:"items"`
	}
	r := e.do(http.MethodGet, "/api/v1/calls?name=s__echo", nil, cookie)
	r.decode(t, &list)
	if len(list.Items) != 1 || list.Items[0]["id"] != "p1" || list.Items[0]["hasPayload"] != true {
		t.Fatalf("GET /calls?name=s__echo = %s, want only p1 with hasPayload true", r.body)
	}
	if _, has := list.Items[0]["payload"]; has {
		t.Errorf("list item carries a payload: %s", r.body)
	}
	// get1 and get2 hold the single-record fetches.
	get1 := e.do(http.MethodGet, "/api/v1/calls/p1", nil, cookie)
	if want := `"payload":{"arguments":{"id":12345678901234567890},"result":{"ok":true},"truncated":true}`; !strings.Contains(string(get1.body), want) ||
		!strings.Contains(string(get1.body), `"hasPayload":true`) {
		t.Errorf("GET /calls/p1 = %s, want %s and hasPayload true", get1.body, want)
	}
	get2 := e.do(http.MethodGet, "/api/v1/calls/p2", nil, cookie)
	if strings.Contains(string(get2.body), "payload\":{") || !strings.Contains(string(get2.body), `"hasPayload":false`) {
		t.Errorf("GET /calls/p2 = %s, want hasPayload false and no payload object", get2.body)
	}
}

func TestCalls_CursorPagingReturnsEveryRowOnce(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// r2 and r3 share a timestamp and straddle the first page boundary.
	e.insertCalls(
		db.InsertCallRecordParams{ID: "r1", StartedAt: sec(10)},
		db.InsertCallRecordParams{ID: "r2", StartedAt: sec(20)},
		db.InsertCallRecordParams{ID: "r3", StartedAt: sec(20)},
		db.InsertCallRecordParams{ID: "r4", StartedAt: sec(30)},
		db.InsertCallRecordParams{ID: "r5", StartedAt: sec(5)},
	)
	// pages holds the IDs of each fetched page.
	var pages [][]string
	// cursor continues after the previous page.
	cursor := ""
	for range 10 {
		r := e.do(http.MethodGet, "/api/v1/calls?limit=2&cursor="+url.QueryEscape(cursor), nil, cookie)
		if r.status != http.StatusOK {
			t.Fatalf("GET /calls page = %d: %s", r.status, r.body)
		}
		pages = append(pages, callIDs(t, r.body))
		if cursor = nextCursor(t, r.body); cursor == "" {
			break
		}
	}
	if want := [][]string{{"r4", "r3"}, {"r2", "r1"}, {"r5"}}; !reflect.DeepEqual(pages, want) {
		t.Fatalf("pages = %v, want %v", pages, want)
	}
}

func TestCallStats_BucketsCountErrorsAndP95(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// bucket is one stats bucket.
	type bucket struct {
		Start  time.Time `json:"start"`
		Calls  int       `json:"calls"`
		Errors int       `json:"errors"`
		P95Ms  float64   `json:"p95Ms"`
	}
	// stats fetches the statistics of one query.
	stats := func(query string) (int, []bucket) {
		r := e.do(http.MethodGet, "/api/v1/calls/stats?"+query, nil, cookie)
		if r.status != http.StatusOK {
			t.Fatalf("GET /calls/stats?%s = %d: %s", query, r.status, r.body)
		}
		// out holds the decoded statistics.
		var out struct {
			BucketSeconds int      `json:"bucketSeconds"`
			Buckets       []bucket `json:"buckets"`
		}
		r.decode(t, &out)
		return out.BucketSeconds, out.Buckets
	}
	// windows holds the literal bucket length of each window.
	for window, seconds := range map[string]int{"1h": 60, "24h": 1440, "7d": 10080} {
		if got, buckets := stats("window=" + window); got != seconds || len(buckets) != 60 {
			t.Fatalf("window %s = %d s x %d buckets, want %d s x 60", window, got, len(buckets), seconds)
		}
	}
	// _, empty holds the grid before any call exists; bucket 10 starts at base.
	_, empty := stats("window=1h")
	base, next := empty[10].Start.UnixMilli(), empty[11].Start.UnixMilli()
	// rows holds 20 calls of 1..20 ms in bucket 10 (3 errors, 1 cancelled),
	// one slow call of another server in bucket 10, and one timeout in bucket 11.
	var rows []db.InsertCallRecordParams
	for i := int64(1); i <= 20; i++ {
		// outcome is ok except for three tool errors and one cancelled call.
		outcome := "ok"
		switch i {
		case 1, 2, 3:
			outcome = "tool_error"
		case 4:
			outcome = "cancelled"
		}
		rows = append(rows, db.InsertCallRecordParams{ID: "a" + string(rune('a'+i)), StartedAt: base + i, DurationMs: i, ServerID: "s1", ClientID: "c1", Outcome: outcome})
	}
	rows = append(rows,
		db.InsertCallRecordParams{ID: "b1", StartedAt: base + 100, DurationMs: 100, ServerID: "s2", ClientID: "c1", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "b2", StartedAt: next + 1, DurationMs: 7, ServerID: "s1", ClientID: "c1", Outcome: "timeout"},
	)
	e.insertCalls(rows...)

	// find returns the bucket that starts at the given millisecond.
	find := func(buckets []bucket, startMs int64) bucket {
		for _, b := range buckets {
			if b.Start.UnixMilli() == startMs {
				return b
			}
		}
		t.Fatalf("no bucket starts at %d", startMs)
		return bucket{}
	}
	// all holds the unfiltered buckets.
	_, all := stats("window=1h")
	// Nearest-rank p95 of 21 durations is the 20th: 20; of the 20 server s1 durations the 19th: 19.
	if got, want := find(all, base), (bucket{Start: time.UnixMilli(base).UTC(), Calls: 21, Errors: 3, P95Ms: 20}); !reflect.DeepEqual(got, want) {
		t.Errorf("bucket 10 = %+v, want %+v", got, want)
	}
	if got := find(all, next); got.Calls != 1 || got.Errors != 1 || got.P95Ms != 7 {
		t.Errorf("bucket 11 = %+v, want 1 call, 1 error, p95 7", got)
	}
	// total counts the calls of the buckets outside 10 and 11.
	total := 0
	for _, b := range all {
		total += b.Calls
	}
	if total != 22 {
		t.Errorf("calls over all buckets = %d, want 22", total)
	}
	_, onlyS1 := stats("window=1h&serverId=s1")
	if got := find(onlyS1, base); got.Calls != 20 || got.P95Ms != 19 {
		t.Errorf("bucket 10 for s1 = %+v, want 20 calls, p95 19", got)
	}
	_, otherClient := stats("window=1h&clientId=nobody")
	if got := find(otherClient, base); got.Calls != 0 {
		t.Errorf("bucket 10 for another client = %+v, want 0 calls", got)
	}
}

func TestActivity_FiltersAndPages(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// raw opens the harness database for literal activity rows.
	raw, err := sql.Open("sqlite", "file:"+e.dbPath())
	if err != nil {
		t.Fatalf("open database = %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	// ev holds one literal activity row: id, time, actor, type.
	for _, ev := range []struct {
		id    string
		ts    int64
		actor string
		typ   string
	}{
		{"e1", sec(10), "admin", "server.created"},
		{"e2", sec(20), "admin", "client.created"},
		{"e3", sec(20), "system", "server.failed"},
		{"e4", sec(30), "admin", "server.updated"},
		{"e5", sec(5), "system", "docker.pruned"},
		{"e6", sec(1), "client", "profile.updated"},
	} {
		if _, err := raw.Exec(`INSERT INTO activity_events (id, ts, actor, type) VALUES (?, ?, ?, ?)`, ev.id, ev.ts, ev.actor, ev.typ); err != nil {
			t.Fatalf("insert activity %s = %v", ev.id, err)
		}
	}
	// ids fetches one query and returns its event IDs and next cursor.
	ids := func(query string) ([]string, string) {
		r := e.do(http.MethodGet, "/api/v1/activity?"+query, nil, cookie)
		if r.status != http.StatusOK {
			t.Fatalf("GET /activity?%s = %d: %s", query, r.status, r.body)
		}
		return callIDs(t, r.body), nextCursor(t, r.body)
	}
	// The Configuration filter of the UI keeps the changes of the admin and of clients.
	if got, _ := ids("actor=admin,client"); !reflect.DeepEqual(got, []string{"e4", "e2", "e1", "e6"}) {
		t.Errorf("actor admin,client = %v, want [e4 e2 e1 e6]", got)
	}
	if r := e.do(http.MethodGet, "/api/v1/activity?actor=admin,root", nil, cookie); r.status != http.StatusUnprocessableEntity {
		t.Errorf("unknown actor in the list status = %d, want 422", r.status)
	}
	if got, _ := ids("type=server."); !reflect.DeepEqual(got, []string{"e4", "e3", "e1"}) {
		t.Errorf("type prefix server. = %v, want [e4 e3 e1]", got)
	}
	if got, _ := ids("actor=system"); !reflect.DeepEqual(got, []string{"e3", "e5"}) {
		t.Errorf("actor system = %v, want [e3 e5]", got)
	}
	if got, _ := ids("actor=admin&type=server.&to=" + url.QueryEscape(time.UnixMilli(sec(20)).UTC().Format(time.RFC3339))); !reflect.DeepEqual(got, []string{"e1"}) {
		t.Errorf("actor admin, type server., to 20s = %v, want [e1]", got)
	}
	// Paging over the tied timestamp of e2 and e3 at the page boundary.
	// pages holds the IDs of each page.
	var pages [][]string
	// cursor continues after the previous page.
	cursor := ""
	for range 10 {
		page, next := ids("limit=2&cursor=" + url.QueryEscape(cursor))
		pages = append(pages, page)
		if cursor = next; cursor == "" {
			break
		}
	}
	if want := [][]string{{"e4", "e3"}, {"e2", "e1"}, {"e5", "e6"}}; !reflect.DeepEqual(pages, want) {
		t.Fatalf("activity pages = %v, want %v", pages, want)
	}
}

func TestDocker_ModeNoneReportsDisconnectedAndPruneConflicts(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	r := e.do(http.MethodGet, "/api/v1/docker", nil, cookie)
	// st holds the decoded status.
	var st struct {
		Mode      string `json:"mode"`
		Connected bool   `json:"connected"`
	}
	r.decode(t, &st)
	if r.status != http.StatusOK || st.Mode != "none" || st.Connected {
		t.Fatalf("GET /docker = %d %+v, want mode none, disconnected", r.status, st)
	}
	if r := e.do(http.MethodPost, "/api/v1/docker/prune-orphans", nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("POST prune-orphans = %d, want 409", r.status)
	}
	if r := e.do(http.MethodGet, "/api/v1/docker", nil, ""); r.status != http.StatusUnauthorized {
		t.Fatalf("GET /docker without cookie = %d, want 401", r.status)
	}
}

func TestOpenAPI_RegistersStreamPayloadComponents(t *testing.T) {
	raw, err := OpenAPIJSON()
	if err != nil {
		t.Fatalf("OpenAPIJSON() = %v", err)
	}
	// doc holds the component names of the document.
	var doc struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode document = %v", err)
	}
	// name holds one required component.
	for _, name := range []string{
		"LiveSnapshot", "LiveDelta", "LogLine", "TestStepEvent", "TestPullProgressEvent",
		"TestResultEvent", "TestErrorEvent", "TestStreamEvent",
	} {
		if _, ok := doc.Components.Schemas[name]; !ok {
			t.Errorf("components.schemas lacks %s", name)
		}
	}
}

func TestOpenAPI_TestStreamItemsMapEventNamesToPayloads(t *testing.T) {
	raw, err := OpenAPIJSON()
	if err != nil {
		t.Fatalf("OpenAPIJSON() = %v", err)
	}
	// ref is a JSON schema reference.
	type ref struct {
		Ref string `json:"$ref"`
	}
	// doc holds the parts of the document under test.
	var doc struct {
		Paths map[string]struct {
			Post struct {
				Responses map[string]struct {
					Content map[string]struct {
						Schema struct {
							Items ref `json:"items"`
						} `json:"schema"`
					} `json:"content"`
				} `json:"responses"`
			} `json:"post"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				OneOf []struct {
					Properties struct {
						Event struct {
							Const string `json:"const"`
						} `json:"event"`
						Data ref `json:"data"`
					} `json:"properties"`
				} `json:"oneOf"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode document = %v", err)
	}
	if got := doc.Paths["/servers/test"].Post.Responses["200"].Content["text/event-stream"].Schema.Items.Ref; got != "#/components/schemas/TestStreamEvent" {
		t.Fatalf("/servers/test items = %q, want a reference to TestStreamEvent", got)
	}
	// got maps each event name to its data reference.
	got := map[string]string{}
	// member holds one oneOf member of the component.
	for _, member := range doc.Components.Schemas["TestStreamEvent"].OneOf {
		got[member.Properties.Event.Const] = member.Properties.Data.Ref
	}
	// want holds the literal event name to payload mapping of the wire format.
	want := map[string]string{
		"step":          "#/components/schemas/TestStepEvent",
		"pull_progress": "#/components/schemas/TestPullProgressEvent",
		"result":        "#/components/schemas/TestResultEvent",
		"error":         "#/components/schemas/TestErrorEvent",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TestStreamEvent members = %v, want %v", got, want)
	}
}
