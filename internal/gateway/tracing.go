// OpenTelemetry spans of downstream MCP requests: one server span for each
// request or notification, with the call outcome and, while payload capture
// is on, the captured arguments and result.
package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"

	"signalbox/internal/tracing"
)

// tracer returns the tracer of the downstream MCP server spans. It reads
// the global provider on each call, so a provider set later applies.
func tracer() trace.Tracer {
	return otel.Tracer("signalbox/internal/gateway")
}

// spanPayloadLimit caps each captured part on a span, like the call record cap.
const spanPayloadLimit = 65536

// startServerSpan starts the SERVER span of one downstream MCP request. The
// parent is the trace context in params._meta; else, for a modern request,
// the HTTP server span of the request; else the trace context in the HTTP
// headers; else none. A legacy session keeps the context of the HTTP request
// that opened it, so the span in a legacy handler context is never the
// parent. A live HTTP span that is not the parent becomes a span link.
func (g *Gateway) startServerSpan(ctx context.Context, profileID, method string, req mcp.Request, clientID string) (context.Context, trace.Span) {
	// era, agentName, agentVersion, and protocolVersion describe the caller.
	era, agentName, agentVersion, protocolVersion := requestFacts(req)
	// prop reads the W3C trace context and baggage; a no-op while tracing is off.
	prop := otel.GetTextMapPropagator()
	// httpSpan holds the live HTTP server span of a modern request.
	var httpSpan trace.SpanContext
	if era == EraModern {
		httpSpan = trace.SpanContextFromContext(ctx)
	}
	// parent holds ctx with the selected parent; opts make the span a SERVER
	// span and a new root when no parent exists.
	parent := ctx
	opts := []trace.SpanStartOption{trace.WithSpanKind(trace.SpanKindServer)}
	if mcp.HasParams(req) {
		parent = prop.Extract(ctx, tracing.MetaCarrier(req.GetParams().GetMeta()))
	}
	switch {
	case trace.SpanContextFromContext(parent).IsRemote():
		if httpSpan.IsValid() {
			opts = append(opts, trace.WithLinks(trace.Link{SpanContext: httpSpan}))
		}
	case httpSpan.IsValid():
		parent = ctx
	default:
		if extra := req.GetExtra(); extra != nil && extra.Header != nil {
			parent = prop.Extract(ctx, propagation.HeaderCarrier(extra.Header))
		}
		if !trace.SpanContextFromContext(parent).IsRemote() {
			opts = append(opts, trace.WithNewRoot())
		}
	}
	// name and attrs hold the span name and target attributes of the method.
	name, attrs := tracing.Target(method, req)
	ctx, span := tracer().Start(parent, name, opts...)
	if !span.IsRecording() {
		return ctx, span
	}
	attrs = append(attrs,
		tracing.KeyProfileID.String(profileID),
		tracing.KeyEra.String(era),
		semconv.NetworkTransportTCP,
		semconv.NetworkProtocolName("http"),
	)
	if protocolVersion != "" {
		attrs = append(attrs, tracing.KeyProtocolVersion.String(protocolVersion))
	}
	if agentName != "" {
		attrs = append(attrs, tracing.KeyAgentName.String(agentName), tracing.KeyAgentVersion.String(agentVersion))
	}
	if clientID != "" {
		attrs = append(attrs, tracing.KeyClientID.String(clientID))
		// addr holds the source IP of the latest request of the client.
		if addr := g.clientAddr(clientID); addr != "" {
			attrs = append(attrs, semconv.ClientAddress(addr))
		}
	}
	// sess holds the legacy session, whose ID names the MCP session.
	if sess, ok := req.GetSession().(*mcp.ServerSession); ok && sess.ID() != "" {
		attrs = append(attrs, tracing.KeySessionID.String(sess.ID()))
	}
	// id holds the JSON-RPC ID of a request; notifications have none.
	if id := req.GetID(); id.IsValid() {
		attrs = append(attrs, tracing.KeyRequestID.String(fmt.Sprint(id.Raw())))
	}
	span.SetAttributes(attrs...)
	return ctx, span
}

// annotateSpan adds one call event to its request span: the server, the
// outcome, the failure class and text, and the captured payload. A tool
// result with isError gets error.type _OTHER, as the MCP conventions say.
func (g *Gateway) annotateSpan(span trace.Span, ev CallEvent) {
	if !span.IsRecording() {
		return
	}
	// attrs collects the call facts.
	attrs := []attribute.KeyValue{tracing.KeyOutcome.String(ev.Outcome)}
	if ev.ServerID != "" {
		attrs = append(attrs, tracing.KeyServerID.String(ev.ServerID))
		g.mu.RLock()
		// sm holds the routing data with the slug of the server.
		sm, ok := g.meta[ev.ServerID]
		g.mu.RUnlock()
		if ok && sm.slug != "" {
			attrs = append(attrs, tracing.KeyServerSlug.String(sm.slug))
		}
	}
	switch ev.Outcome {
	case OutcomeOK, OutcomeInputRequired:
	case OutcomeToolError:
		// The error text is the tool result, so it stays off the span; the
		// result attribute holds it while payload capture is on.
		attrs = append(attrs, tracing.KeyErrorType.String("_OTHER"))
		span.SetStatus(codes.Error, "The tool result has isError set.")
	default:
		attrs = append(attrs, tracing.KeyErrorType.String(ev.Outcome))
		span.SetStatus(codes.Error, ev.Error)
	}
	// argsKey and resultKey name the payload attributes of the call kind.
	argsKey, resultKey := tracing.KeyCallArguments, tracing.KeyCallResult
	if ev.Kind == KindTool {
		argsKey, resultKey = tracing.KeyToolArguments, tracing.KeyToolResult
	}
	// truncated reports a part cut at the payload limit.
	truncated := false
	// key and raw hold one captured part; nil parts were not captured.
	for key, raw := range map[attribute.Key]json.RawMessage{argsKey: ev.Arguments, resultKey: ev.Result} {
		if raw == nil {
			continue
		}
		// text holds the part, cut at a rune boundary when it is too long.
		text, cut := capPayload(string(raw))
		attrs = append(attrs, key.String(text))
		truncated = truncated || cut
	}
	if truncated {
		attrs = append(attrs, tracing.KeyPayloadTruncated.Bool(true))
	}
	span.SetAttributes(attrs...)
}

// capPayload cuts text to at most spanPayloadLimit bytes at a rune boundary
// and reports whether it cut.
func capPayload(text string) (string, bool) {
	if len(text) <= spanPayloadLimit {
		return text, false
	}
	// cut holds the end of the kept prefix.
	cut := spanPayloadLimit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut], true
}
