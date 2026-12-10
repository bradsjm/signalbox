// Package telemetry records finished downstream calls into call_records,
// keeps the in-memory live state of TDS section 5.6.3, and prunes old rows.
// It imports store only; the gateway maps its own call event to Call.
//
// Open legacy sessions count toward client presence through the session
// counter option; open modern listen streams do not.
package telemetry

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oklog/ulid/v2"

	"signalbox/internal/store"
	"signalbox/internal/store/db"
)

// Recorder and retention sizing from TDS sections 5.6.2 and 5.6.4.
const (
	// queueCapacity bounds the call queue; a full queue drops new calls.
	queueCapacity = 10000
	// batchSize is the buffered row count that triggers an insert.
	batchSize = 200
	// flushInterval is the longest time a buffered row waits for insert.
	flushInterval = time.Second
	// deltaInterval is the live delta batching window.
	deltaInterval = 250 * time.Millisecond
	// pruneInterval spaces retention runs.
	pruneInterval = time.Hour
	// callRetention is how long call records stay.
	callRetention = 14 * 24 * time.Hour
	// activityRetention is how long activity events stay.
	activityRetention = 90 * 24 * time.Hour
	// flushTimeout bounds one batch insert.
	flushTimeout = 10 * time.Second
)

// Call is one finished downstream tool, prompt, or resource request. It has
// the same fields as gateway.CallEvent.
type Call struct {
	// ID is the call record ID; Record fills it when empty.
	ID string
	// Started is the time the downstream request arrived.
	Started time.Time
	// Duration is the handler wall time.
	Duration time.Duration
	// ClientID is the authenticated downstream client.
	ClientID string
	// AgentName is the downstream clientInfo name.
	AgentName string
	// AgentVersion is the downstream clientInfo version.
	AgentVersion string
	// Era is modern or legacy for the downstream request.
	Era string
	// ServerID is the owning upstream server, empty for denied and unknown.
	ServerID string
	// Kind is tool, prompt, or resource.
	Kind string
	// Name is the exposed tool, prompt, or resource URI.
	Name string
	// Outcome is the call outcome code.
	Outcome string
	// Error is the short error text, empty on success.
	Error string
	// Arguments is the raw JSON request arguments; nil when capture is off.
	Arguments json.RawMessage
	// Result is the raw JSON result or error object; nil when capture is off.
	Result json.RawMessage
	// payload is the capped stored payload text that Record builds before the
	// call enters the queue, so the queue never holds a full upstream result.
	payload string
}

// Tickers holds the time sources of Run; a nil channel gets a real ticker.
type Tickers struct {
	// Flush fires the partial-batch insert, every 1 s.
	Flush <-chan time.Time
	// Delta fires the live delta build, every 250 ms.
	Delta <-chan time.Time
	// Prune fires the retention run, every hour.
	Prune <-chan time.Time
}

// Option configures a Service.
type Option func(*Service)

// WithClock replaces the wall clock used for live state slots and presence.
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.live.now = now }
}

// WithSessionCounter sets the function that returns the open legacy session
// count per client ID; a client with an open session is active.
func WithSessionCounter(fn func() map[string]int) Option {
	return func(s *Service) { s.live.sessions = fn }
}

// WithTickers replaces the real tickers of Run.
func WithTickers(t Tickers) Option {
	return func(s *Service) { s.tickers = t }
}

// Service is the recorder, live state, and retention job.
type Service struct {
	// live is the in-memory live state; its method Snapshot and Subscribe
	// are promoted to Service. ServerState, InFlight, and ForgetServer wrap it, so the
	// metrics see them too.
	*live
	// metrics keeps the Prometheus counters of section 5.6.5.
	metrics *metrics
	// store owns the database pools.
	store *store.Store
	// queue carries calls from Record to the flush loop.
	queue chan Call
	// dropped counts rows lost to a full queue or a failed insert.
	dropped atomic.Uint64
	// tickers holds the injected time sources.
	tickers Tickers
	// closing is closed by Close to stop Run.
	closing chan struct{}
	// closeOnce makes Close idempotent.
	closeOnce sync.Once
	// closed is true after Close; Record then ignores calls.
	closed atomic.Bool
	// started is true once Run began, so Close knows to wait for the flush loop.
	started atomic.Bool
	// runMu orders Run's start against Close: Run starts only before Close
	// began, so a flush loop that starts late cannot take a queued call after
	// Close drained the queue.
	runMu sync.Mutex
	// loopDone is closed after the flush, delta, and prune loops have all exited.
	loopDone chan struct{}
	// flushMu serializes batch inserts and guards buf.
	flushMu sync.Mutex
	// buf holds calls waiting for insert.
	buf []Call
	// afterFlush is called with the row count after each insert; tests set it.
	afterFlush func(rows int)
}

// New creates a service writing to st. Call Run to start the background loops.
func New(st *store.Store, opts ...Option) *Service {
	// s holds the new service with the wall clock.
	s := &Service{
		live:     newLive(time.Now),
		metrics:  newMetrics(),
		store:    st,
		queue:    make(chan Call, queueCapacity),
		closing:  make(chan struct{}),
		loopDone: make(chan struct{}),
	}
	// opt holds one option to apply.
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Record updates the live state and queues the call for insert. It never
// blocks: when the queue is full the row is dropped and counted.
func (s *Service) Record(c Call) {
	if s.closed.Load() {
		return
	}
	if c.ID == "" {
		c.ID = ulid.Make().String()
	}
	// The cap applies here, before the queue, so queued calls stay small.
	c.payload = payloadText(c.Arguments, c.Result)
	c.Arguments, c.Result = nil, nil
	s.live.recordCall(c)
	s.metrics.observeCall(c)
	select {
	case s.queue <- c:
	default:
		s.dropped.Add(1)
	}
}

// Dropped returns the number of rows that were not stored: dropped because
// the queue was full, or lost in a failed insert.
func (s *Service) Dropped() uint64 {
	return s.dropped.Load()
}

// Run runs the flush, delta, and prune loops until ctx ends or Close is called.
func (s *Service) Run(ctx context.Context) {
	s.runMu.Lock()
	if s.closed.Load() {
		// Close already began and drains the queue itself.
		s.runMu.Unlock()
		return
	}
	s.started.Store(true)
	s.runMu.Unlock()
	// t holds the tickers, real ones where none was injected.
	t, stop := s.tickers.withDefaults()
	defer stop()
	// ctx now also ends when Close is called.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-s.closing:
			cancel()
		case <-ctx.Done():
		}
	}()
	// wg waits for the delta and prune loops.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		s.live.runDeltas(ctx.Done(), t.Delta)
	}()
	go func() {
		defer wg.Done()
		s.runPrune(ctx, t.Prune)
	}()
	s.runFlush(ctx, t.Flush)
	wg.Wait()
	close(s.loopDone)
}

// withDefaults fills nil channels with real tickers and returns a stop function.
func (t Tickers) withDefaults() (Tickers, func()) {
	// tickers holds the real tickers created here.
	var tickers []*time.Ticker
	// fill returns ch, or a new real ticker channel when ch is nil.
	fill := func(ch <-chan time.Time, every time.Duration) <-chan time.Time {
		if ch != nil {
			return ch
		}
		// tk holds the new real ticker.
		tk := time.NewTicker(every)
		tickers = append(tickers, tk)
		return tk.C
	}
	// out holds the filled tickers.
	out := Tickers{
		Flush: fill(t.Flush, flushInterval),
		Delta: fill(t.Delta, deltaInterval),
		Prune: fill(t.Prune, pruneInterval),
	}
	return out, func() {
		// tk holds one real ticker to stop.
		for _, tk := range tickers {
			tk.Stop()
		}
	}
}

// runFlush buffers queued calls, inserting every 200 rows and on every tick.
func (s *Service) runFlush(ctx context.Context, tick <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		// c holds one queued call to buffer.
		case c := <-s.queue:
			s.flushMu.Lock()
			s.buf = append(s.buf, c)
			if len(s.buf) >= batchSize {
				s.flushLocked(ctx)
			}
			s.flushMu.Unlock()
		case <-tick:
			s.flushMu.Lock()
			s.drainLocked(ctx)
			s.flushMu.Unlock()
			s.persistClients(ctx)
		}
	}
}

// persistClients writes the last seen data of every flagged client. A failed
// write is logged and skipped: the next request flags the client again.
func (s *Service) persistClients(ctx context.Context) {
	// writeCtx lets the write finish after ctx ends, like the call insert.
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
	defer cancel()
	// cl holds one client to write.
	for _, cl := range s.live.takePersist() {
		// err reports the failed write.
		if err := s.store.UpdateClientSeen(writeCtx, cl.ID, cl.LastSeen, cl.AgentName, cl.AgentVersion, cl.Era, cl.SourceIP, cl.ProtocolVersion); err != nil {
			slog.Warn("telemetry persist client", "client", cl.ID, "error", err)
		}
	}
}

// Load restores the clients with a stored last seen time into the live state,
// so presence and labels survive a restart. Call it before Run.
func (s *Service) Load(ctx context.Context) error {
	// rows holds the stored clients; err reports the query failure.
	rows, err := s.store.ListSeenClients(ctx)
	if err != nil {
		return err
	}
	s.live.restoreClients(rows)
	return nil
}

// RecordActivity stores one activity event and adds it to the next live delta.
func (s *Service) RecordActivity(ctx context.Context, ev store.ActivityEvent) error {
	// id and at hold the stored event identity; err reports the insert failure.
	id, at, err := s.store.InsertActivityEvent(ctx, ev)
	if err != nil {
		return err
	}
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	s.live.pendingActivity = append(s.live.pendingActivity, ActivityItem{
		ID: id, At: at, Actor: ev.Actor, Type: ev.Type,
		SubjectType: ev.SubjectType, SubjectID: ev.SubjectID, Summary: ev.Summary,
	})
	return nil
}

// drainLocked moves every queued call into the buffer, inserting full
// batches on the way, then inserts the rest. The caller holds flushMu.
func (s *Service) drainLocked(ctx context.Context) {
	for {
		select {
		// c holds one queued call to buffer.
		case c := <-s.queue:
			s.buf = append(s.buf, c)
			if len(s.buf) >= batchSize {
				s.flushLocked(ctx)
			}
		default:
			s.flushLocked(ctx)
			return
		}
	}
}

// flushLocked inserts the buffer in one transaction on the write pool and
// empties it. A failed insert is logged and counted as dropped; retrying
// would let one bad batch block all later rows. The caller holds flushMu.
func (s *Service) flushLocked(ctx context.Context) {
	if len(s.buf) == 0 {
		return
	}
	// rows holds the generated insert parameters.
	rows := make([]db.InsertCallRecordParams, len(s.buf))
	// c holds one buffered call.
	for i, c := range s.buf {
		rows[i] = db.InsertCallRecordParams{
			ID: c.ID, StartedAt: c.Started.UnixMilli(),
			DurationMs: c.Duration.Milliseconds(), ClientID: c.ClientID,
			AgentName: c.AgentName, AgentVersion: c.AgentVersion, Era: c.Era,
			ServerID: c.ServerID, Kind: c.Kind, Name: c.Name,
			Outcome: c.Outcome, Error: c.Error, Payload: c.payload,
		}
	}
	// n is the batch size for the hook and the drop count.
	n := len(s.buf)
	s.buf = s.buf[:0]
	// insertCtx lets the insert finish after ctx ends, so shutdown keeps the batch.
	insertCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
	defer cancel()
	// err reports the batch insert failure.
	if err := s.store.InsertCallRecords(insertCtx, rows); err != nil {
		slog.Warn("telemetry insert call records", "rows", n, "error", err)
		s.dropped.Add(uint64(n))
	}
	if s.afterFlush != nil {
		s.afterFlush(n)
	}
}

// payloadPartCap is the largest stored size in bytes of the arguments or of the result.
const payloadPartCap = 65536

// payloadText builds the stored payload JSON text of one call:
// {"arguments":..,"result":..,"truncated":..}. A part above payloadPartCap
// bytes becomes a JSON string of its first payloadPartCap bytes and sets
// truncated. It returns an empty string when both parts are empty.
func payloadText(arguments, result json.RawMessage) string {
	if len(arguments) == 0 && len(result) == 0 {
		return ""
	}
	// truncated becomes true when a part was cut.
	truncated := false
	// capPart returns the part as stored: raw when it fits, a cut JSON string
	// otherwise, and null when the part is empty.
	capPart := func(part json.RawMessage) json.RawMessage {
		if len(part) == 0 {
			return json.RawMessage("null")
		}
		if len(part) <= payloadPartCap {
			return part
		}
		truncated = true
		// cut holds the first bytes of the part as a valid JSON string; the
		// encoder replaces a split UTF-8 sequence at the cut.
		cut, _ := json.Marshal(string(part[:payloadPartCap]))
		return cut
	}
	// out holds the encoded payload; encoding raw JSON parts cannot fail.
	out, _ := json.Marshal(struct {
		Arguments json.RawMessage `json:"arguments"`
		Result    json.RawMessage `json:"result"`
		Truncated bool            `json:"truncated"`
	}{capPart(arguments), capPart(result), truncated})
	return string(out)
}

// Close stops Run and inserts every call still queued or buffered. Call it
// after the gateway stops and before the store closes.
func (s *Service) Close(ctx context.Context) error {
	s.runMu.Lock()
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		close(s.closing)
	})
	// running is true when the flush loop started before Close and must be awaited.
	running := s.started.Load()
	s.runMu.Unlock()
	if running {
		select {
		case <-s.loopDone:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	s.drainLocked(ctx)
	s.persistClients(ctx)
	return nil
}

// runPrune runs Prune on every tick until ctx ends.
func (s *Service) runPrune(ctx context.Context, tick <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			// err reports the retention run failure for the log.
			if err := s.Prune(ctx, s.live.now()); err != nil {
				slog.Warn("telemetry prune", "error", err)
			}
		}
	}
}

// Prune deletes call records older than 14 days and activity events older
// than 90 days, measured from now.
func (s *Service) Prune(ctx context.Context, now time.Time) error {
	// calls is the number of deleted call records.
	calls, err := s.store.PruneCallRecords(ctx, now.Add(-callRetention))
	if err != nil {
		return err
	}
	// events is the number of deleted activity events.
	events, err := s.store.PruneActivityEvents(ctx, now.Add(-activityRetention))
	if err != nil {
		return err
	}
	if calls > 0 || events > 0 {
		slog.Debug("telemetry pruned", "call_records", calls, "activity_events", events)
	}
	return nil
}
