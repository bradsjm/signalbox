// Contract: with tracing on, a downstream tools/call gets a SERVER span whose
// parent is the traceparent in params._meta; the upstream call gets a CLIENT
// span under it, and the upstream receives that CLIENT span in its _meta in
// the same trace. The SERVER span carries the outcome, the server, and the
// JSON-RPC error code of a failed upstream call, and carries the arguments
// and result only while payload capture is on, cut to at most 64 KiB of valid
// UTF-8. Tool result texts and Signalbox tool error texts never reach the
// span status, and denied calls keep error.type denied. Without a _meta
// trace context, a modern MCP span is the child of its HTTP server span.
// With tracing off, the downstream traceparent reaches the upstream unchanged.
// Defect: broken trace continuity (new trace or wrong parent at the gateway,
// the upstream, or between the HTTP and MCP spans), tool content exported while capture is off, a cut inside
// a multi-byte character, a traceparent dropped or rewritten while tracing
// is off, or an error text that quotes tool output or argument values.
// No stronger test covers it: no other test checks spans or the trace keys
// of the upstream _meta.
package gateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"signalbox/internal/store"
)

// downTraceID and downSpanID form the traceparent that the downstream client sends.
const (
	downTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	downSpanID  = "00f067aa0ba902b7"
)

// useTracing installs a recording provider and the W3C propagators, or the
// no-op provider and no propagator when rec is nil, and restores tracing
// off at cleanup.
func useTracing(t *testing.T, rec *tracetest.SpanRecorder) {
	t.Helper()
	if rec == nil {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	} else {
		otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	}
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})
}

// upstreamMeta records the traceparent of each tools/call that the echo
// upstream of env receives, and fails calls whose text is "boom".
func upstreamMeta(env *testEnv) func() []string {
	// mu guards seen; seen holds the received traceparents in order.
	var mu sync.Mutex
	var seen []string
	env.upstreams["srv-aaa"].fixture.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if raw, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
				// tp holds the received traceparent, empty when absent.
				tp, _ := raw.GetMeta()["traceparent"].(string)
				mu.Lock()
				seen = append(seen, tp)
				mu.Unlock()
				if strings.Contains(string(raw.Arguments), "boom") {
					return nil, &jsonrpc.Error{Code: -32001, Message: "nope"}
				}
			}
			return next(ctx, method, req)
		}
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

// tracedCall sends one tools/call with the downstream traceparent and
// returns the error of the call.
func tracedCall(cs *mcp.ClientSession, text string) error {
	_, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Meta: mcp.Meta{"traceparent": "00-" + downTraceID + "-" + downSpanID + "-01"},
		Name: "aaa__echo", Arguments: map[string]any{"text": text},
	})
	return err
}

// findSpan returns the only ended span with the name and kind in the
// downstream trace, failing the test unless exactly one exists.
func findSpan(t *testing.T, rec *tracetest.SpanRecorder, name string, kind trace.SpanKind) sdktrace.ReadOnlySpan {
	t.Helper()
	// found collects the matching spans.
	var found []sdktrace.ReadOnlySpan
	// s holds one ended span.
	for _, s := range rec.Ended() {
		if s.Name() == name && s.SpanKind() == kind && s.SpanContext().TraceID().String() == downTraceID {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		t.Fatalf("spans %q kind %v in the trace = %d, want 1", name, kind, len(found))
	}
	return found[0]
}

// attrs maps the attributes of one span by key.
func attrs(s sdktrace.ReadOnlySpan) map[attribute.Key]attribute.Value {
	// out holds the attributes by key.
	out := map[attribute.Key]attribute.Value{}
	// kv holds one attribute.
	for _, kv := range s.Attributes() {
		out[kv.Key] = kv.Value
	}
	return out
}

func TestGateway_TracesCallsAcrossUpstream(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-trace")
	seen := upstreamMeta(env)
	cs := dialModern(t, env.url, "token-trace", nil)
	rec := tracetest.NewSpanRecorder()
	useTracing(t, rec)

	// Capture is off: the trace continues, but the span holds no content.
	if err := tracedCall(cs, "hi"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, "aaa__echo off", 10*time.Second, env.calls, "aaa__echo", OutcomeOK)
	server := findSpan(t, rec, "tools/call aaa__echo", trace.SpanKindServer)
	if got := server.Parent().SpanID().String(); got != downSpanID || !server.Parent().IsRemote() {
		t.Errorf("server span parent = %s (remote %v), want remote %s", got, server.Parent().IsRemote(), downSpanID)
	}
	sa := attrs(server)
	if sa["signalbox.call.outcome"].AsString() != "ok" || sa["signalbox.server.id"].AsString() != "srv-aaa" ||
		sa["signalbox.server.slug"].AsString() != "aaa" || sa["signalbox.client.id"].AsString() != "c1" ||
		sa["gen_ai.tool.name"].AsString() != "aaa__echo" {
		t.Errorf("server span attributes = %v, want outcome ok, server srv-aaa/aaa, client c1, tool aaa__echo", sa)
	}
	if _, ok := sa["gen_ai.tool.call.arguments"]; ok {
		t.Error("server span has tool arguments while payload capture is off")
	}
	if _, ok := sa["gen_ai.tool.call.result"]; ok {
		t.Error("server span has a tool result while payload capture is off")
	}
	client := findSpan(t, rec, "tools/call echo", trace.SpanKindClient)
	if client.Parent().SpanID() != server.SpanContext().SpanID() {
		t.Errorf("client span parent = %s, want the server span %s", client.Parent().SpanID(), server.SpanContext().SpanID())
	}
	if want := "00-" + downTraceID + "-" + client.SpanContext().SpanID().String() + "-01"; len(seen()) != 1 || seen()[0] != want {
		t.Errorf("upstream traceparents = %v, want [%s]", seen(), want)
	}

	// Capture is on: a 80 000-byte text of two-byte runes is cut to at most
	// 64 KiB of valid UTF-8 in both parts.
	if err := env.st.SetSetting(env.ctx, store.SettingPayloadCapture, "true"); err != nil {
		t.Fatal(err)
	}
	rec.Reset()
	if err := tracedCall(cs, strings.Repeat("é", 40000)); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, "aaa__echo on", 10*time.Second, env.calls, "aaa__echo", OutcomeOK)
	sa = attrs(findSpan(t, rec, "tools/call aaa__echo", trace.SpanKindServer))
	// key holds one content attribute.
	for _, key := range []attribute.Key{"gen_ai.tool.call.arguments", "gen_ai.tool.call.result"} {
		// text holds the captured part.
		text := sa[key].AsString()
		if len(text) < 65000 || len(text) > 65536 || !utf8.ValidString(text) {
			t.Errorf("%s: %d bytes, valid UTF-8 %v; want 65000 to 65536 bytes of valid UTF-8", key, len(text), utf8.ValidString(text))
		}
	}
	if !strings.HasPrefix(sa["gen_ai.tool.call.arguments"].AsString(), `{"text":"éé`) {
		t.Errorf("tool arguments start = %.20q, want the call arguments", sa["gen_ai.tool.call.arguments"].AsString())
	}
	if !sa["signalbox.call.payload_truncated"].AsBool() {
		t.Error("signalbox.call.payload_truncated = false, want true")
	}

	// A small captured call keeps both parts whole, and an upstream JSON-RPC
	// error marks the span failed with its code.
	rec.Reset()
	if err := tracedCall(cs, "boom"); err == nil {
		t.Fatal("tools/call boom = nil error, want the upstream error")
	}
	waitForCall(t, "aaa__echo boom", 10*time.Second, env.calls, "aaa__echo", OutcomeProtocolError)
	server = findSpan(t, rec, "tools/call aaa__echo", trace.SpanKindServer)
	sa = attrs(server)
	if server.Status().Code != codes.Error || sa["error.type"].AsString() != "-32001" || sa["rpc.status_code"].AsString() != "-32001" {
		t.Errorf("failed call span: status %v, error.type %q, rpc.status_code %q; want Error, -32001, -32001",
			server.Status(), sa["error.type"].AsString(), sa["rpc.status_code"].AsString())
	}
	// args holds the captured arguments as an object.
	var args map[string]string
	if err := json.Unmarshal([]byte(sa["gen_ai.tool.call.arguments"].AsString()), &args); err != nil || args["text"] != "boom" {
		t.Errorf("tool arguments = %q, want {\"text\":\"boom\"}", sa["gen_ai.tool.call.arguments"].AsString())
	}
	if want := `{"error":{"code":-32001,"message":"nope"}}`; sa["gen_ai.tool.call.result"].AsString() != want {
		t.Errorf("tool result = %q, want %s", sa["gen_ai.tool.call.result"].AsString(), want)
	}
	if _, ok := sa["signalbox.call.payload_truncated"]; ok {
		t.Error("signalbox.call.payload_truncated is set on a small call")
	}
}

// spanText joins the status description and the string attributes of one span.
func spanText(s sdktrace.ReadOnlySpan) string {
	// parts collects the exported texts.
	parts := []string{s.Status().Description}
	// kv holds one attribute.
	for _, kv := range s.Attributes() {
		parts = append(parts, kv.Value.Emit())
	}
	return strings.Join(parts, "\n")
}

func TestGateway_SpansKeepCallTextsOut(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addLevelProfile(t, "p-read", "read")
	env.addClient(t, "c-read", "p-read", "token-read")
	env.addClient(t, "c1", "default", "token-texts")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	env.gw.SetSystemTools(fakeSystemTools())
	rec := tracetest.NewSpanRecorder()
	useTracing(t, rec)

	// Capture is off: the isError text of an upstream tool stays off the span.
	up := dialModern(t, env.url, "token-texts", nil)
	callText(t, up, "aaa__fail", map[string]any{})
	waitForCall(t, "aaa__fail", 10*time.Second, env.calls, "aaa__fail", OutcomeToolError)

	// Capture is on: Signalbox tool error texts stay off the span, and a
	// denied call keeps its outcome class.
	if err := env.st.SetSetting(env.ctx, store.SettingPayloadCapture, "true"); err != nil {
		t.Fatal(err)
	}
	sys := dialModern(t, env.url, "token-read", nil)
	callText(t, sys, "signalbox__list_servers", map[string]any{})
	if _, err := sys.CallTool(context.Background(), &mcp.CallToolParams{Name: "signalbox__search_calls", Arguments: map[string]any{}}); err == nil {
		t.Fatal("search_calls succeeded, want a protocol error")
	}
	if _, err := sys.CallTool(context.Background(), &mcp.CallToolParams{Name: "signalbox__delete", Arguments: map[string]any{}}); err == nil {
		t.Fatal("delete succeeded, want a denial")
	}
	waitForCall(t, "delete", 10*time.Second, env.calls, "signalbox__delete", OutcomeDenied)

	// spans maps the SERVER span names to their spans.
	spans := map[string]sdktrace.ReadOnlySpan{}
	// s holds one ended span.
	for _, s := range rec.Ended() {
		if s.SpanKind() == trace.SpanKindServer {
			spans[s.Name()] = s
		}
	}
	tests := []struct {
		span, forbidden, errorType string
	}{
		{span: "tools/call aaa__fail", forbidden: "fail tool failed", errorType: "_OTHER"},
		{span: "tools/call signalbox__list_servers", forbidden: "ok list_servers", errorType: "_OTHER"},
		{span: "tools/call signalbox__search_calls", forbidden: "bad search_calls", errorType: "protocol_error"},
		{span: "tools/call signalbox__delete", forbidden: "signalbox__delete\"", errorType: "denied"},
	}
	for _, tt := range tests {
		s, ok := spans[tt.span]
		if !ok {
			t.Errorf("no SERVER span %q", tt.span)
			continue
		}
		if text := spanText(s); strings.Contains(text, tt.forbidden) {
			t.Errorf("%s exports %q:\n%s", tt.span, tt.forbidden, text)
		}
		if got := attrs(s)["error.type"].AsString(); got != tt.errorType || s.Status().Code != codes.Error {
			t.Errorf("%s: error.type %q, status %v; want %q and Error", tt.span, got, s.Status().Code, tt.errorType)
		}
	}
}

func TestGateway_ModernSpanJoinsHTTPSpan(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-http")
	rec := tracetest.NewSpanRecorder()
	useTracing(t, rec)
	// ended receives the IDs of the ended HTTP server spans.
	ended := make(httpEnded, 64)
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec), sdktrace.WithSpanProcessor(ended)))
	// traced serves the gateway behind an HTTP server span, as httpserver does.
	traced := httptest.NewServer(otelhttp.NewHandler(env.gw.Handler(), "http"))
	t.Cleanup(traced.Close)
	cs := dialModern(t, traced.URL, "token-http", nil)
	callText(t, cs, "aaa__echo", map[string]any{"text": "hi"})
	waitForCall(t, "aaa__echo", 10*time.Second, env.calls, "aaa__echo", OutcomeOK)

	// mcpSpan holds the MCP SERVER span of the call.
	var mcpSpan sdktrace.ReadOnlySpan
	// s holds one ended span.
	for _, s := range rec.Ended() {
		if s.Name() == "tools/call aaa__echo" && s.SpanKind() == trace.SpanKindServer {
			mcpSpan = s
		}
	}
	if mcpSpan == nil || !mcpSpan.Parent().IsValid() {
		t.Fatalf("MCP span = %v, want one with a parent", mcpSpan)
	}
	// The HTTP span of the call ends after its response; wait for it by ID.
	timeout := time.After(10 * time.Second)
	for {
		select {
		case id := <-ended:
			if id == mcpSpan.Parent().SpanID() {
				return
			}
		case <-timeout:
			t.Fatalf("MCP span parent %s is not an HTTP server span", mcpSpan.Parent().SpanID())
		}
	}
}

// httpEnded sends the span ID of each ended HTTP server span on a channel.
type httpEnded chan trace.SpanID

// OnStart ignores span starts.
func (httpEnded) OnStart(context.Context, sdktrace.ReadWriteSpan) {}

// OnEnd sends the ID of an ended span that has an HTTP request method.
func (h httpEnded) OnEnd(s sdktrace.ReadOnlySpan) {
	if attrs(s)["http.request.method"].AsString() != "" {
		h <- s.SpanContext().SpanID()
	}
}

// Shutdown has nothing to release.
func (httpEnded) Shutdown(context.Context) error { return nil }

// ForceFlush has nothing to flush.
func (httpEnded) ForceFlush(context.Context) error { return nil }

func TestGateway_TraceparentPassesThroughWithoutTracing(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-notrace")
	seen := upstreamMeta(env)
	useTracing(t, nil)
	cs := dialModern(t, env.url, "token-notrace", nil)
	if err := tracedCall(cs, "hi"); err != nil {
		t.Fatal(err)
	}
	if want := "00-" + downTraceID + "-" + downSpanID + "-01"; len(seen()) != 1 || seen()[0] != want {
		t.Errorf("upstream traceparents = %v, want [%s]", seen(), want)
	}
}
