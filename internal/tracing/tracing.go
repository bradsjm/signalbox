// Package tracing owns the optional OpenTelemetry trace export: the tracer
// provider set up from the standard OTEL_* environment variables, the W3C
// propagation through MCP params._meta, the MCP span attributes that the
// gateway and upstream packages share, and the trace IDs in log lines. It
// imports no internal package. Without an OTLP endpoint, the global
// OpenTelemetry API stays a no-op, so the instrumented code exports nothing.
package tracing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
)

// Attribute keys of the MCP semantic conventions (OpenTelemetry GenAI
// conventions, status Development) and of the Signalbox span facts.
const (
	// KeyMethod is the MCP method of a request or notification.
	KeyMethod = attribute.Key("mcp.method.name")
	// KeyProtocolVersion is the MCP protocol version of the request.
	KeyProtocolVersion = attribute.Key("mcp.protocol.version")
	// KeySessionID is the MCP session ID of a legacy session.
	KeySessionID = attribute.Key("mcp.session.id")
	// KeyResourceURI is the URI of a resource request.
	KeyResourceURI = attribute.Key("mcp.resource.uri")
	// KeyToolName is the name of the called tool.
	KeyToolName = attribute.Key("gen_ai.tool.name")
	// KeyPromptName is the name of the requested prompt.
	KeyPromptName = attribute.Key("gen_ai.prompt.name")
	// KeyOperation is the GenAI operation; execute_tool for tools/call.
	KeyOperation = attribute.Key("gen_ai.operation.name")
	// KeyRequestID is the JSON-RPC ID of a downstream request.
	KeyRequestID = attribute.Key("jsonrpc.request.id")
	// KeyStatusCode is the JSON-RPC error code of a failed request.
	KeyStatusCode = attribute.Key("rpc.status_code")
	// KeyErrorType is the low-cardinality class of a failure.
	KeyErrorType = attribute.Key("error.type")
	// KeyToolArguments holds the tool arguments as JSON while payload capture is on.
	KeyToolArguments = attribute.Key("gen_ai.tool.call.arguments")
	// KeyToolResult holds the tool result as JSON while payload capture is on.
	KeyToolResult = attribute.Key("gen_ai.tool.call.result")
	// KeyCallArguments holds prompt arguments or the resource URI as JSON while payload capture is on.
	KeyCallArguments = attribute.Key("signalbox.call.arguments")
	// KeyCallResult holds the prompt or resource result as JSON while payload capture is on.
	KeyCallResult = attribute.Key("signalbox.call.result")
	// KeyPayloadTruncated reports a captured part cut at the payload limit.
	KeyPayloadTruncated = attribute.Key("signalbox.call.payload_truncated")
	// KeyOutcome is the call record outcome, for example ok, timeout, or denied.
	KeyOutcome = attribute.Key("signalbox.call.outcome")
	// KeyClientID is the ID of the downstream client.
	KeyClientID = attribute.Key("signalbox.client.id")
	// KeyAgentName is the clientInfo name of the downstream agent.
	KeyAgentName = attribute.Key("signalbox.agent.name")
	// KeyAgentVersion is the clientInfo version of the downstream agent.
	KeyAgentVersion = attribute.Key("signalbox.agent.version")
	// KeyEra is modern or legacy.
	KeyEra = attribute.Key("signalbox.era")
	// KeyProfileID is the ID of the profile that serves the client.
	KeyProfileID = attribute.Key("signalbox.profile.id")
	// KeyServerID is the ID of the upstream server, or signalbox for the built-in tools.
	KeyServerID = attribute.Key("signalbox.server.id")
	// KeyServerSlug is the slug of the upstream server.
	KeyServerSlug = attribute.Key("signalbox.server.slug")
	// KeyServerKind is the kind of the upstream server, for example remote.
	KeyServerKind = attribute.Key("signalbox.server.kind")
	// KeyServerRevision is the configuration revision of the upstream server.
	KeyServerRevision = attribute.Key("signalbox.server.revision")
)

// Setup installs the global tracer provider and the W3C trace context and
// baggage propagators when the environment names an OTLP endpoint
// (OTEL_EXPORTER_OTLP_ENDPOINT or OTEL_EXPORTER_OTLP_TRACES_ENDPOINT). It
// reports false and installs nothing when OTEL_SDK_DISABLED is true,
// OTEL_TRACES_EXPORTER is none, or no endpoint is set. The exporter, the
// sampler, the batch processor, and the resource read their other standard
// OTEL_* variables. The returned function flushes and stops the provider.
func Setup(ctx context.Context, version, instanceID string) (func(context.Context) error, bool, error) {
	// noop is the shutdown function when tracing is off.
	noop := func(context.Context) error { return nil }
	if strings.EqualFold(strings.TrimSpace(os.Getenv("OTEL_SDK_DISABLED")), "true") {
		return noop, false, nil
	}
	switch exporter := strings.TrimSpace(os.Getenv("OTEL_TRACES_EXPORTER")); exporter {
	case "", "otlp":
	case "none":
		return noop, false, nil
	default:
		return nil, false, fmt.Errorf("OTEL_TRACES_EXPORTER %q is not supported: use otlp or none", exporter)
	}
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" && os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" {
		return noop, false, nil
	}
	// protocol selects the OTLP wire protocol; the traces variable wins.
	protocol := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"))
	if protocol == "" {
		protocol = strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL"))
	}
	if protocol != "" && protocol != "http/protobuf" {
		return nil, false, fmt.Errorf("OTLP protocol %q is not supported: use http/protobuf", protocol)
	}
	// exp sends finished spans to the collector over OTLP/HTTP.
	exp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("create OTLP trace exporter: %w", err)
	}
	// res names this process; OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES
	// override the defaults because the environment detector runs last.
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName("signalbox"),
			semconv.ServiceVersion(version),
			semconv.ServiceInstanceID(instanceID),
		),
		resource.WithFromEnv(),
	)
	if err != nil {
		_ = exp.Shutdown(ctx)
		return nil, false, fmt.Errorf("build OpenTelemetry resource: %w", err)
	}
	// tp batches spans to the exporter with the sampler from OTEL_TRACES_SAMPLER.
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		slog.Warn("opentelemetry export failed", "error", err)
	}))
	return tp.Shutdown, true, nil
}

// MetaCarrier adapts an MCP params._meta map to the OpenTelemetry
// propagators. The trace keys traceparent, tracestate, and baggage are
// unprefixed, as SEP-414 and the MCP semantic conventions define.
type MetaCarrier map[string]any

// Get returns the string value of one key, or empty.
func (c MetaCarrier) Get(key string) string {
	// v holds the string value; other types count as absent.
	v, _ := c[key].(string)
	return v
}

// Set stores one string value.
func (c MetaCarrier) Set(key, value string) {
	c[key] = value
}

// Keys returns the keys with string values.
func (c MetaCarrier) Keys() []string {
	// keys collects the string-valued keys.
	keys := make([]string, 0, len(c))
	// k and v hold one _meta entry.
	for k, v := range c {
		if _, ok := v.(string); ok {
			keys = append(keys, k)
		}
	}
	return keys
}

// Propagates reports whether a propagator is installed, so callers can skip
// the _meta copy that injection needs while tracing is off.
func Propagates() bool {
	return len(otel.GetTextMapPropagator().Fields()) > 0
}

// Target returns the span name and target attributes of one MCP request
// per the MCP semantic conventions: "{method} {tool or prompt}" for
// tools/call and prompts/get, and the method alone otherwise. A resource
// URI is an attribute only, because it would make span names unbounded.
func Target(method string, req mcp.Request) (string, []attribute.KeyValue) {
	// attrs starts with the method of the request.
	attrs := []attribute.KeyValue{KeyMethod.String(method)}
	if !mcp.HasParams(req) {
		return method, attrs
	}
	switch p := req.GetParams().(type) {
	case *mcp.CallToolParams:
		return method + " " + p.Name, append(attrs, KeyToolName.String(p.Name), KeyOperation.String("execute_tool"))
	case *mcp.CallToolParamsRaw:
		// A server receives tools/call params with raw arguments.
		return method + " " + p.Name, append(attrs, KeyToolName.String(p.Name), KeyOperation.String("execute_tool"))
	case *mcp.GetPromptParams:
		return method + " " + p.Name, append(attrs, KeyPromptName.String(p.Name))
	case *mcp.ReadResourceParams:
		return method, append(attrs, KeyResourceURI.String(p.URI))
	case *mcp.SubscribeParams:
		return method, append(attrs, KeyResourceURI.String(p.URI))
	case *mcp.UnsubscribeParams:
		return method, append(attrs, KeyResourceURI.String(p.URI))
	}
	return method, attrs
}

// SetError marks one span failed with the low-cardinality error.type of
// err: the JSON-RPC code (also set as rpc.status_code), timeout, cancelled,
// or _OTHER. The status description is the JSON-RPC message or the error text.
func SetError(span trace.Span, err error) {
	// jerr holds a JSON-RPC error for its code and message.
	var jerr *jsonrpc.Error
	switch {
	case errors.As(err, &jerr):
		// code holds the JSON-RPC code as text.
		code := strconv.FormatInt(jerr.Code, 10)
		span.SetAttributes(KeyErrorType.String(code), KeyStatusCode.String(code))
		span.SetStatus(codes.Error, jerr.Message)
		return
	case errors.Is(err, context.DeadlineExceeded):
		span.SetAttributes(KeyErrorType.String("timeout"))
	case errors.Is(err, context.Canceled):
		span.SetAttributes(KeyErrorType.String("cancelled"))
	default:
		span.SetAttributes(KeyErrorType.String("_OTHER"))
	}
	span.SetStatus(codes.Error, err.Error())
}

// NewLogHandler wraps h so that each record logged with a context that holds
// a valid span gets the trace_id and span_id attributes.
func NewLogHandler(h slog.Handler) slog.Handler {
	return logHandler{Handler: h}
}

// logHandler adds the span identity of the record context to each record.
type logHandler struct {
	slog.Handler
}

// Handle adds trace_id and span_id when ctx holds a valid span.
func (h logHandler) Handle(ctx context.Context, r slog.Record) error {
	// sc holds the span identity of the log call context.
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r = r.Clone()
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

// WithAttrs keeps the trace wrapper around the derived handler.
func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{Handler: h.Handler.WithAttrs(attrs)}
}

// WithGroup keeps the trace wrapper around the derived handler.
func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{Handler: h.Handler.WithGroup(name)}
}
