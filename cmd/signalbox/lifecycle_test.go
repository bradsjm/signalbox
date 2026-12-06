// Contract: the lifecycle writer turns upstream state changes into system
// activity events with the type of the state and the server as subject; it
// writes nothing for transient states, nothing for a repeat of the last
// written type, and nothing for an unknown server.
// Defect: a missing event for Failed, NeedsConfig, or NeedsAuth, an
// unhealthy server reported as ready, or a flapping Starting state that
// repeats the failure event leaves the Activity page wrong or flooded.
// The summary text is product wording and is not asserted.
// No stronger existing test covers this: the manager tests stop at the
// state callback and never see activity events.
package main

import (
	"context"
	"reflect"
	"testing"

	"signalbox/internal/store"
	"signalbox/internal/upstream"
)

func TestLifecycle_WritesOneEventPerDistinctState(t *testing.T) {
	// status is the supervisor status that the fake manager reports.
	status := upstream.Status{ServerID: "s1", Slug: "alpha"}
	// got holds the events written, in order.
	var got []store.ActivityEvent
	lc := newLifecycle(
		func(_ context.Context, ev store.ActivityEvent) error { got = append(got, ev); return nil },
		func(id string) (upstream.Status, bool) { return status, id == "s1" },
	)
	// step applies one notification; the status follows the notified state.
	step := func(id string, state upstream.State, healthy bool, reason string) {
		status.State, status.Healthy, status.Reason = state, healthy, reason
		lc.write(context.Background(), stateChange{serverID: id, state: state, healthy: healthy})
	}
	step("s1", upstream.StateReady, true, "")
	step("s1", upstream.StateReady, true, "")
	step("s1", upstream.StateReady, false, "")
	step("s1", upstream.StateStarting, false, "")
	step("s1", upstream.StateFailed, false, "boom")
	step("s1", upstream.StateStarting, false, "")
	step("s1", upstream.StateFailed, false, "boom")
	step("s1", upstream.StateReady, true, "")
	step("s1", upstream.StateNeedsConfig, false, "")
	step("s1", upstream.StateNeedsAuth, false, "")
	step("s2", upstream.StateReady, true, "")

	// types holds the written event types in order.
	var types []string
	for _, ev := range got {
		types = append(types, ev.Type)
		if ev.Actor != "system" || ev.SubjectType != "server" || ev.SubjectID != "s1" {
			t.Fatalf("event = %+v, want a system event about server s1", ev)
		}
	}
	want := []string{"server.ready", "server.unhealthy", "server.failed", "server.ready", "server.needs_config", "server.needs_auth"}
	if !reflect.DeepEqual(types, want) {
		t.Fatalf("event types = %v, want %v", types, want)
	}
}
