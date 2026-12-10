// Call record and activity queries of the admin API: filtered lists with
// keyset cursor paging, one call record, and bucketed call statistics.
package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/store/db"
	"signalbox/internal/telemetry"
)

const (
	// defaultPageSize is the page size of a list request without a limit.
	defaultPageSize = 50
	// maxPageSize is the largest page size of a list request.
	maxPageSize = 200
	// statBuckets is the number of buckets of a statistics response.
	statBuckets = 60
)

// CallRecord is one finished downstream tool, prompt, or resource request.
type CallRecord struct {
	// ID is the record ID.
	ID string `json:"id"`
	// StartedAt is the time the request arrived.
	StartedAt time.Time `json:"startedAt"`
	// DurationMs is the handler wall time in milliseconds.
	DurationMs int64 `json:"durationMs"`
	// ClientID is the calling client.
	ClientID string `json:"clientId"`
	// AgentName is the downstream clientInfo name.
	AgentName string `json:"agentName"`
	// AgentVersion is the downstream clientInfo version.
	AgentVersion string `json:"agentVersion"`
	// Era is modern or legacy.
	Era string `json:"era"`
	// ServerID is the owning server, empty for denied and unknown calls.
	ServerID string `json:"serverId"`
	// Kind is tool, prompt, or resource.
	Kind string `json:"kind"`
	// Name is the exposed tool, prompt, or resource URI.
	Name string `json:"name"`
	// Outcome is the call outcome code.
	Outcome string `json:"outcome"`
	// Error is the short error text.
	Error string `json:"error"`
	// HasPayload is true when the gateway stored the arguments and result of this call;
	// get-call returns them.
	HasPayload bool `json:"hasPayload"`
}

// CallPayload is the captured arguments and result of one call.
type CallPayload struct {
	// Arguments holds the request arguments; null when the call had none to capture.
	Arguments any `json:"arguments"`
	// Result holds the result, or {"error":{code,message,data}} for a JSON-RPC error; null when the upstream did not answer.
	Result any `json:"result"`
	// Truncated is true when the gateway cut the arguments or the result at 64 KiB.
	Truncated bool `json:"truncated"`
}

// CallDetail is one call record with its captured payload.
type CallDetail struct {
	CallRecord
	// Payload holds the captured arguments and result; absent when the call has none.
	Payload *CallPayload `json:"payload,omitempty"`
}

// CallPage is one page of call records, newest first.
type CallPage struct {
	// Items holds the records of the page.
	Items []CallRecord `json:"items"`
	// NextCursor continues after the page; absent on the last page.
	NextCursor string `json:"nextCursor,omitempty"`
}

// ListCallsInput holds the call filters and the page position.
type ListCallsInput struct {
	// ClientID keeps the calls of one client.
	ClientID string `query:"clientId"`
	// ServerID keeps the calls of one server.
	ServerID string `query:"serverId"`
	// Outcome keeps the calls with one outcome code, or with any error outcome for error.
	Outcome string `query:"outcome" doc:"One outcome code, or error for every outcome that counts as an error (not ok, cancelled, or input_required)."`
	// Kind keeps tool, prompt, or resource calls.
	Kind string `query:"kind"`
	// Name keeps the calls with this exact exposed tool, prompt, or resource name.
	Name string `query:"name"`
	// From keeps calls that started at or after this time (RFC 3339).
	From time.Time `query:"from"`
	// To keeps calls that started at or before this time (RFC 3339).
	To time.Time `query:"to"`
	// Cursor continues after the NextCursor of the previous page.
	Cursor string `query:"cursor"`
	// Limit is the page size.
	Limit int `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

// CallPageOutput wraps one page of call records.
type CallPageOutput struct {
	// Body holds the page.
	Body CallPage
}

// CallOutput wraps one call record with its payload.
type CallOutput struct {
	// Body holds the record.
	Body CallDetail
}

// StatsBucket is the call statistics of one time slice.
type StatsBucket struct {
	// Start is the start of the slice.
	Start time.Time `json:"start"`
	// Calls counts the calls that started in the slice.
	Calls int `json:"calls"`
	// Errors counts the calls with an error outcome.
	Errors int `json:"errors"`
	// P95Ms is the 95th percentile of the call durations in milliseconds.
	P95Ms float64 `json:"p95Ms"`
}

// CallStats is the bucketed call statistics of one window.
type CallStats struct {
	// Window is 1h, 24h, or 7d.
	Window string `json:"window"`
	// BucketSeconds is the length of each bucket.
	BucketSeconds int `json:"bucketSeconds"`
	// Buckets holds 60 buckets, oldest first; the last one is still open.
	Buckets []StatsBucket `json:"buckets"`
}

// CallStatsInput selects the window and the filters of the statistics.
type CallStatsInput struct {
	// Window is the time span: 1h, 24h, or 7d.
	Window string `query:"window" enum:"1h,24h,7d" default:"1h"`
	// ServerID keeps the calls of one server.
	ServerID string `query:"serverId"`
	// ClientID keeps the calls of one client.
	ClientID string `query:"clientId"`
}

// CallStatsOutput wraps the statistics.
type CallStatsOutput struct {
	// Body holds the statistics.
	Body CallStats
}

// CallSummaryItem is the call totals of one group of a summary.
type CallSummaryItem struct {
	// ServerID is the group server, empty when the grouping has no server key.
	ServerID string `json:"serverId"`
	// ClientID is the group client, empty when the grouping has no client key.
	ClientID string `json:"clientId"`
	// Kind is the group call kind, empty when the grouping has no name key.
	Kind string `json:"kind"`
	// Name is the group tool, prompt, or resource name, empty when the grouping has no name key.
	Name string `json:"name"`
	// Calls counts the calls of the group.
	Calls int `json:"calls"`
	// Errors counts the calls with an error outcome.
	Errors int `json:"errors"`
	// P95Ms is the 95th percentile of the call durations in milliseconds.
	P95Ms float64 `json:"p95Ms"`
	// Clients counts the distinct clients of the group.
	Clients int `json:"clients"`
}

// CallSummaryResult is the call totals of one window, grouped.
type CallSummaryResult struct {
	// Window is 1h, 24h, 7d, or custom when the request set from.
	Window string `json:"window"`
	// Items holds the groups, most calls first.
	Items []CallSummaryItem `json:"items"`
}

// CallSummaryInput selects the window, the grouping, and the filters of the summary.
type CallSummaryInput struct {
	// Window is the time span: 1h, 24h, or 7d. From replaces it.
	Window string `query:"window" enum:"1h,24h,7d" default:"1h"`
	// From starts a custom range (RFC 3339) that replaces Window.
	From time.Time `query:"from"`
	// To ends the custom range (RFC 3339); it defaults to now and is used only with From.
	To time.Time `query:"to"`
	// GroupBy is none, server, client, or name (server, kind, and name).
	GroupBy string `query:"groupBy" enum:"none,server,client,name" default:"none"`
	// ServerID keeps the calls of one server.
	ServerID string `query:"serverId"`
	// ClientID keeps the calls of one client.
	ClientID string `query:"clientId"`
	// Kind keeps tool, prompt, or resource calls.
	Kind string `query:"kind" enum:"tool,prompt,resource"`
	// Name keeps the calls with this exact exposed tool, prompt, or resource name.
	Name string `query:"name"`
}

// CallSummaryOutput wraps the summary.
type CallSummaryOutput struct {
	// Body holds the summary.
	Body CallSummaryResult
}

// ActivityEvent is one admin or system event.
type ActivityEvent struct {
	// ID is the event ID.
	ID string `json:"id"`
	// At is the event time.
	At time.Time `json:"at"`
	// Actor is admin, system, or client.
	Actor string `json:"actor"`
	// Type is the dotted event type, for example server.created.
	Type string `json:"type"`
	// SubjectType names the kind of the subject.
	SubjectType string `json:"subjectType"`
	// SubjectID is the ID of the subject row.
	SubjectID string `json:"subjectId"`
	// Summary is a short sentence without secret values.
	Summary string `json:"summary"`
}

// ActivityPage is one page of activity events, newest first.
type ActivityPage struct {
	// Items holds the events of the page.
	Items []ActivityEvent `json:"items"`
	// NextCursor continues after the page; absent on the last page.
	NextCursor string `json:"nextCursor,omitempty"`
}

// ListActivityInput holds the activity filters and the page position.
type ListActivityInput struct {
	// Type keeps the events whose type starts with this prefix.
	Type string `query:"type"`
	// Actor keeps the events of one actor or of a comma-separated list of actors.
	Actor string `query:"actor" pattern:"^((admin|system|client)(,(admin|system|client))*)?$" doc:"One actor (admin, system, client) or a comma-separated list, for example admin,client."`
	// SubjectID keeps the events of one subject row.
	SubjectID string `query:"subjectId"`
	// From keeps events at or after this time (RFC 3339).
	From time.Time `query:"from"`
	// To keeps events at or before this time (RFC 3339).
	To time.Time `query:"to"`
	// Cursor continues after the NextCursor of the previous page.
	Cursor string `query:"cursor"`
	// Limit is the page size.
	Limit int `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

// ActivityPageOutput wraps one page of activity events.
type ActivityPageOutput struct {
	// Body holds the page.
	Body ActivityPage
}

// registerCalls registers the /calls and /activity operations.
func (s *service) registerCalls(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-calls", Method: http.MethodGet, Path: "/calls",
		Summary: "List call records, newest first", Tags: []string{"calls"}, Security: authed,
	}, s.listCalls)
	huma.Register(api, huma.Operation{
		OperationID: "get-call-stats", Method: http.MethodGet, Path: "/calls/stats",
		Summary: "Call counts, errors, and p95 duration per time bucket", Tags: []string{"calls"}, Security: authed,
	}, s.callStats)
	huma.Register(api, huma.Operation{
		OperationID: "get-call-summary", Method: http.MethodGet, Path: "/calls/summary",
		Summary: "Call totals of a window, grouped by server, client, or name", Tags: []string{"calls"}, Security: authed,
	}, s.callSummary)
	huma.Register(api, huma.Operation{
		OperationID: "get-call", Method: http.MethodGet, Path: "/calls/{id}",
		Summary: "Get one call record", Tags: []string{"calls"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.getCall)
	huma.Register(api, huma.Operation{
		OperationID: "list-activity", Method: http.MethodGet, Path: "/activity",
		Summary: "List system events, newest first", Tags: []string{"activity"}, Security: authed,
	}, s.listActivity)
}

// encodeCursor packs the sort key of the last returned row into an opaque token.
func encodeCursor(ms int64, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(ms, 10) + ":" + id))
}

// decodeCursor unpacks a cursor. An empty cursor returns -1, which disables
// the cursor condition of the queries.
func decodeCursor(cursor string) (int64, string, error) {
	if cursor == "" {
		return -1, "", nil
	}
	// raw holds the decoded token text; err reports a malformed encoding.
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", err
	}
	// msText and id hold the two parts of the token; ok is false without a separator.
	msText, id, ok := strings.Cut(string(raw), ":")
	if !ok {
		return 0, "", fmt.Errorf("cursor has no separator")
	}
	// ms holds the sort time of the last row; err reports a non-numeric time.
	ms, err := strconv.ParseInt(msText, 10, 64)
	if err != nil || ms < 0 {
		return 0, "", fmt.Errorf("cursor has a bad time")
	}
	return ms, id, nil
}

// rangeMs converts optional from and to times to inclusive Unix milliseconds.
func rangeMs(from, to time.Time) (int64, int64) {
	// fromMs and toMs hold the open-ended defaults.
	fromMs, toMs := int64(0), int64(math.MaxInt64)
	if !from.IsZero() {
		fromMs = from.UnixMilli()
	}
	if !to.IsZero() {
		toMs = to.UnixMilli()
	}
	return fromMs, toMs
}

// callOf converts a listed call row to the response type.
func callOf(row db.ListCallRecordsRow) CallRecord {
	return CallRecord{
		ID: row.ID, StartedAt: unixTime(row.StartedAt), DurationMs: row.DurationMs,
		ClientID: row.ClientID, AgentName: row.AgentName, AgentVersion: row.AgentVersion, Era: row.Era,
		ServerID: row.ServerID, Kind: row.Kind, Name: row.Name, Outcome: row.Outcome, Error: row.Error,
		HasPayload: row.HasPayload,
	}
}

// payloadOf decodes the stored payload text of one call. It returns nil for
// an empty or unreadable text. Numbers keep their exact digits.
func payloadOf(text string) *CallPayload {
	if text == "" {
		return nil
	}
	// dec reads the stored JSON; UseNumber keeps large integers exact.
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	// out holds the decoded payload; err reports damaged text.
	var out CallPayload
	if err := dec.Decode(&out); err != nil {
		return nil
	}
	return &out
}

// listCalls returns one page of call records under the filters.
func (s *service) listCalls(ctx context.Context, in *ListCallsInput) (*CallPageOutput, error) {
	// afterStarted and afterID hold the cursor position; err reports an invalid cursor.
	afterStarted, afterID, err := decodeCursor(in.Cursor)
	if err != nil {
		return nil, fieldError("query.cursor", "invalid cursor")
	}
	// fromMs and toMs hold the time range.
	fromMs, toMs := rangeMs(in.From, in.To)
	// rows holds one row more than the page, to detect a next page; err reports the query failure.
	rows, err := s.Store.ListCallRecords(ctx, db.ListCallRecordsParams{
		ClientID: in.ClientID, ServerID: in.ServerID, Outcome: in.Outcome, Kind: in.Kind, Name: in.Name,
		FromMs: fromMs, ToMs: toMs, AfterStarted: afterStarted, AfterID: afterID, RowLimit: int64(in.Limit) + 1,
	})
	if err != nil {
		return nil, err
	}
	// page holds the response with an empty array instead of null.
	page := CallPage{Items: []CallRecord{}}
	if len(rows) > in.Limit {
		rows = rows[:in.Limit]
		page.NextCursor = encodeCursor(rows[len(rows)-1].StartedAt, rows[len(rows)-1].ID)
	}
	// row holds one stored call.
	for _, row := range rows {
		page.Items = append(page.Items, callOf(row))
	}
	return &CallPageOutput{Body: page}, nil
}

// getCall returns one call record.
func (s *service) getCall(ctx context.Context, in *IDInput) (*CallOutput, error) {
	// row holds the stored call; err is sql.ErrNoRows for an unknown ID.
	row, err := s.Store.GetCallRecord(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "call")
	}
	// payload holds the captured arguments and result, nil without capture.
	payload := payloadOf(row.Payload)
	return &CallOutput{Body: CallDetail{
		CallRecord: callOf(db.ListCallRecordsRow{
			ID: row.ID, StartedAt: row.StartedAt, DurationMs: row.DurationMs, ClientID: row.ClientID,
			AgentName: row.AgentName, AgentVersion: row.AgentVersion, Era: row.Era, ServerID: row.ServerID,
			Kind: row.Kind, Name: row.Name, Outcome: row.Outcome, Error: row.Error, HasPayload: payload != nil,
		}),
		Payload: payload,
	}}, nil
}

// callStats buckets the calls of a window into 60 slices. Bucket starts are
// multiples of the bucket length, so the grid does not move between requests
// inside one bucket.
func (s *service) callStats(ctx context.Context, in *CallStatsInput) (*CallStatsOutput, error) {
	// window holds the time span of the statistics.
	window := map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour}[in.Window]
	// width is the length of one bucket.
	width := window / statBuckets
	// end is the end of the open last bucket.
	end := (time.Now().UnixMilli()/width.Milliseconds() + 1) * width.Milliseconds()
	// start is the start of the first bucket.
	start := end - window.Milliseconds()
	// rows holds the start, duration, and outcome of every call in the window; err reports the query failure.
	rows, err := s.Store.ListCallStatRows(ctx, db.ListCallStatRowsParams{
		FromMs: start, ToMs: end, ClientID: in.ClientID, ServerID: in.ServerID,
	})
	if err != nil {
		return nil, err
	}
	// out holds the response with every bucket present.
	out := CallStats{Window: in.Window, BucketSeconds: int(width / time.Second), Buckets: make([]StatsBucket, statBuckets)}
	// durations holds the call durations of each bucket.
	durations := make([][]int64, statBuckets)
	// i indexes one bucket for its start time.
	for i := range out.Buckets {
		out.Buckets[i].Start = unixTime(start + int64(i)*width.Milliseconds())
	}
	// row holds one call of the window.
	for _, row := range rows {
		// idx is the bucket of the call.
		idx := int((row.StartedAt - start) / width.Milliseconds())
		out.Buckets[idx].Calls++
		if telemetry.IsErrorOutcome(row.Outcome) {
			out.Buckets[idx].Errors++
		}
		durations[idx] = append(durations[idx], row.DurationMs)
	}
	// ds holds the durations of one bucket for its percentile.
	for i, ds := range durations {
		if len(ds) == 0 {
			continue
		}
		out.Buckets[i].P95Ms = p95Ms(ds)
	}
	return &CallStatsOutput{Body: out}, nil
}

// p95Ms returns the nearest-rank 95th percentile of the non-empty durations
// ds in milliseconds. It sorts ds in place.
func p95Ms(ds []int64) float64 {
	sort.Slice(ds, func(a, b int) bool { return ds[a] < ds[b] })
	// rank is the one-based nearest rank: ceil(0.95 * n).
	rank := (len(ds)*95 + 99) / 100
	return float64(ds[rank-1])
}

// summaryGroup accumulates the calls of one summary group.
type summaryGroup struct {
	// item holds the key fields and, after the scan, the totals.
	item CallSummaryItem
	// durations holds the call durations for the percentile.
	durations []int64
	// clients holds the distinct client IDs.
	clients map[string]struct{}
}

// callSummary totals the calls of a window per group. Groups are computed in
// Go from the stored rows, because the p95 needs every duration.
func (s *service) callSummary(ctx context.Context, in *CallSummaryInput) (*CallSummaryOutput, error) {
	// window holds the time span of the summary.
	window := map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour}[in.Window]
	// now is the end of the window.
	now := time.Now()
	// fromMs and toMs bound the summary; a custom range replaces the window.
	fromMs, toMs := now.Add(-window).UnixMilli(), now.UnixMilli()
	// windowName is echoed in the response.
	windowName := in.Window
	if !in.From.IsZero() {
		fromMs = in.From.UnixMilli()
		if !in.To.IsZero() {
			toMs = in.To.UnixMilli()
		}
		windowName = "custom"
	}
	// rows holds the filtered calls of the range; err reports the query failure.
	rows, err := s.Store.ListCallSummaryRows(ctx, db.ListCallSummaryRowsParams{
		FromMs: fromMs, ToMs: toMs,
		ClientID: in.ClientID, ServerID: in.ServerID, Kind: in.Kind, Name: in.Name,
	})
	if err != nil {
		return nil, err
	}
	// groups maps each group key to its accumulator.
	groups := map[CallSummaryItem]*summaryGroup{}
	// row holds one call of the window.
	for _, row := range rows {
		// key holds the group key; fields outside the grouping stay empty.
		var key CallSummaryItem
		switch in.GroupBy {
		case "server":
			key.ServerID = row.ServerID
		case "client":
			key.ClientID = row.ClientID
		case "name":
			key.ServerID, key.Kind, key.Name = row.ServerID, row.Kind, row.Name
		}
		// g holds the accumulator of the group, created on first call.
		g := groups[key]
		if g == nil {
			g = &summaryGroup{item: key, clients: map[string]struct{}{}}
			groups[key] = g
		}
		g.item.Calls++
		if telemetry.IsErrorOutcome(row.Outcome) {
			g.item.Errors++
		}
		g.durations = append(g.durations, row.DurationMs)
		g.clients[row.ClientID] = struct{}{}
	}
	if in.GroupBy == "none" && len(groups) == 0 {
		groups[CallSummaryItem{}] = &summaryGroup{}
	}
	// out holds the response with an empty array instead of null.
	out := CallSummaryResult{Window: windowName, Items: []CallSummaryItem{}}
	// g holds one finished group.
	for _, g := range groups {
		if len(g.durations) > 0 {
			g.item.P95Ms = p95Ms(g.durations)
		}
		g.item.Clients = len(g.clients)
		out.Items = append(out.Items, g.item)
	}
	sort.Slice(out.Items, func(i, j int) bool {
		// a and b hold the two items to compare.
		a, b := out.Items[i], out.Items[j]
		if a.Calls != b.Calls {
			return a.Calls > b.Calls
		}
		if a.ServerID != b.ServerID {
			return a.ServerID < b.ServerID
		}
		if a.ClientID != b.ClientID {
			return a.ClientID < b.ClientID
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	return &CallSummaryOutput{Body: out}, nil
}

// listActivity returns one page of activity events under the filters.
func (s *service) listActivity(ctx context.Context, in *ListActivityInput) (*ActivityPageOutput, error) {
	// afterTs and afterID hold the cursor position; err reports an invalid cursor.
	afterTs, afterID, err := decodeCursor(in.Cursor)
	if err != nil {
		return nil, fieldError("query.cursor", "invalid cursor")
	}
	// fromMs and toMs hold the time range.
	fromMs, toMs := rangeMs(in.From, in.To)
	// rows holds one row more than the page, to detect a next page; err reports the query failure.
	rows, err := s.Store.ListActivityEvents(ctx, db.ListActivityEventsParams{
		TypePrefix: in.Type, Actor: in.Actor, SubjectID: in.SubjectID, FromMs: fromMs, ToMs: toMs,
		AfterTs: afterTs, AfterID: afterID, RowLimit: int64(in.Limit) + 1,
	})
	if err != nil {
		return nil, err
	}
	// page holds the response with an empty array instead of null.
	page := ActivityPage{Items: []ActivityEvent{}}
	if len(rows) > in.Limit {
		rows = rows[:in.Limit]
		page.NextCursor = encodeCursor(rows[len(rows)-1].Ts, rows[len(rows)-1].ID)
	}
	// row holds one stored event.
	for _, row := range rows {
		page.Items = append(page.Items, ActivityEvent{
			ID: row.ID, At: unixTime(row.Ts), Actor: row.Actor, Type: row.Type,
			SubjectType: row.SubjectType, SubjectID: row.SubjectID, Summary: row.Summary,
		})
	}
	return &ActivityPageOutput{Body: page}, nil
}
