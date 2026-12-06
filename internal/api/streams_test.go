// Contract: POST /api/v1/servers/test validates the spec like create (422
// with the body.spec location before any stream), streams typed step and
// result or error events for a remote upstream without storing a server, and
// closes the upstream session when the client leaves mid-test or the server shuts down. GET
// /servers/{id}/logs rejects unknown and remote servers before streaming
// and requires a session.
// Defect: a test that validates differently from create, reports a failed
// connect as a result, writes the tested server to the store, or leaves the
// upstream session open after a disconnect leaks connections and containers;
// a logs stream for a remote server hangs the UI instead of showing no logs.
// No stronger existing test covers this: upstream tests never reach the
// HTTP stream, and the create tests never run a probe.
package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"signalbox/test/fixtures/echoserver"
)

// testBody returns a server-test request for the remote URL.
func testBody(url string) map[string]any {
	return map[string]any{"slug": "probe", "callTimeoutMs": 5000, "spec": echoSpec(url)}
}

// stepOf is one step event reduced to its name and status.
type stepOf struct {
	// Name is the step name.
	Name string `json:"name"`
	// Status is the step status.
	Status string `json:"status"`
}

func TestServerTest_RemoteStreamsStepsThenResult(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// fixture serves the echo tools.
	fixture := httptest.NewServer(echoserver.Handler(echoserver.New("both"), "both"))
	t.Cleanup(fixture.Close)

	// conn is the open test stream.
	conn := e.openSSE(http.MethodPost, "/api/v1/servers/test", testBody(fixture.URL), cookie)
	if conn.status != http.StatusOK || conn.header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("POST /servers/test = %d %q, want 200 text/event-stream", conn.status, conn.header.Get("Content-Type"))
	}
	// steps holds the step events in arrival order.
	var steps []stepOf
	// last holds the event that ended the step sequence.
	var last sseEvent
	for {
		ev := conn.mustNext()
		if ev.name != "step" {
			last = ev
			break
		}
		// st holds one decoded step event.
		var st stepOf
		ev.decode(t, &st)
		steps = append(steps, st)
	}
	// want holds the literal step sequence of a remote test.
	want := []stepOf{
		{"connect", "running"}, {"connect", "ok"},
		{"discover", "running"}, {"discover", "ok"},
		{"list", "running"}, {"list", "ok"},
	}
	if !reflect.DeepEqual(steps, want) {
		t.Fatalf("steps = %v, want %v", steps, want)
	}
	if last.name != "result" {
		t.Fatalf("event after the steps = %q, want result", last.name)
	}
	// result holds the decoded result event.
	var result struct {
		Era             string `json:"era"`
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
		Prompts   int `json:"prompts"`
		Resources int `json:"resources"`
	}
	last.decode(t, &result)
	// names holds the sorted tool names.
	var names []string
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
		if tool.Name == "echo" && tool.Description != "Returns its text argument." {
			t.Fatalf("echo description = %q, want the fixture text", tool.Description)
		}
	}
	sort.Strings(names)
	if want := []string{"add_tool", "ask_name", "echo", "fail", "progress", "slow"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
	if result.ServerInfo.Name != "echo-mcp" || result.Era != "modern" || result.ProtocolVersion != "2026-07-28" || result.Prompts != 1 || result.Resources != 1 {
		t.Fatalf("result = %+v, want echo-mcp, modern 2026-07-28, 1 prompt, 1 resource", result)
	}
	conn.expectEnd()

	// list holds the stored servers; a test stores nothing.
	r := e.do(http.MethodGet, "/api/v1/servers", nil, cookie)
	if strings.TrimSpace(string(r.body)) != "[]" {
		t.Fatalf("servers after test = %s, want []", r.body)
	}
}

func TestServerTest_UnreachableRemoteEndsWithConnectError(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// dead is a server that is closed again, so its port refuses connections.
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()

	conn := e.openSSE(http.MethodPost, "/api/v1/servers/test", testBody(deadURL), cookie)
	if ev := conn.mustNext(); ev.name != "step" || !strings.Contains(ev.data, `"running"`) {
		t.Fatalf("first event = %+v, want the connect step running", ev)
	}
	// failed holds the failed step event.
	failed := conn.mustNext()
	// st holds the decoded step.
	var st stepOf
	failed.decode(t, &st)
	if failed.name != "step" || st != (stepOf{"connect", "failed"}) {
		t.Fatalf("second event = %q %+v, want step connect failed", failed.name, st)
	}
	// errEv holds the error event.
	errEv := conn.mustNext()
	// detail holds the decoded error.
	var detail struct {
		Step       string `json:"step"`
		Reason     string `json:"reason"`
		StderrTail string `json:"stderrTail"`
	}
	errEv.decode(t, &detail)
	if errEv.name != "error" || detail.Step != "connect" || detail.Reason == "" {
		t.Fatalf("error event = %q %+v, want error at step connect with a reason", errEv.name, detail)
	}
	conn.expectEnd()
}

func TestServerTest_InvalidSpecIs422BeforeStreaming(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// body holds a spec whose kind lacks its source.
	body := testBody("http://x.test")
	body["spec"].(map[string]any)["kind"] = "package"
	r := e.do(http.MethodPost, "/api/v1/servers/test", body, cookie)
	if r.status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", r.status, r.body)
	}
	if got, want := r.locations(t), []string{"body.spec.package"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("locations = %v, want %v", got, want)
	}
	if r.header.Get("Content-Type") == "text/event-stream" {
		t.Fatal("a rejected test started a stream")
	}
	if r := e.do(http.MethodPost, "/api/v1/servers/test", testBody("http://x.test"), ""); r.status != http.StatusUnauthorized {
		t.Fatalf("status without cookie = %d, want 401", r.status)
	}
}

func TestServerTest_ClientDisconnectAndShutdownCloseUpstreamSession(t *testing.T) {
	// ends holds the two ways a running test stream ends early.
	ends := map[string]func(e *env, conn *sseConn){
		"client disconnect": func(_ *env, conn *sseConn) { conn.cancel() },
		"server shutdown": func(e *env, conn *sseConn) {
			close(e.shutdown)
			conn.drainToEnd()
		},
	}
	// name and end hold one way of ending.
	for name, end := range ends {
		t.Run(name, func(t *testing.T) { sessionClosesWhenStreamEnds(t, end) })
	}
}

// sessionClosesWhenStreamEnds runs a test against an upstream whose tools/list
// hangs, ends the stream with end, and requires the upstream session close.
func sessionClosesWhenStreamEnds(t *testing.T, end func(e *env, conn *sseConn)) {
	t.Helper()
	e := newEnv(t)
	cookie := e.login()
	// listing signals that the probe reached tools/list; closed signals the
	// session close (HTTP DELETE) that the probe sends on teardown.
	listing, closed := make(chan struct{}, 1), make(chan struct{}, 1)
	// release frees the hanging list request at test end, so fixture.Close cannot block.
	release := make(chan struct{})
	// inner serves the legacy session protocol, whose close is a DELETE.
	inner := echoserver.Handler(echoserver.New("legacy"), "legacy")
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			closed <- struct{}{}
		}
		if r.Method == http.MethodPost {
			// raw holds the request body, restored for the real handler.
			raw, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(raw))
			if bytes.Contains(raw, []byte(`"tools/list"`)) {
				listing <- struct{}{}
				// The list request hangs until the probe gives up on it.
				select {
				case <-r.Context().Done():
				case <-release:
				}
				return
			}
		}
		inner.ServeHTTP(w, r)
	}))
	// A failing test leaves the upstream session open, so the cleanup drops its connections before Close waits for them.
	t.Cleanup(func() {
		close(release)
		fixture.CloseClientConnections()
		fixture.Close()
	})

	conn := e.openSSE(http.MethodPost, "/api/v1/servers/test", testBody(fixture.URL), cookie)
	// deadline bounds both waits.
	deadline, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	select {
	case <-listing:
	case <-deadline.Done():
		t.Fatal("the probe never reached tools/list")
	}
	end(e, conn)
	select {
	case <-closed:
	case <-deadline.Done():
		t.Fatal("the upstream session stayed open after the client left")
	}
}

func TestServerLogs_RejectsBeforeStreaming(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// remoteID is a remote server, which has no container.
	remoteID := e.addRemote(cookie, "remote1")
	// cases holds each rejected request with its status.
	cases := []struct {
		name, path, cookie string
		want               int
	}{
		{"no session", "/api/v1/servers/" + remoteID + "/logs", "", http.StatusUnauthorized},
		{"unknown server", "/api/v1/servers/nope/logs", cookie, http.StatusNotFound},
		{"remote server", "/api/v1/servers/" + remoteID + "/logs", cookie, http.StatusConflict},
	}
	// c holds one rejected request.
	for _, c := range cases {
		if r := e.do(http.MethodGet, c.path, nil, c.cookie); r.status != c.want || r.header.Get("Content-Type") == "text/event-stream" {
			t.Errorf("%s: GET logs = %d %q, want %d without a stream", c.name, r.status, r.header.Get("Content-Type"), c.want)
		}
	}
}
