// SSE operations of the admin API: the live state stream, container logs,
// and the wizard server test. Huma's sse package writes the events and
// registers their payload types as OpenAPI components.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	"signalbox/internal/docker"
	"signalbox/internal/store"
	"signalbox/internal/telemetry"
	"signalbox/internal/upstream"
)

const (
	// keepAliveInterval spaces the SSE comment lines that keep proxies from closing idle streams.
	keepAliveInterval = 15 * time.Second
	// logBacklog is the number of buffered log lines that a new log stream replays.
	logBacklog = 500
)

// LiveSource is the live state that the /live stream reads. The telemetry
// service implements it.
type LiveSource interface {
	// Snapshot returns the full live state.
	Snapshot() telemetry.LiveSnapshot
	// Subscribe returns live deltas and a cancel function; the channel
	// closes when the subscriber falls behind.
	Subscribe() (<-chan telemetry.LiveDelta, func())
	// RecordActivity stores one activity event and streams it in the next delta.
	RecordActivity(ctx context.Context, ev store.ActivityEvent) error
	// ForgetServer drops a deleted server and its edges from the live state.
	ForgetServer(serverID string)
	// ForgetClient drops a deleted client and its edges from the live state.
	ForgetClient(clientID string)
}

// LogLine is one container log line of the logs stream.
type LogLine struct {
	// Line is the log text without the trailing newline.
	Line string `json:"line"`
}

// TestServerRequest is the body of a wizard server test. Nothing is stored.
type TestServerRequest struct {
	// Slug names the test container; it need not be unused.
	Slug string `json:"slug" pattern:"^[a-z0-9][a-z0-9-]{0,31}$"`
	// CallTimeoutMs bounds the capability requests of the test; zero means the default of 120000.
	CallTimeoutMs int `json:"callTimeoutMs,omitempty" minimum:"1000" maximum:"600000"`
	// Spec is the server definition to test.
	Spec upstream.ServerSpec `json:"spec"`
}

// Resolve runs the cross-field ServerSpec rules and reports them under body.spec.
func (r *TestServerRequest) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return specErrors(r.Spec, prefix.With("spec"))
}

// TestServerInput is the server-test request.
type TestServerInput struct {
	// Body holds the server to test.
	Body TestServerRequest
}

// TestStepEvent reports the progress of one test step.
type TestStepEvent struct {
	// Name is the step: pull, start, connect, discover, or list.
	Name string `json:"name" enum:"pull,start,connect,discover,list"`
	// Status is running, ok, or failed.
	Status string `json:"status" enum:"running,ok,failed"`
}

// TestPullProgressEvent reports one image pull progress update.
type TestPullProgressEvent struct {
	// ID is the layer or image ID the update belongs to.
	ID string `json:"id"`
	// Status is the pull status text.
	Status string `json:"status"`
	// Current is the downloaded byte count.
	Current int64 `json:"current"`
	// Total is the total byte count.
	Total int64 `json:"total"`
}

// TestServerInfo is the name and version that the tested server reported.
type TestServerInfo struct {
	// Name is the server name.
	Name string `json:"name"`
	// Version is the server version.
	Version string `json:"version"`
	// Title is the display title, when the server sets one.
	Title string `json:"title,omitempty"`
	// Description is the server description, when the server sets one.
	Description string `json:"description,omitempty"`
	// WebsiteURL is the server website, when the server sets one.
	WebsiteURL string `json:"websiteUrl,omitempty"`
}

// TestResultEvent is the successful end of a server test.
type TestResultEvent struct {
	// Era is modern or legacy.
	Era string `json:"era"`
	// ProtocolVersion is the negotiated MCP version.
	ProtocolVersion string `json:"protocolVersion"`
	// ServerInfo is the name and version that the server reported.
	ServerInfo TestServerInfo `json:"serverInfo"`
	// Instructions is the instructions text of the server, empty when it sends none.
	Instructions string `json:"instructions,omitempty"`
	// Tools lists the tools of the server.
	Tools []upstream.ProbeTool `json:"tools"`
	// Prompts counts the prompts of the server.
	Prompts int `json:"prompts"`
	// Resources counts the resources of the server.
	Resources int `json:"resources"`
}

// TestErrorEvent is the failed end of a server test.
type TestErrorEvent struct {
	// Step is the step that failed.
	Step string `json:"step" enum:"pull,start,connect,discover,list"`
	// Kind is the failure class: config (missing secret), auth (HTTP 401),
	// mcp (JSON-RPC error from the server), http (HTTP error status),
	// container (Docker failure or ended process), timeout, network (DNS,
	// TCP, TLS, or closed connection), or other.
	Kind string `json:"kind" enum:"config,auth,mcp,http,container,timeout,network,other"`
	// Reason is the failure text.
	Reason string `json:"reason"`
	// HTTPStatus is the HTTP error status of an auth or http failure.
	HTTPStatus int `json:"httpStatus,omitempty"`
	// MCPCode is the JSON-RPC error code of an mcp failure.
	MCPCode int64 `json:"mcpCode,omitempty"`
	// MCPMessage is the JSON-RPC error message of an mcp failure.
	MCPMessage string `json:"mcpMessage,omitempty"`
	// StderrTail holds the last container log lines, empty without a container.
	StderrTail string `json:"stderrTail"`
}

// registerStreams registers the SSE operations.
func (s *service) registerStreams(api huma.API) {
	sse.Register(api, huma.Operation{
		OperationID: "stream-live", Method: http.MethodGet, Path: "/live",
		Summary: "Stream the live state: a snapshot, then deltas", Tags: []string{"live"}, Security: authed,
	}, map[string]any{"snapshot": telemetry.LiveSnapshot{}, "delta": telemetry.LiveDelta{}}, s.streamLive)
	sse.Register(api, huma.Operation{
		OperationID: "stream-server-logs", Method: http.MethodGet, Path: "/servers/{id}/logs",
		Summary: "Stream the container log of a running server", Tags: []string{"servers"}, Security: authed,
		Errors:      []int{http.StatusNotFound, http.StatusConflict},
		Middlewares: huma.Middlewares{s.requireLogs(api)},
	}, map[string]any{"line": LogLine{}}, s.streamLogs)
	// testEvents maps the test stream event names to their payload types.
	testEvents := map[string]any{
		"step": TestStepEvent{}, "pull_progress": TestPullProgressEvent{},
		"result": TestResultEvent{}, "error": TestErrorEvent{},
	}
	sse.Register(api, huma.Operation{
		OperationID: "test-server", Method: http.MethodPost, Path: "/servers/test",
		Summary: "Test a server definition without storing it", Tags: []string{"servers"}, Security: authed,
	}, testEvents, s.streamTest)
	// body holds the SSE array schema that Huma generated for the test response.
	body := api.OpenAPI().Paths["/servers/test"].Post.Responses["200"].Content["text/event-stream"].Schema
	// The items schema is a oneOf of event wrappers (event name const plus
	// data reference). Moving it into a named component keeps that mapping
	// and gives the web client one TestStreamEvent type; the document drops
	// unreferenced components, so the response items point at it.
	api.OpenAPI().Components.Schemas.Map()["TestStreamEvent"] = body.Items
	body.Items = &huma.Schema{Ref: "#/components/schemas/TestStreamEvent"}
}

// untilShutdown returns a context that also ends when Deps.Done closes, so
// a stream handler stops at shutdown and releases whatever it owns.
func (s *service) untilShutdown(ctx context.Context) (context.Context, context.CancelFunc) {
	// derived ends with ctx, with the returned cancel, or at shutdown.
	derived, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-s.Done:
			cancel()
		case <-derived.Done():
		}
	}()
	return derived, cancel
}

// keepAlive returns the keep-alive tick channel and its stop function.
func (s *service) keepAlive() (<-chan time.Time, func()) {
	if s.KeepAlive != nil {
		return s.KeepAlive, func() {}
	}
	// ticker spaces the keep-alive comments of this stream.
	ticker := time.NewTicker(keepAliveInterval)
	return ticker.C, ticker.Stop
}

// streamLive sends the live snapshot, then each delta newer than it, until
// the client leaves or the telemetry subscription closes. The subscription
// opens before the snapshot is read, so no delta falls between them.
func (s *service) streamLive(ctx context.Context, _ *struct{}, send sse.Sender) {
	// ctx now also ends at shutdown; stopCtx releases it.
	ctx, stopCtx := s.untilShutdown(ctx)
	defer stopCtx()
	// deltas receives the live deltas; cancel removes the subscription.
	deltas, cancel := s.Live.Subscribe()
	defer cancel()
	// snap is the state that later deltas build on.
	snap := s.Live.Snapshot()
	if send.Data(snap) != nil {
		return
	}
	// tick fires the keep-alive comment; stop releases the ticker.
	tick, stop := s.keepAlive()
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		// delta holds the next live delta; open is false once the subscription closed.
		case delta, open := <-deltas:
			if !open {
				// A closed subscription means the reader fell behind; ending the response makes the browser reconnect for a fresh snapshot.
				return
			}
			if delta.Seq <= snap.Seq {
				continue
			}
			if send.Data(delta) != nil {
				return
			}
		case <-tick:
			if !s.sessionLive(ctx) || send.Comment("keep-alive") != nil {
				return
			}
		}
	}
}

// sessionLive reports whether the admin session of a stream is still valid.
// A stream checks it on each keep-alive tick, so a logout, a password change,
// or session expiry ends open streams within one keep-alive interval.
func (s *service) sessionLive(ctx context.Context) bool {
	_, err := s.Store.GetAdminSession(ctx, sessionOf(ctx))
	return err == nil
}

// requireLogs rejects a log stream for an unknown server with 404 and for a
// server without a running container with 409, before the stream starts.
func (s *service) requireLogs(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		// id holds the server ID of the path.
		id := ctx.Param("id")
		// row holds the stored server for the kind check; err is sql.ErrNoRows for an unknown ID.
		row, err := s.Store.GetServer(ctx.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			_ = huma.WriteErr(api, ctx, http.StatusNotFound, "server not found")
			return
		}
		if err != nil {
			_ = huma.WriteErr(api, ctx, http.StatusInternalServerError, "load server")
			return
		}
		if row.Kind == upstream.KindRemote {
			_ = huma.WriteErr(api, ctx, http.StatusConflict, "remote servers have no container logs")
			return
		}
		if s.Upstream.Logs(id) == nil {
			_ = huma.WriteErr(api, ctx, http.StatusConflict, "server has no running container")
			return
		}
		next(ctx)
	}
}

// streamLogs replays the newest buffered lines, then forwards live lines.
// The ring hands out the backlog and the subscription atomically, so a line
// at the seam is sent once. The stream ends when the client
// leaves or the server runs in a new container, so the browser reconnects.
func (s *service) streamLogs(ctx context.Context, in *IDInput, send sse.Sender) {
	// ctx now also ends at shutdown; stopCtx releases it.
	ctx, stopCtx := s.untilShutdown(ctx)
	defer stopCtx()
	// ring holds the log buffer of the current container.
	ring := s.Upstream.Logs(in.ID)
	if ring == nil {
		return
	}
	// backlog holds the buffered lines, oldest first; live receives new
	// lines; cancel removes the subscription.
	backlog, live, cancel := ring.Follow()
	defer cancel()
	if len(backlog) > logBacklog {
		backlog = backlog[len(backlog)-logBacklog:]
	}
	// line holds one replayed line.
	for _, line := range backlog {
		if send.Data(LogLine{Line: line}) != nil {
			return
		}
	}
	// tick fires the keep-alive and the restart check; stop releases the ticker.
	tick, stop := s.keepAlive()
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		// line holds the next live log line.
		case line := <-live:
			if send.Data(LogLine{Line: line}) != nil {
				return
			}
		case <-tick:
			if s.Upstream.Logs(in.ID) != ring || !s.sessionLive(ctx) {
				return
			}
			if send.Comment("keep-alive") != nil {
				return
			}
		}
	}
}

// streamTest runs one server test and streams its steps, pull progress,
// and the result or the failure, with keep-alive comments while the probe
// runs. The probe always tears its connection and
// container down, also when the client leaves and ctx ends.
func (s *service) streamTest(ctx context.Context, in *TestServerInput, send sse.Sender) {
	// ctx now also ends at shutdown; stopCtx releases it.
	ctx, stopCtx := s.untilShutdown(ctx)
	defer stopCtx()
	// writeMu serializes the keep-alive comments with the step and pull events.
	var writeMu sync.Mutex
	// probeDone stops the keep-alive goroutine; keepAliveDone reports that it exited.
	probeDone, keepAliveDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(keepAliveDone)
		// tick fires the keep-alive comments; stop releases the ticker.
		tick, stop := s.keepAlive()
		defer stop()
		for {
			select {
			case <-probeDone:
				return
			case <-tick:
				writeMu.Lock()
				_ = send.Comment("keep-alive")
				writeMu.Unlock()
			}
		}
	}()
	// res holds the test result; err holds the failure.
	res, err := s.Upstream.Probe(ctx, in.Body.Slug, in.Body.Spec, time.Duration(callTimeout(in.Body.CallTimeoutMs))*time.Millisecond, upstream.ProbeHooks{
		Step: func(name, status string) {
			writeMu.Lock()
			defer writeMu.Unlock()
			_ = send.Data(TestStepEvent{Name: name, Status: status})
		},
		Pull: func(p docker.PullProgress) {
			writeMu.Lock()
			defer writeMu.Unlock()
			_ = send.Data(TestPullProgressEvent{ID: p.ID, Status: p.Status, Current: p.Current, Total: p.Total})
		},
	})
	// The goroutine ends before the final event, so no write overlaps it.
	close(probeDone)
	<-keepAliveDone
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		// pe holds the failed step and the container log tail.
		var pe *upstream.ProbeError
		if !errors.As(err, &pe) {
			pe = &upstream.ProbeError{Step: "start", Kind: upstream.FailOther, Reason: err.Error()}
		}
		_ = send.Data(TestErrorEvent{
			Step: pe.Step, Kind: pe.Kind, Reason: pe.Reason, HTTPStatus: pe.HTTPStatus,
			MCPCode: pe.MCPCode, MCPMessage: pe.MCPMessage, StderrTail: pe.StderrTail,
		})
		return
	}
	// info holds the server name and version; a malformed value stays empty.
	var info TestServerInfo
	_ = json.Unmarshal(res.ServerInfo, &info)
	_ = send.Data(TestResultEvent{
		Era: res.Era, ProtocolVersion: res.ProtocolVersion, ServerInfo: info, Instructions: res.Instructions,
		Tools: res.Tools, Prompts: res.Prompts, Resources: res.Resources,
	})
}
