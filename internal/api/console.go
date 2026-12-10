package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
	"signalbox/internal/upstream"
)

// Outcome codes of one console call.
const (
	// consoleOK marks a complete result.
	consoleOK = "ok"
	// consoleToolError marks a tool result with isError.
	consoleToolError = "tool_error"
	// consoleProtocolError marks a JSON-RPC or transport error.
	consoleProtocolError = "protocol_error"
	// consoleTimeout marks a call that exceeded the server call timeout.
	consoleTimeout = "timeout"
	// consoleInputRequired marks a result that asks the client for input.
	consoleInputRequired = "input_required"
)

// ToolCallBody is the body of one direct upstream tool call.
type ToolCallBody struct {
	// Name is the upstream tool name.
	Name string `json:"name" minLength:"1"`
	// Arguments holds the tool arguments; empty sends {}.
	Arguments map[string]any `json:"arguments,omitempty"`
	// InputResponses answers the input requests of the previous result.
	InputResponses map[string]any `json:"inputResponses,omitempty"`
	// RequestState echoes the state of the previous input-required result.
	RequestState string `json:"requestState,omitempty"`
}

// ResourceReadBody is the body of one direct upstream resource read.
type ResourceReadBody struct {
	// URI is the resource URI to read.
	URI string `json:"uri" minLength:"1"`
}

// PromptPreviewBody is the body of one direct upstream prompt request.
type PromptPreviewBody struct {
	// Name is the upstream prompt name.
	Name string `json:"name" minLength:"1"`
	// Arguments holds the prompt arguments.
	Arguments map[string]string `json:"arguments,omitempty"`
}

// ToolCallInput is the tool call request.
type ToolCallInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// Body holds the call.
	Body ToolCallBody
}

// ResourceReadInput is the resource read request.
type ResourceReadInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// Body holds the read.
	Body ResourceReadBody
}

// PromptPreviewInput is the prompt preview request.
type PromptPreviewInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// Body holds the prompt request.
	Body PromptPreviewBody
}

// ConsoleError is the JSON-RPC or transport error of one console call.
type ConsoleError struct {
	// Code is the JSON-RPC error code; zero for transport errors and timeouts.
	Code int64 `json:"code,omitempty"`
	// Message is the error text.
	Message string `json:"message"`
	// Data is the JSON-RPC error data, when the upstream sent any.
	Data any `json:"data,omitempty"`
}

// ConsoleResult is the outcome of one console call.
type ConsoleResult struct {
	// Outcome classifies the call.
	Outcome string `json:"outcome" enum:"ok,tool_error,protocol_error,timeout,input_required"`
	// DurationMs is the wall time of the upstream call.
	DurationMs int64 `json:"durationMs"`
	// Result is the MCP result as the upstream sent it, absent on error.
	Result map[string]any `json:"result,omitempty"`
	// Error is the upstream error, absent on a result.
	Error *ConsoleError `json:"error,omitempty"`
}

// ConsoleOutput wraps one console result.
type ConsoleOutput struct {
	// Body holds the result.
	Body ConsoleResult
}

// registerConsole registers the direct upstream operations of the Try runner.
func (s *service) registerConsole(api huma.API) {
	// errs lists the problem statuses of every console operation.
	errs := []int{http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}
	huma.Register(api, huma.Operation{
		OperationID: "call-server-tool", Method: http.MethodPost, Path: "/servers/{id}/tools/call",
		Summary: "Call one upstream tool directly, without profiles or telemetry", Tags: []string{"servers"},
		Security: authed, Errors: errs,
	}, s.callServerTool)
	huma.Register(api, huma.Operation{
		OperationID: "read-server-resource", Method: http.MethodPost, Path: "/servers/{id}/resources/read",
		Summary: "Read one upstream resource directly", Tags: []string{"servers"},
		Security: authed, Errors: errs,
	}, s.readServerResource)
	huma.Register(api, huma.Operation{
		OperationID: "preview-server-prompt", Method: http.MethodPost, Path: "/servers/{id}/prompts/get",
		Summary: "Get one upstream prompt directly", Tags: []string{"servers"},
		Security: authed, Errors: errs,
	}, s.previewServerPrompt)
}

// consoleTarget returns the live session of a Ready server, its call
// timeout, and whether the upstream is modern.
func (s *service) consoleTarget(ctx context.Context, id string) (*mcp.ClientSession, time.Duration, bool, error) {
	// row holds the stored server for its call timeout.
	row, err := s.Store.GetServer(ctx, id)
	if err != nil {
		return nil, 0, false, notFound(err, "server")
	}
	// sess holds the live upstream session; Session requires Ready.
	sess, ok := s.Upstream.Session(id)
	if !ok {
		return nil, 0, false, huma.Error409Conflict("server is not ready")
	}
	// st holds the supervisor status for the era.
	st, _ := s.Upstream.Status(id)
	// ms holds the server call timeout, or the default setting when zero.
	ms := row.CallTimeoutMs
	if ms <= 0 {
		// raw holds the stored default call timeout text.
		raw, err := s.setting(ctx, store.SettingDefaultCallTimeoutMs, strconv.Itoa(defaultCallTimeoutMs))
		if err != nil {
			return nil, 0, false, err
		}
		// parsed holds the default; a bad value falls back to the built-in default.
		parsed, perr := strconv.Atoi(raw)
		if perr != nil || parsed <= 0 {
			parsed = defaultCallTimeoutMs
		}
		ms = int64(parsed)
	}
	return sess, time.Duration(ms) * time.Millisecond, st.Era == upstream.EraModern, nil
}

// consoleMeta returns the request _meta for a modern upstream: the client
// capabilities that the runner can answer. Legacy upstreams get none.
func consoleMeta(modern bool, elicitation bool) mcp.Meta {
	if !modern {
		return nil
	}
	// caps holds the declared client capabilities.
	caps := map[string]any{}
	if elicitation {
		caps["elicitation"] = map[string]any{"form": map[string]any{}}
	}
	return mcp.Meta{mcp.MetaKeyClientCapabilities: caps}
}

// consoleOutput turns one upstream answer into the console result and logs
// the call without its arguments. An aborted request logs the outcome
// cancelled and returns the context error.
func (s *service) consoleOutput(ctx context.Context, id, kind, name string, start time.Time, timeout time.Duration, res any, err error) (*ConsoleOutput, error) {
	if err != nil && ctx.Err() != nil {
		slog.Info("admin console call", "server_id", id, "kind", kind, "name", name,
			"outcome", "cancelled", "duration_ms", time.Since(start).Milliseconds())
		return nil, ctx.Err()
	}
	// out holds the result under construction.
	out := ConsoleResult{DurationMs: time.Since(start).Milliseconds()}
	// jerr holds the upstream JSON-RPC error, if any.
	var jerr *jsonrpc.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		out.Outcome = consoleTimeout
		out.Error = &ConsoleError{Message: fmt.Sprintf("Server did not respond within %d ms.", timeout.Milliseconds())}
	case errors.As(err, &jerr):
		s.Upstream.MarkActivity(id)
		out.Outcome = consoleProtocolError
		out.Error = &ConsoleError{Code: jerr.Code, Message: jerr.Message}
		if len(jerr.Data) > 0 {
			// data holds the decoded error data; undecodable data stays absent.
			var data any
			if json.Unmarshal(jerr.Data, &data) == nil {
				out.Error.Data = data
			}
		}
	case err != nil:
		out.Outcome = consoleProtocolError
		out.Error = &ConsoleError{Message: err.Error()}
	default:
		s.Upstream.MarkActivity(id)
		// raw holds the wire form of the result.
		raw, merr := json.Marshal(res)
		if merr != nil {
			return nil, merr
		}
		if merr := json.Unmarshal(raw, &out.Result); merr != nil {
			return nil, merr
		}
		switch {
		case out.Result["resultType"] == consoleInputRequired:
			out.Outcome = consoleInputRequired
		case out.Result["isError"] == true:
			out.Outcome = consoleToolError
		default:
			out.Outcome = consoleOK
		}
	}
	slog.Info("admin console call", "server_id", id, "kind", kind, "name", name,
		"outcome", out.Outcome, "duration_ms", out.DurationMs)
	return &ConsoleOutput{Body: out}, nil
}

// trackConsoleCall counts one console call to a server in the gateway
// elicitation bridge until the returned function runs, so a legacy upstream
// elicitation during the call is declined and never reaches a client.
// Without a gateway it counts nothing.
func (s *service) trackConsoleCall(serverID string) func() {
	if s.Gateway == nil {
		return func() {}
	}
	return s.Gateway.TrackDirectCall(serverID)
}

// callServerTool calls one upstream tool directly. Profiles and the tool
// enabled flag do not apply, and telemetry does not record the call.
func (s *service) callServerTool(ctx context.Context, in *ToolCallInput) (*ConsoleOutput, error) {
	// b holds the validated request.
	b := in.Body
	// params holds the upstream call.
	params := &mcp.CallToolParams{Name: b.Name, RequestState: b.RequestState}
	// Empty arguments stay nil so the SDK sends {} instead of null.
	if len(b.Arguments) > 0 {
		params.Arguments = b.Arguments
	}
	if len(b.InputResponses) > 0 {
		// raw holds the responses for typed decoding.
		raw, err := json.Marshal(b.InputResponses)
		if err != nil {
			return nil, fieldError("body.inputResponses", err.Error())
		}
		if err := json.Unmarshal(raw, &params.InputResponses); err != nil {
			return nil, fieldError("body.inputResponses", err.Error())
		}
	}
	sess, timeout, modern, err := s.consoleTarget(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	defer s.trackConsoleCall(in.ID)()
	params.Meta = consoleMeta(modern, true)
	// callCtx bounds the upstream call by the server call timeout.
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// start marks the call start for the duration.
	start := time.Now()
	res, err := sess.CallTool(callCtx, params)
	return s.consoleOutput(ctx, in.ID, "tool", b.Name, start, timeout, res, err)
}

// readServerResource reads one upstream resource directly.
func (s *service) readServerResource(ctx context.Context, in *ResourceReadInput) (*ConsoleOutput, error) {
	sess, timeout, modern, err := s.consoleTarget(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	defer s.trackConsoleCall(in.ID)()
	// callCtx bounds the upstream read by the server call timeout.
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// start marks the read start for the duration.
	start := time.Now()
	res, err := sess.ReadResource(callCtx, &mcp.ReadResourceParams{Meta: consoleMeta(modern, false), URI: in.Body.URI})
	// scheme names the read in the log; the rest of the URI can hold entered template values.
	scheme, _, _ := strings.Cut(in.Body.URI, ":")
	return s.consoleOutput(ctx, in.ID, "resource", scheme, start, timeout, res, err)
}

// previewServerPrompt gets one upstream prompt directly.
func (s *service) previewServerPrompt(ctx context.Context, in *PromptPreviewInput) (*ConsoleOutput, error) {
	sess, timeout, modern, err := s.consoleTarget(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	defer s.trackConsoleCall(in.ID)()
	// callCtx bounds the upstream request by the server call timeout.
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// start marks the request start for the duration.
	start := time.Now()
	res, err := sess.GetPrompt(callCtx, &mcp.GetPromptParams{
		Meta: consoleMeta(modern, false), Name: in.Body.Name, Arguments: in.Body.Arguments,
	})
	return s.consoleOutput(ctx, in.ID, "prompt", in.Body.Name, start, timeout, res, err)
}
