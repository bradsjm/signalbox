// Contract: a failed server test reports the failure kind and its structured
// details (HTTP status, JSON-RPC code and message) that the UI shows, for
// real remote failures and for stdio servers whose process ended.
// Defect: a lost error wrap (for example %v instead of %w in a dial path) or
// a wrong check order makes a JSON-RPC error, an HTTP status, or a refused
// connection show as "other", a stdio exit show as a network failure, an
// earlier rejection that the SDK discards (a 400 to server/discover before
// the initialize fallback) stand in for the real cause, a list failure
// lose its HTTP status, or a concurrent stream request (subscriptions/listen,
// GET) clear the status of the request that failed.
// No stronger test covers this: the other probe tests check only the step
// and the log tail.
package upstream

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

// TestProbeClassifiesRemoteFailures probes remote servers that fail in
// different ways through the real remote dial.
func TestProbeClassifiesRemoteFailures(t *testing.T) {
	// rpcServer returns a JSON-RPC error to tools/list.
	rpcServer := newProbeServer(t, false, func(_ context.Context, method string) (bool, error) {
		return method == "tools/list", &jsonrpc.Error{Code: -32042, Message: "upstream quota exceeded"}
	})
	// notFound returns HTTP 404 to every request.
	notFound := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(notFound.Close)
	// unauthorized returns HTTP 401 to every request.
	unauthorized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(unauthorized.Close)
	// rejectThenDrop returns HTTP 400 to server/discover, as legacy servers do
	// before the initialize fallback, then drops every other connection.
	rejectThenDrop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"server/discover"`) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		conn, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(rejectThenDrop.Close)
	// listUnavailable connects, then returns a plain HTTP 503 to tools/list.
	listMCP := newProbeServer(t, false, func(context.Context, string) (bool, error) { return false, nil })
	listUnavailable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"tools/list"`) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		listMCP.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(listUnavailable.Close)
	// closed is a listener address that refuses connections.
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	// cases holds the endpoint and the expected report.
	cases := []struct {
		// name identifies the case.
		name string
		// url is the remote endpoint.
		url string
		// want is the expected kind, step, status, code, and message.
		want ProbeError
	}{
		{name: "json-rpc error", url: rpcServer.URL, want: ProbeError{Kind: FailMCP, Step: "list", MCPCode: -32042, MCPMessage: "upstream quota exceeded"}},
		{name: "http 404", url: notFound.URL, want: ProbeError{Kind: FailHTTP, Step: "connect", HTTPStatus: 404}},
		{name: "http 401", url: unauthorized.URL, want: ProbeError{Kind: FailAuth, Step: "connect", HTTPStatus: 401}},
		{name: "connection refused", url: closed.URL, want: ProbeError{Kind: FailNetwork, Step: "connect"}},
		{name: "discarded 400 then dropped", url: rejectThenDrop.URL, want: ProbeError{Kind: FailNetwork, Step: "connect"}},
		{name: "list http 503", url: listUnavailable.URL, want: ProbeError{Kind: FailHTTP, Step: "list", HTTPStatus: 503}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// fx holds a manager for the real dial.
			fx := newTestFixture(t)
			// runCtx bounds manager-owned contexts.
			runCtx, stop := context.WithCancel(context.Background())
			defer stop()
			fx.manager.runCtx = runCtx
			// spec holds the remote server under test.
			spec := ServerSpec{Kind: KindRemote, Remote: &RemoteSource{URL: tc.url, Transport: TransportAuto, Auth: RemoteAuth{Type: AuthTypeNone}}}
			_, err := fx.manager.Probe(context.Background(), "probe", spec, 5*time.Second, ProbeHooks{})
			// pe holds the failure report.
			var pe *ProbeError
			if !errors.As(err, &pe) {
				t.Fatalf("Probe() error = %v, want *ProbeError", err)
			}
			got := ProbeError{Kind: pe.Kind, Step: pe.Step, HTTPStatus: pe.HTTPStatus, MCPCode: pe.MCPCode, MCPMessage: pe.MCPMessage}
			if got != tc.want {
				t.Fatalf("ProbeError = %+v, want %+v (reason %q)", got, tc.want, pe.Reason)
			}
		})
	}
}

// TestStatusRecorderIgnoresStreamSuccess checks that the 2xx of a long-lived
// stream request (a GET or a subscriptions/listen POST), which can arrive
// after the request that failed, keeps the error status, while the 2xx of a
// normal request clears it.
func TestStatusRecorderIgnoresStreamSuccess(t *testing.T) {
	// req builds a request with an optional Mcp-Method header.
	req := func(method, mcpMethod string) *http.Request {
		r := httptest.NewRequest(method, "http://upstream/mcp", nil)
		if mcpMethod != "" {
			r.Header.Set("Mcp-Method", mcpMethod)
		}
		return r
	}
	// resp builds a response with a status.
	resp := func(status int) *http.Response { return &http.Response{StatusCode: status} }
	// status reads the recorded status through wrap.
	status := func(r *statusRecorder) int {
		var hs *errHTTPStatus
		if errors.As(r.wrap(io.EOF), &hs) {
			return hs.status
		}
		return 0
	}
	var r statusRecorder
	r.record(req(http.MethodPost, "tools/list"), resp(500), nil)
	r.record(req(http.MethodPost, "subscriptions/listen"), resp(200), nil)
	r.record(req(http.MethodGet, ""), resp(200), nil)
	r.record(req(http.MethodGet, ""), nil, io.ErrUnexpectedEOF)
	if got := status(&r); got != 500 {
		t.Fatalf("status after stream successes = %d, want 500", got)
	}
	r.record(req(http.MethodPost, "tools/list"), resp(200), nil)
	if got := status(&r); got != 0 {
		t.Fatalf("status after a normal success = %d, want 0", got)
	}
}

// TestProbeErrorClassifyClosedStream checks that a closed stream means an
// ended process for stdio servers and a network failure for HTTP servers.
func TestProbeErrorClassifyClosedStream(t *testing.T) {
	// eof is a handshake failure on a stream that the peer closed.
	eof := fmt.Errorf("upstream: connect %q: %w (stderr: )", "img", io.EOF)
	// cases holds the stdio flag and the expected kind.
	cases := []struct {
		// stdio reports a stdio server.
		stdio bool
		// want is the expected kind.
		want string
	}{
		{stdio: true, want: FailContainer},
		{stdio: false, want: FailNetwork},
	}
	for _, tc := range cases {
		// pe holds the report under test.
		pe := &ProbeError{Step: "connect"}
		pe.classify(eof, tc.stdio)
		if pe.Kind != tc.want {
			t.Fatalf("classify(EOF, stdio=%v) = %q, want %q", tc.stdio, pe.Kind, tc.want)
		}
	}
}
