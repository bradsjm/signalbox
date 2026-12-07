// Contract: the upstream handshakes pick the right protocol era and never
// pin a server to the wrong one. (1) A container HTTP attempt whose
// server/discover request got no HTTP response (port not open yet) fails and
// is retried; the SDK's legacy initialize fallback is accepted only after an
// HTTP answer. (2) Legacy HTTP+SSE connects with initialize first, so a
// server that rejects server/discover with HTTP 400 still connects.
// (3) A stdio container restarts for a modern-first retry only when the server
// answered the legacy handshake with a rejection, never after a timeout or a
// closed stream.
// Defects: (1) a modern server stayed in the legacy era when its port opened
// between the two POSTs; (2) every SSE-only server that rejects discover
// failed to connect; (3) a crashed or hung stdio server started a second
// container and doubled the handshake timeout.
// No stronger test covers this: the integration tests need Docker and only
// see servers that are up before the first request.
package upstream

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// failFirstTransport fails the first request with a transport error, as a
// closed port does, and forwards later ones.
type failFirstTransport struct {
	// used is set once the first request failed.
	used atomic.Bool
}

// RoundTrip fails the first request and sends the rest.
func (f *failFirstTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if f.used.CompareAndSwap(false, true) {
		return nil, errors.New("connection refused")
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestConnectDiscoverRejectsLegacyFallbackAfterTransportError(t *testing.T) {
	// serve starts a stateless Streamable HTTP server that supports the given versions.
	serve := func(versions ...string) *httptest.Server {
		srv := mcp.NewServer(&mcp.Implementation{Name: "target", Version: "1"}, &mcp.ServerOptions{SupportedProtocolVersions: versions})
		ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true}))
		t.Cleanup(ts.Close)
		return ts
	}
	// m builds the upstream clients; the dial needs no other manager state.
	m := &Manager{}
	// ctx bounds the attempts.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("modern server stays modern", func(t *testing.T) {
		ts := serve("2025-11-25", "2026-07-28")
		// The first discover POST fails before any HTTP response.
		if sess, err := m.connectDiscover(ctx, "s1", ts.URL, &failFirstTransport{}); err == nil {
			_ = sess.Close()
			t.Fatalf("connectDiscover() accepted a legacy fallback session after a transport error")
		}
		// The retry reaches the server and negotiates the modern era.
		sess, err := m.connectDiscover(ctx, "s1", ts.URL, http.DefaultTransport)
		if err != nil {
			t.Fatalf("connectDiscover() retry = %v", err)
		}
		defer func() { _ = sess.Close() }()
		if init := sess.InitializeResult(); init == nil || init.ProtocolVersion != "2026-07-28" {
			t.Fatalf("retry InitializeResult() = %+v, want protocol 2026-07-28", init)
		}
	})
	t.Run("legacy server answering discover connects legacy", func(t *testing.T) {
		ts := serve("2025-11-25")
		sess, err := m.connectDiscover(ctx, "s1", ts.URL, http.DefaultTransport)
		if err != nil {
			t.Fatalf("connectDiscover() = %v", err)
		}
		defer func() { _ = sess.Close() }()
		if init := sess.InitializeResult(); init == nil || init.ProtocolVersion != "2025-11-25" {
			t.Fatalf("InitializeResult() = %+v, want protocol 2025-11-25", init)
		}
	})
}

func TestDialRemoteSSEConnectsWhenServerRejectsDiscover(t *testing.T) {
	// sse serves legacy HTTP+SSE.
	sse := mcp.NewSSEHandler(func(*http.Request) *mcp.Server {
		return mcp.NewServer(&mcp.Implementation{Name: "sse-target", Version: "1"}, nil)
	}, nil)
	// ts rejects server/discover with HTTP 400 and serves everything else.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			if bytes.Contains(body, []byte(`"server/discover"`)) {
				http.Error(w, "unsupported", http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		sse.ServeHTTP(w, r)
	}))
	defer ts.Close()
	for _, mode := range []string{TransportSSE, TransportAuto} {
		t.Run(mode, func(t *testing.T) {
			// m holds a manager for the dial constructor.
			m := &Manager{}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			row := serverRow{id: "s1", slug: "remote", spec: ServerSpec{
				Kind:   KindRemote,
				Remote: &RemoteSource{URL: ts.URL, Transport: mode, Auth: RemoteAuth{Type: AuthTypeNone}},
			}}
			res, err := m.dialRemote(ctx, row, nil)
			if err != nil {
				t.Fatalf("dialRemote() = %v", err)
			}
			defer res.cleanup(ctx)
			if res.era != EraLegacy {
				t.Fatalf("era = %q, want %q", res.era, EraLegacy)
			}
		})
	}
}

// legacyHandshake runs one legacy-first Connect over pipes against a scripted
// peer and returns the handshake error. The peer reads the initialize request
// and runs reply with the request ID and the peer's write side.
func legacyHandshake(t *testing.T, ctx context.Context, reply func(id json.RawMessage, w io.WriteCloser)) error {
	t.Helper()
	// toPeer carries the client writes; fromPeer carries the peer replies.
	toPeerR, toPeerW := io.Pipe()
	fromPeerR, fromPeerW := io.Pipe()
	go func() {
		// scanner reads the first request line from the client.
		scanner := bufio.NewScanner(toPeerR)
		if !scanner.Scan() {
			return
		}
		// req holds the request ID to echo.
		var req struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.Unmarshal(scanner.Bytes(), &req)
		reply(req.ID, fromPeerW)
	}()
	sess, err := (&Manager{}).newUpstreamClient("s1").Connect(ctx,
		&mcp.IOTransport{Reader: fromPeerR, Writer: toPeerW},
		&mcp.ClientSessionOptions{ProtocolVersion: legacyProtocolVersion})
	if err == nil {
		_ = sess.Close()
	}
	_ = toPeerR.Close()
	_ = fromPeerW.Close()
	return err
}

func TestLegacyRejectedOnlyForProtocolRejections(t *testing.T) {
	// expired is a context whose deadline already passed, as after a handshake timeout.
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	// live bounds the handshakes that the peer answers or closes.
	live, cancelLive := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelLive()
	// cases scripts the peer behavior and the retry decision.
	cases := []struct {
		// name identifies the case.
		name string
		// ctx bounds the handshake.
		ctx context.Context
		// reply scripts the peer.
		reply func(id json.RawMessage, w io.WriteCloser)
		// want reports whether a modern-first retry is worthwhile.
		want bool
	}{
		{"jsonrpc error", live, func(id json.RawMessage, w io.WriteCloser) {
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32600,"message":"legacy not supported"}}`+"\n", id)
		}, true},
		{"version mismatch", live, func(id json.RawMessage, w io.WriteCloser) {
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"9999-01-01","capabilities":{},"serverInfo":{"name":"x","version":"1"}}}`+"\n", id)
		}, true},
		{"container exit closes the stream", live, func(_ json.RawMessage, w io.WriteCloser) { _ = w.Close() }, false},
		{"handshake timeout", expired, func(json.RawMessage, io.WriteCloser) {}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := legacyHandshake(t, tc.ctx, tc.reply)
			if err == nil {
				t.Fatalf("handshake succeeded, want a failure")
			}
			if got := legacyRejected(err); got != tc.want {
				t.Fatalf("legacyRejected(%v) = %v, want %v", err, got, tc.want)
			}
		})
	}
}
