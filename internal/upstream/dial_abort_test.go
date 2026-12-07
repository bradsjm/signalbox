// Contract: a dial aborted by a supervisor wake is torn down even when it
// succeeds after the supervisor stopped waiting for it.
// Defect: dialWatch gave up after 10 s and nobody read the dial result, so a
// late success leaked its session and container.
// No stronger test covers this: other tests abort a dial that returns within
// the wait, or never abort one.
package upstream

import (
	"context"
	"testing"
	"time"
)

// TestAbortedDialTornDownAfterWaitExpires aborts a dial, lets the 10 s wait
// expire on the fake clock, then lets the dial succeed.
func TestAbortedDialTornDownAfterWaitExpires(t *testing.T) {
	// fx holds the manager with the fake clock.
	fx := newTestFixture(t)
	// runCtx bounds manager-owned contexts.
	runCtx, stopManager := context.WithCancel(context.Background())
	defer stopManager()
	fx.manager.runCtx = runCtx
	// started signals that the dial is running; release lets it succeed.
	started, release := make(chan struct{}), make(chan struct{})
	// cleaned signals that the late result was torn down.
	cleaned := make(chan struct{})
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		close(started)
		<-release
		return dialResult{cleanup: func(context.Context) { close(cleaned) }}, nil
	}
	// sup holds a supervisor with a wake channel.
	sup := &supervisor{wake: make(chan struct{}, 1)}
	// returned carries the dialWatch abort flag.
	returned := make(chan bool, 1)
	go func() {
		_, _, aborted := fx.manager.dialWatch(runCtx, serverRow{id: "s1"}, sup)
		returned <- aborted
	}()
	<-started
	sup.wake <- struct{}{}
	// The abort arms the 10 s wait; advancing the clock expires it.
	<-fx.clock.signals
	fx.clock.Advance(10 * time.Second)
	if aborted := <-returned; !aborted {
		t.Fatalf("dialWatch aborted = false, want true")
	}
	close(release)
	select {
	case <-cleaned:
	case <-time.After(5 * time.Second):
		t.Fatalf("late dial success was not torn down")
	}
}
