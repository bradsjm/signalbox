// OpenTelemetry spans of the upstream side: one CLIENT span for each MCP
// request or notification to an upstream, with the trace context injected
// into params._meta, and spans for connection attempts and capability
// refreshes, which run outside any downstream request.
package upstream

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"

	"signalbox/internal/docker"
	"signalbox/internal/tracing"
)

// tracer returns the tracer of the upstream spans. It reads the global
// provider on each call, so a provider set later applies.
func tracer() trace.Tracer {
	return otel.Tracer("signalbox/internal/upstream")
}

// clientSpans returns the sending middleware of one upstream client. Each
// outgoing request gets a CLIENT span, a child of the downstream request span
// when one is in the context, and the propagator writes the span context
// into params._meta so the upstream continues the trace. A tool result with
// isError marks the span failed with error.type _OTHER. id is empty for a
// wizard test. Call health is recorded even when no spans are exported.
func (m *Manager) clientSpans(id string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			// name and attrs hold the span name and target attributes of the method.
			name, attrs := tracing.Target(method, req)
			if id != "" {
				attrs = append(attrs, tracing.KeyServerID.String(id))
			}
			ctx, span := tracer().Start(ctx, name, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attrs...))
			defer span.End()
			if tracing.Propagates() && mcp.HasParams(req) {
				// params holds the outgoing params; meta is a copy, so a map
				// that the caller shares is never written.
				params := req.GetParams()
				meta := maps.Clone(params.GetMeta())
				if meta == nil {
					meta = map[string]any{}
				}
				otel.GetTextMapPropagator().Inject(ctx, tracing.MetaCarrier(meta))
				params.SetMeta(meta)
			}
			// res and err hold the upstream answer.
			res, err := next(ctx, method, req)
			switch method {
			case "tools/call", "prompts/get", "resources/read":
				// Caller cancellation says nothing about the upstream. A tool
				// result with isError is still a successful protocol exchange.
				if !errors.Is(err, context.Canceled) && ctx.Err() != context.Canceled {
					m.recordCall(id, req.GetSession(), err != nil)
				}
			}
			if err != nil {
				tracing.SetError(span, err)
			} else if tool, ok := res.(*mcp.CallToolResult); ok && tool.IsError {
				span.SetAttributes(tracing.KeyErrorType.String("_OTHER"))
				span.SetStatus(codes.Error, "The tool result has isError set.")
			}
			return res, err
		}
	}
}

// startConnectSpan starts the span of one connection attempt to a server,
// with the server identity, kind, and revision, and the host of a remote URL.
func startConnectSpan(ctx context.Context, row serverRow) (context.Context, trace.Span) {
	// attrs holds the server facts of the attempt.
	attrs := []attribute.KeyValue{
		tracing.KeyServerKind.String(string(row.spec.Kind)),
		tracing.KeyServerRevision.Int64(row.revision),
	}
	if row.id != "" {
		attrs = append(attrs, tracing.KeyServerID.String(row.id))
	}
	if row.slug != "" {
		attrs = append(attrs, tracing.KeyServerSlug.String(row.slug))
	}
	if row.spec.Remote != nil {
		// u holds the parsed remote URL; only its host and port are recorded.
		if u, err := url.Parse(row.spec.Remote.URL); err == nil && u.Hostname() != "" {
			attrs = append(attrs, semconv.ServerAddress(u.Hostname()))
			if port, perr := strconv.Atoi(u.Port()); perr == nil {
				attrs = append(attrs, semconv.ServerPort(port))
			}
		}
	}
	return tracer().Start(ctx, "upstream.connect", trace.WithAttributes(attrs...))
}

// endConnectSpan ends the span of one connection attempt with the
// negotiated era and protocol version, or with the failure class:
// needs_config, unauthorized, docker_unavailable, or the class of
// tracing.SetError.
func endConnectSpan(span trace.Span, res dialResult, err error) {
	defer span.End()
	if err == nil {
		span.SetAttributes(tracing.KeyEra.String(res.era), tracing.KeyProtocolVersion.String(res.protocolVersion))
		return
	}
	tracing.SetError(span, err)
	// ncfg and unauth classify the failures that the supervisor parks on.
	var ncfg *errNeedsConfig
	var unauth *errUnauthorized
	switch {
	case errors.As(err, &ncfg):
		span.SetAttributes(tracing.KeyErrorType.String("needs_config"))
	case errors.As(err, &unauth):
		span.SetAttributes(tracing.KeyErrorType.String("unauthorized"))
	case docker.Unavailable(err):
		span.SetAttributes(tracing.KeyErrorType.String("docker_unavailable"))
	}
}
