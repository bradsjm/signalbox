// Contract: Manager.Restart tears down the live connection of a Ready
// server (running its cleanup), passes through Stopping and Starting, and
// dials again.
// Defect: a Restart that only wakes the supervisor (like Retry) leaves the
// running connection untouched, so a changed secret value never reaches the
// server.
// No stronger test covers this: the API test only sees the HTTP status, and
// the integration tests cannot observe the cleanup of the old connection.
package upstream

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRestart_ReadyServerDialsAgain(t *testing.T) {
	// fx holds the manager with scripted dials.
	fx := newTestFixture(t)
	// cleaned receives one value for each cleanup of a dialed connection.
	cleaned := make(chan int, 16)
	// n counts dial attempts.
	n := 0
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		n++
		// gen is the dial number that this result's cleanup reports.
		gen := n
		fx.dials <- gen
		return dialResult{
			session: &mcp.ClientSession{}, done: make(chan struct{}),
			cleanup: func(context.Context) { cleaned <- gen },
		}, nil
	}
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() { _ = fx.manager.Stop(context.Background()) }()
	if got := fx.waitDial(t); got != 1 {
		t.Fatalf("first dial = %d, want 1", got)
	}
	fx.waitState(t, StateReady)
	// Restart twice: the second restart proves the supervisor stays restartable.
	for i := 1; i <= 2; i++ {
		fx.manager.Restart("s1")
		fx.waitState(t, StateStopping)
		if got := <-cleaned; got != i {
			t.Fatalf("cleanup after restart %d ran for dial %d, want %d", i, got, i)
		}
		fx.waitState(t, StateStarting)
		if got := fx.waitDial(t); got != i+1 {
			t.Fatalf("dial after restart %d = %d, want %d", i, got, i+1)
		}
		fx.waitState(t, StateReady)
	}
	// st holds the final status.
	st, ok := fx.manager.Status("s1")
	if !ok || st.State != StateReady {
		t.Fatalf("status after restarts = %+v, %v; want Ready", st, ok)
	}
}
