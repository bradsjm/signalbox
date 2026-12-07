// Contract: Probe reports the container log tail of a connection that
// dialed but then failed in discover or list, and an empty tail when that
// container printed nothing.
// Defect: Probe copied stderr only from the dial failure path, so a server
// that crashed after the handshake reported an empty tail, and stderr of a
// discarded legacy attempt could stand in for the live container's logs.
// No stronger test covers this: no other test makes discover or list fail
// after a successful dial.
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/docker"
)

// newProbeServer serves one declared tool through a middleware that runs
// onMethod for every request and returns its result when it is non-nil.
func newProbeServer(t *testing.T, stateless bool, onMethod func(ctx context.Context, method string) (handled bool, err error)) *httptest.Server {
	t.Helper()
	srv := mcp.NewServer(&mcp.Implementation{Name: "probe-target", Version: "1"}, &mcp.ServerOptions{
		SupportedProtocolVersions: []string{"2025-11-25", "2025-06-18", "2026-07-28"},
	})
	srv.AddTool(&mcp.Tool{Name: "decl", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if handled, err := onMethod(ctx, method); handled {
				return nil, err
			}
			return next(ctx, method, req)
		}
	})
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: stateless}))
	t.Cleanup(ts.Close)
	return ts
}

// probeDial returns a dial function that connects to ts and reports ring as
// the container logs; legacy selects an initialize handshake.
func probeDial(ts *httptest.Server, legacy bool, ring *docker.LogRing, cleaned *atomic.Bool, pre func(*probeRun)) func(context.Context, serverRow, *supervisor) (dialResult, error) {
	return func(ctx context.Context, row serverRow, _ *supervisor) (dialResult, error) {
		if pre != nil {
			pre(row.probe)
		}
		var opts *mcp.ClientSessionOptions
		era, version := EraModern, "2026-07-28"
		if legacy {
			opts = &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"}
			era, version = EraLegacy, "2025-11-25"
		}
		sess, err := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil).
			Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, opts)
		if err != nil {
			return dialResult{}, err
		}
		return dialResult{
			session: sess, era: era, protocolVersion: version, serverInfo: "{}", logs: ring,
			cleanup: func(context.Context) { cleaned.Store(true); _ = sess.Close() },
		}, nil
	}
}

// probeFailure runs Probe and returns its *ProbeError.
func probeFailure(t *testing.T, ctx context.Context, m *Manager) *ProbeError {
	t.Helper()
	_, err := m.Probe(ctx, "probe", ServerSpec{}, 5*time.Second, ProbeHooks{})
	var pe *ProbeError
	if !errors.As(err, &pe) {
		t.Fatalf("Probe() error = %v, want *ProbeError", err)
	}
	return pe
}

func TestProbeIncludesContainerLogsAfterDial(t *testing.T) {
	t.Run("list failure includes logs", func(t *testing.T) {
		ring := docker.NewLogRing()
		ring.Push("boot ok")
		ts := newProbeServer(t, false, func(_ context.Context, method string) (bool, error) {
			if method != "tools/list" {
				return false, nil
			}
			ring.Push("fatal: missing token")
			return true, errors.New("list exploded")
		})
		var cleaned atomic.Bool
		m := &Manager{dialFn: probeDial(ts, true, ring, &cleaned, nil)}
		pe := probeFailure(t, context.Background(), m)
		if pe.Step != "list" || pe.StderrTail != "boot ok\nfatal: missing token" {
			t.Fatalf("ProbeError = step %q tail %q, want list and both log lines", pe.Step, pe.StderrTail)
		}
		if !cleaned.Load() {
			t.Fatal("cleanup did not run")
		}
	})
	t.Run("discover failure includes logs", func(t *testing.T) {
		ring := docker.NewLogRing()
		ts := newProbeServer(t, false, func(context.Context, string) (bool, error) { return false, nil })
		var cleaned atomic.Bool
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// The container crashes and the probe context ends right after the
		// dial, so the discover step fails with the crash only in the log ring.
		dial := probeDial(ts, true, ring, &cleaned, nil)
		m := &Manager{dialFn: func(c context.Context, row serverRow, sup *supervisor) (dialResult, error) {
			res, err := dial(c, row, sup)
			ring.Push("discover crash")
			cancel()
			return res, err
		}}
		pe := probeFailure(t, ctx, m)
		if pe.Step != "discover" || pe.StderrTail != "discover crash" {
			t.Fatalf("ProbeError = step %q tail %q, want discover and the crash line", pe.Step, pe.StderrTail)
		}
		if !cleaned.Load() {
			t.Fatal("cleanup did not run")
		}
	})
	t.Run("empty live logs clear stale dial stderr", func(t *testing.T) {
		ts := newProbeServer(t, false, func(_ context.Context, method string) (bool, error) {
			return method == "tools/list", errors.New("list exploded")
		})
		var cleaned atomic.Bool
		stale := func(run *probeRun) { run.setTail([]string{"old legacy stderr"}) }
		m := &Manager{dialFn: probeDial(ts, true, docker.NewLogRing(), &cleaned, stale)}
		pe := probeFailure(t, context.Background(), m)
		if pe.Step != "list" || pe.StderrTail != "" {
			t.Fatalf("ProbeError = step %q tail %q, want list and an empty tail", pe.Step, pe.StderrTail)
		}
	})
}
