// Server lifecycle events: upstream state changes become system activity
// events, so the Activity page shows when a server turned ready, unhealthy,
// failed, or needs setup.
package main

import (
	"context"
	"log/slog"
	"sync"

	"signalbox/internal/store"
	"signalbox/internal/upstream"
)

// lifecycleQueue is the number of state changes that wait for the writer;
// a full queue drops new changes, so the supervisor dispatcher never blocks.
const lifecycleQueue = 256

// stateChange is one upstream state notification.
type stateChange struct {
	// serverID is the server row ID.
	serverID string
	// state is the new supervisor state.
	state upstream.State
	// healthy is the health flag, meaningful in the Ready state.
	healthy bool
}

// lifecycle writes one system activity event per distinct lifecycle state of
// each server.
type lifecycle struct {
	// record stores one activity event and streams it.
	record func(ctx context.Context, ev store.ActivityEvent) error
	// status returns the supervisor status of one server.
	status func(serverID string) (upstream.Status, bool)
	// changes carries state notifications from the supervisor to the writer.
	changes chan stateChange
	// mu guards last.
	mu sync.Mutex
	// last maps server IDs to the type of the last event written.
	last map[string]string
}

// newLifecycle creates a writer; Run starts it.
func newLifecycle(record func(context.Context, store.ActivityEvent) error, status func(string) (upstream.Status, bool)) *lifecycle {
	return &lifecycle{
		record: record, status: status,
		changes: make(chan stateChange, lifecycleQueue), last: map[string]string{},
	}
}

// Notify queues one state change. It never blocks, because the upstream
// dispatcher calls it and the writer calls back into the manager.
func (l *lifecycle) Notify(serverID string, state upstream.State, healthy bool) {
	select {
	case l.changes <- stateChange{serverID, state, healthy}:
	default:
		slog.Warn("lifecycle queue full; state change not recorded", "server", serverID, "state", string(state))
	}
}

// Run writes the queued changes in order until done closes.
func (l *lifecycle) Run(ctx context.Context, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		// c holds one queued state change.
		case c := <-l.changes:
			l.write(ctx, c)
		}
	}
}

// eventOf maps one state to its event type and summary; ok is false for
// states that write nothing. reason is used only for Failed.
func eventOf(slug string, c stateChange, reason string) (typ, summary string, ok bool) {
	switch {
	case c.state == upstream.StateReady && c.healthy:
		return "server.ready", "Server " + slug + " is ready", true
	case c.state == upstream.StateReady:
		return "server.unhealthy", "Server " + slug + " is unhealthy", true
	case c.state == upstream.StateFailed:
		return "server.failed", "Server " + slug + " failed: " + reason, true
	case c.state == upstream.StateNeedsConfig:
		return "server.needs_config", "Server " + slug + " needs configuration", true
	case c.state == upstream.StateNeedsAuth:
		return "server.needs_auth", "Server " + slug + " needs authorization", true
	}
	return "", "", false
}

// write stores the event of one state change unless it repeats the last
// event type of the server.
func (l *lifecycle) write(ctx context.Context, c stateChange) {
	// st holds the current status for the slug and the failure reason.
	st, ok := l.status(c.serverID)
	if !ok {
		return
	}
	// reason is the failure reason, valid only while the server still has the notified state.
	reason := ""
	if st.State == c.state {
		reason = st.Reason
	}
	// typ and summary describe the event; ok is false for states without one.
	typ, summary, ok := eventOf(st.Slug, c, reason)
	if !ok {
		return
	}
	l.mu.Lock()
	// repeat is true when the last event of the server had the same type.
	repeat := l.last[c.serverID] == typ
	l.mu.Unlock()
	if repeat {
		return
	}
	// err reports the failed write; the state change itself already happened,
	// and the type stays unrecorded so the next notification retries it.
	if err := l.record(ctx, store.ActivityEvent{
		Actor: "system", Type: typ, SubjectType: "server", SubjectID: c.serverID, Summary: summary,
	}); err != nil {
		slog.Warn("write lifecycle event", "server", c.serverID, "type", typ, "error", err)
		return
	}
	l.mu.Lock()
	l.last[c.serverID] = typ
	l.mu.Unlock()
}
