// Contract: the gateway reports every identified downstream request to the
// seen hook with the client label, era, protocol version, and the remote
// address host of the connection, brackets each forwarded upstream
// call with in-flight +1 and -1, and counts open legacy sessions per client.
// Defect: a request that is not a finished call (initialize, tools/list)
// leaves a new client invisible, an in-flight count that never returns to
// zero shows a phantom busy edge, a missing address or protocol version
// leaves the client page empty for them, a legacy client shown with the
// version it asked for instead of the negotiated one shows a wrong version
// (and a wrong era), and a leaked session entry shows a dead
// client as connected. No stronger test covers it: the telemetry tests feed
// these hooks by hand and never see the real SDK request types.
package gateway

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// flightEvent is one in-flight hook call.
type flightEvent struct {
	// clientID is the calling client.
	clientID string
	// serverID is the called server.
	serverID string
	// delta is +1 at call start and -1 at call end.
	delta int
}

// drainSeen returns every Seen event buffered so far. The hook runs before
// the request handler, so no event of a finished request is still pending.
func drainSeen(ch <-chan Seen) []Seen {
	// out holds the drained events.
	var out []Seen
	for {
		select {
		case s := <-ch:
			out = append(out, s)
		default:
			return out
		}
	}
}

// TestGateway_OnSeen checks the label and era of every request of a legacy
// and a modern client, including initialize, notifications, and tools/list.
func TestGateway_OnSeen(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-seen-legacy")
	env.addClient(t, "c2", "default", "token-seen-modern")
	// legacy sends initialize, initialized, and tools/list.
	legacy := dialLegacy(t, env.url, "token-seen-legacy", nil)
	toolNames(t, legacy)
	// got holds the legacy events.
	got := drainSeen(env.seen)
	if len(got) < 3 {
		t.Fatalf("legacy seen events = %d, want at least 3", len(got))
	}
	// s holds one legacy event.
	for i, s := range got {
		if want := (Seen{ClientID: "c1", AgentName: "test-client", AgentVersion: "1.0", Era: EraLegacy, SourceIP: "127.0.0.1", ProtocolVersion: "2025-11-25"}); s != want {
			t.Fatalf("legacy seen[%d] = %+v, want %+v", i, s, want)
		}
	}
	// asking sends initialize with versions the gateway does not negotiate;
	// the SDK answers 2025-11-25 for both.
	for i, asked := range []string{"2099-01-01", "2026-07-28"} {
		token := "token-seen-asked-" + asked
		env.addClient(t, "c-asked-"+asked, "default", token)
		// The go-sdk client never sends such a version, so the request is raw.
		code, h := rawLegacy(t, http.MethodPost, env.url, "Bearer "+token, "",
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+asked+
				`","capabilities":{},"clientInfo":{"name":"test-client","version":"1.0"}}}`)
		if code != http.StatusOK {
			t.Fatalf("initialize(%s) status = %d", asked, code)
		}
		code, _ = rawLegacy(t, http.MethodPost, env.url, "Bearer "+token, h.Get("Mcp-Session-Id"),
			`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		if code != http.StatusOK {
			t.Fatalf("tools/list(%s) status = %d", asked, code)
		}
		// s holds one event of the asking client.
		for j, s := range drainSeen(env.seen) {
			if s.ProtocolVersion != "2025-11-25" || s.Era != EraLegacy {
				t.Fatalf("case %d seen[%d] = %+v, want legacy 2025-11-25", i, j, s)
			}
		}
	}
	// modern sends tools/list with the label in _meta.
	modern := dialModern(t, env.url, "token-seen-modern", nil)
	toolNames(t, modern)
	got = drainSeen(env.seen)
	if len(got) < 1 {
		t.Fatalf("modern seen events = %d, want at least 1", len(got))
	}
	// s holds one modern event.
	for i, s := range got {
		if want := (Seen{ClientID: "c2", AgentName: "test-client", AgentVersion: "1.0", Era: EraModern, SourceIP: "127.0.0.1", ProtocolVersion: "2026-07-28"}); s != want {
			t.Fatalf("modern seen[%d] = %+v, want %+v", i, s, want)
		}
	}
}

// TestGateway_OnInFlight checks that a slow tool call reports +1 while it
// runs and -1 after it ends, for the calling client and the owning server.
func TestGateway_OnInFlight(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-flight")
	modern := dialModern(t, env.url, "token-flight", nil)
	// done receives the end of the slow call.
	done := make(chan error, 1)
	go func() {
		_, err := modern.CallTool(context.Background(), &mcp.CallToolParams{
			Name: "aaa__slow", Arguments: map[string]any{"ms": 50},
		})
		done <- err
	}()
	// start holds the first event, which must be the call start.
	start := waitForOut(t, "in-flight start", env.flight)
	if want := (flightEvent{"c1", "srv-aaa", 1}); start != want {
		t.Fatalf("first in-flight event = %+v, want %+v", start, want)
	}
	if err := waitForOut(t, "slow call", done); err != nil {
		t.Fatalf("CallTool(slow) = %v", err)
	}
	// end holds the second event, which must be the call end.
	end := waitForOut(t, "in-flight end", env.flight)
	if want := (flightEvent{"c1", "srv-aaa", -1}); end != want {
		t.Fatalf("second in-flight event = %+v, want %+v", end, want)
	}
}

// TestGateway_OpenSessions checks that a legacy session counts for its
// client, a modern client counts nothing, and a closed session drops out.
func TestGateway_OpenSessions(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-open-legacy")
	env.addClient(t, "c2", "default", "token-open-modern")
	legacy := dialLegacy(t, env.url, "token-open-legacy", nil)
	dialModern(t, env.url, "token-open-modern", nil)
	if got := env.gw.OpenSessions(); len(got) != 1 || got["c1"] != 1 {
		t.Fatalf("OpenSessions() = %v, want map[c1:1]", got)
	}
	// live holds the server-side sessions for the end event.
	live := liveSessions(env.gw)
	_ = legacy.Close()
	// ss holds one server-side session for its end event.
	for _, ss := range live {
		// waitErr reports the session end.
		if waitErr := ss.Wait(); waitErr != nil {
			t.Logf("session Wait() = %v", waitErr)
		}
	}
	// pruned bounds the watcher delete after the end events above; the spin
	// bridges only goroutine scheduling.
	pruned := time.Now().Add(10 * time.Second)
	for len(env.gw.OpenSessions()) != 0 {
		if time.Now().After(pruned) {
			t.Fatalf("OpenSessions() = %v, want empty", env.gw.OpenSessions())
		}
	}
}
