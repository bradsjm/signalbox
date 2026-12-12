// Contract: more than half the live session's calls failing within a minute
// makes Ready unhealthy independently of probes. Earlier health tests only
// exercised probe failures, so a passing probe could hide every failed call
// and a replacement session could inherit stale failures.
package upstream

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestReadyCallHealth drives responses through the outgoing MCP middleware.
func TestReadyCallHealth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		clock := newFakeClock()
		m := New(nil, nil, nil, nil, nil)
		m.now, m.after, m.runCtx = clock.Now, clock.After, t.Context()
		sess := &mcp.ClientSession{}
		sup := &supervisor{id: "s1", session: sess, readyCtx: t.Context(), status: Status{State: StateReady, Healthy: true}}
		m.sups["s1"] = sup
		check := func(want bool) {
			t.Helper()
			synctest.Wait()
			if got, _ := m.Status("s1"); got.State != StateReady || got.Healthy != want {
				t.Fatalf("state = %s, healthy = %v, want Ready and %v", got.State, got.Healthy, want)
			}
		}
		call := func(session *mcp.ClientSession, method string, result mcp.Result, err error) {
			send := m.clientSpans("s1")(func(context.Context, string, mcp.Request) (mcp.Result, error) {
				return result, err
			})
			_, _ = send(t.Context(), method, &mcp.ClientRequest[mcp.Params]{Session: session})
		}
		call(&mcp.ClientSession{}, "tools/call", nil, io.EOF)
		call(sess, "tools/list", nil, io.EOF)
		call(sess, "tools/call", nil, context.Canceled)
		call(sess, "tools/call", &mcp.CallToolResult{IsError: true}, nil)
		check(true)
		call(sess, "prompts/get", nil, &jsonrpc.Error{Code: -32603})
		check(true) // Exactly 50 percent.
		clock.Advance(10 * time.Second)
		call(sess, "resources/read", nil, context.DeadlineExceeded)
		check(false)
		call(sess, "tools/call", &mcp.CallToolResult{}, nil)
		check(true)
		call(sess, "tools/call", nil, io.EOF)
		check(false)
		m.healthFn = func(context.Context, *mcp.ClientSession, bool) error { return nil }
		m.checkHealth(sess, false)
		check(false)
		clock.Advance(50 * time.Second)
		check(false) // Only the first second expired.
		clock.Advance(10 * time.Second)
		check(true)
		sup.healthFails = 1
		call(sess, "tools/call", &mcp.CallToolResult{}, nil)
		check(false) // Successful traffic cannot repair a failing probe.
		m.checkHealth(sess, false)
		check(true)
		if sup.failures != 0 || sup.healthFails != 0 {
			t.Fatalf("call errors counted as restarts or probe failures: %d, %d", sup.failures, sup.healthFails)
		}
	})
}

// TestCallHealthRestart verifies that a new Ready session starts clean.
func TestCallHealthRestart(t *testing.T) {
	fx := readyFixture(t)
	m := fx.manager
	old, _ := m.Session("s1")
	m.recordCall("s1", old, true)
	m.recordCall("s1", old, true)
	if fx.waitState(t, StateReady).healthy {
		t.Fatal("missing unhealthy event for failed calls")
	}
	m.Restart("s1")
	fx.waitDial(t)
	if !fx.waitState(t, StateReady).healthy {
		t.Fatal("replacement session started unhealthy")
	}
	current, _ := m.Session("s1")
	m.recordCall("s1", old, true)
	m.recordCall("s1", current, false)
	m.recordCall("s1", current, true)
	if got, _ := m.Status("s1"); got.State != StateReady || !got.Healthy {
		t.Fatalf("after restart at 50%% failures: %+v, want Ready and healthy", got)
	}
}
