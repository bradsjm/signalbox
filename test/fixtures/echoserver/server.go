// Package echoserver builds the echo-mcp fixture server for in-process use
// by integration tests and by the echo-mcp command, which adds transport
// serving on top. The server exposes the fixed echo tool set, one prompt,
// and two resources that exercise list, call, MRTR, completions, and
// list_changed.
package echoserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// objectSchema is the empty object input schema shared by argument-free tools.
const objectSchema = `{"type":"object"}`

// Instructions is the fixed server instructions text of the fixture, so
// tests can follow it from the upstream to the gateway clients.
const Instructions = "Echo fixture: call echo to check a round trip."

// New creates the fixture server with its tools, prompt, and resources.
// Era selects both eras or legacy-only protocol versions.
func New(era string) *mcp.Server {
	// opts sets the instructions and narrows the supported protocol versions in legacy era mode.
	opts := &mcp.ServerOptions{Instructions: Instructions, CompletionHandler: complete}
	if era == "legacy" {
		opts.SupportedProtocolVersions = []string{"2025-11-25", "2025-06-18"}
	}
	// server is the fixture MCP server under construction.
	server := mcp.NewServer(&mcp.Implementation{Name: "echo-mcp", Version: "0.1.0"}, opts)
	server.AddTool(&mcp.Tool{Name: "echo", Description: "Returns its text argument.", InputSchema: json.RawMessage(objectSchema)}, echoTool)
	server.AddTool(&mcp.Tool{Name: "slow", Description: "Waits ms milliseconds or until cancelled.", InputSchema: json.RawMessage(`{"type":"object","properties":{"ms":{"type":"integer"}}}`)}, slowTool)
	server.AddTool(&mcp.Tool{Name: "progress", Description: "Sends n progress notifications for the request token, if any.", InputSchema: json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}}}`)}, progressTool)
	server.AddTool(&mcp.Tool{Name: "fail", Description: "Returns a tool result with isError.", InputSchema: json.RawMessage(objectSchema)}, failTool)
	server.AddTool(&mcp.Tool{Name: "ask_name", Description: "Asks for a name through elicitation.", InputSchema: json.RawMessage(objectSchema)}, askNameTool)
	server.AddTool(&mcp.Tool{Name: "add_tool", Description: "Adds a tool named by its name argument at runtime.", InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`)}, addToolHandler(server))
	server.AddPrompt(&mcp.Prompt{Name: "greeting", Description: "Greets a person.", Arguments: []*mcp.PromptArgument{{Name: "who", Description: "Who to greet.", Required: true}}}, greetingPrompt)
	server.AddResource(&mcp.Resource{Name: "info", URI: "echo://info", Description: "Static fixture info.", MIMEType: "text/plain"}, infoResource)
	server.AddResourceTemplate(&mcp.ResourceTemplate{Name: "item", URITemplate: "echo://item/{id}", Description: "Fixture item by id.", MIMEType: "text/plain"}, itemResource)
	return server
}

// Handler routes one endpoint path to the modern stateless handler or the
// legacy session handler from the MCP-Protocol-Version header.
func Handler(server *mcp.Server, era string) http.Handler {
	// modern serves 2026-07-28 requests without sessions.
	modern := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	// legacy serves 2025-11-25 and earlier requests with sessions.
	legacy := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	// router picks the handler from the MCP-Protocol-Version header.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if era == "both" && r.Method == http.MethodPost && r.Header.Get("MCP-Protocol-Version") >= "2026-07-28" {
			modern.ServeHTTP(w, r)
			return
		}
		legacy.ServeHTTP(w, r)
	})
}

// textResult builds a single-text tool result.
func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// echoTool returns its text argument unchanged.
func echoTool(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// args holds the raw tool arguments for text extraction.
	var args struct {
		// Text is the echoed value.
		Text string `json:"text"`
	}
	if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
		return nil, err
	}
	return textResult(args.Text), nil
}

// slowTool waits ms milliseconds or until the request is cancelled.
func slowTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// args holds the raw tool arguments for the wait duration.
	var args struct {
		// Ms is the wait duration in milliseconds.
		Ms int `json:"ms"`
	}
	if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
		return nil, err
	}
	// timer bounds the artificial wait.
	timer := time.NewTimer(time.Duration(args.Ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return textResult("slow done"), nil
	}
}

// progressPace spaces progress notifications so a concurrent canceller
// reliably lands mid-call. It paces emission, not state waiting.
const progressPace = 10 * time.Millisecond

// progressTool sends n progress notifications for the request progress
// token and reports how many it sent. Without a token it sends none.
func progressTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// args holds the raw tool arguments for the notification count.
	var args struct {
		// N is the number of progress notifications to send.
		N int `json:"n"`
	}
	if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
		return nil, err
	}
	// tok holds the request progress token, if the client sent one.
	tok := req.Params.GetProgressToken()
	if tok == nil {
		return textResult("no token"), nil
	}
	// i counts the sent notifications.
	for i := range args.N {
		// notifyErr reports the progress send failure.
		if notifyErr := req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
			ProgressToken: tok, Progress: float64(i + 1), Total: float64(args.N), Message: fmt.Sprintf("p%d", i),
		}); notifyErr != nil {
			return nil, notifyErr
		}
		// pace holds the emission gap so cancellation lands mid-call.
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(progressPace):
		}
	}
	return textResult(fmt.Sprintf("sent %d", args.N)), nil
}

// failTool returns a tool result flagged with isError.
func failTool(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "fail tool failed"}}, IsError: true}, nil
}

// askNameTool asks for a name through elicitation on retry it greets the name.
func askNameTool(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if len(req.Params.InputResponses) > 0 {
		// answer holds the elicitation response for the name request.
		answer, _ := req.Params.InputResponses["name"].(*mcp.ElicitResult)
		if answer == nil {
			return nil, fmt.Errorf("ask_name: missing name response")
		}
		// name holds the elicited person name.
		name, _ := answer.Content["name"].(string)
		return textResult("Hello " + name), nil
	}
	// caps holds the downstream client capabilities for this request.
	caps := req.ClientCapabilities()
	if caps == nil || caps.Elicitation == nil {
		return textResult("no elicitation"), nil
	}
	return &mcp.CallToolResult{
		InputRequests: mcp.InputRequestMap{"name": &mcp.ElicitParams{
			Message:         "What is your name?",
			RequestedSchema: &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{"name": {Type: "string"}}},
		}},
		RequestState: "ask-name-1",
	}, nil
}

// addToolHandler returns the handler that adds one tool at runtime.
func addToolHandler(server *mcp.Server) mcp.ToolHandler {
	return func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// args holds the raw tool arguments with the new tool name.
		var args struct {
			// Name is the tool name to add.
			Name string `json:"name"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if strings.TrimSpace(args.Name) == "" {
			return nil, fmt.Errorf("add_tool: name is required")
		}
		// name holds the validated new tool name captured by the closure.
		name := args.Name
		server.AddTool(&mcp.Tool{Name: name, Description: "Added at runtime by add_tool.", InputSchema: json.RawMessage(objectSchema)},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return textResult("hello from " + name), nil
			})
		return textResult("added " + name), nil
	}
}

// greetingPrompt renders a greeting for the who argument.
func greetingPrompt(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	return &mcp.GetPromptResult{
		Description: "Greets a person.",
		Messages: []*mcp.PromptMessage{{
			Role:    "user",
			Content: &mcp.TextContent{Text: "Hello " + req.Params.Arguments["who"]},
		}},
	}, nil
}

// complete completes the greeting prompt argument who and the id variable
// of the echo://item/{id} template from fixed values with the typed prefix.
func complete(_ context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
	// values holds the candidate values of the reference argument.
	var values []string
	// ref holds the prompt or resource reference.
	ref := req.Params.Ref
	switch {
	case ref.Type == "ref/prompt" && ref.Name == "greeting" && req.Params.Argument.Name == "who":
		values = []string{"alice", "bob", "carol"}
	case ref.Type == "ref/resource" && ref.URI == "echo://item/{id}" && req.Params.Argument.Name == "id":
		values = []string{"1", "2", "3"}
	}
	// out holds the values with the typed prefix.
	out := []string{}
	// v holds one candidate for the prefix check.
	for _, v := range values {
		if strings.HasPrefix(v, req.Params.Argument.Value) {
			out = append(out, v)
		}
	}
	return &mcp.CompleteResult{Completion: mcp.CompletionResultDetails{Values: out, Total: len(out)}}, nil
}

// infoResource reads the static echo://info resource text.
func infoResource(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/plain", Text: "echo info"}},
	}, nil
}

// itemResource reads the echo://item/{id} template match for the request URI.
func itemResource(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/plain", Text: "item " + req.Params.URI}},
	}, nil
}
