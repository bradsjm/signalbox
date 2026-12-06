// Command echo-mcp is a small MCP test fixture server used by the
// Signalbox integration tests. It speaks stdio or Streamable HTTP, in the
// modern era or restricted to the legacy era, and exposes a fixed set of
// tools, one prompt, and two resources that exercise list, call, MRTR,
// and list_changed behavior.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// objectSchema is the empty object input schema shared by argument-free tools.
const objectSchema = `{"type":"object"}`

// main parses flags, builds the server, and serves one transport.
func main() {
	// transport selects the stdio or Streamable HTTP serving mode.
	transport := flag.String("transport", "stdio", "transport: stdio|http")
	// addr is the listen address for http transport.
	addr := flag.String("addr", ":8080", "listen address for http transport")
	// path is the HTTP endpoint path for http transport.
	path := flag.String("path", "/mcp", "HTTP endpoint path for http transport")
	// era selects both eras or legacy-only protocol versions.
	era := flag.String("era", "both", "era: both|legacy")
	flag.Parse()

	// server holds the fixture MCP server shared by both transports.
	server := buildServer(*era)

	// err reports the serving outcome for the selected transport.
	var err error
	switch *transport {
	case "stdio":
		fmt.Fprintln(os.Stderr, "echo-mcp ready")
		err = server.Run(context.Background(), &mcp.StdioTransport{})
	case "http":
		err = serveHTTP(server, *addr, *path, *era)
	default:
		err = fmt.Errorf("unknown transport %q: want stdio|http", *transport)
	}
	if err != nil {
		log.Fatalf("echo-mcp: %v", err)
	}
}

// buildServer creates the fixture server with its tools, prompt, and resources.
func buildServer(era string) *mcp.Server {
	// opts narrows the supported protocol versions in legacy era mode.
	var opts *mcp.ServerOptions
	if era == "legacy" {
		opts = &mcp.ServerOptions{SupportedProtocolVersions: []string{"2025-11-25", "2025-06-18"}}
	}
	// server is the fixture MCP server under construction.
	server := mcp.NewServer(&mcp.Implementation{Name: "echo-mcp", Version: "0.1.0"}, opts)
	server.AddTool(&mcp.Tool{Name: "echo", Description: "Returns its text argument.", InputSchema: json.RawMessage(objectSchema)}, echoTool)
	server.AddTool(&mcp.Tool{Name: "slow", Description: "Waits ms milliseconds or until cancelled.", InputSchema: json.RawMessage(`{"type":"object","properties":{"ms":{"type":"integer"}}}`)}, slowTool)
	server.AddTool(&mcp.Tool{Name: "fail", Description: "Returns a tool result with isError.", InputSchema: json.RawMessage(objectSchema)}, failTool)
	server.AddTool(&mcp.Tool{Name: "ask_name", Description: "Asks for a name through elicitation.", InputSchema: json.RawMessage(objectSchema)}, askNameTool)
	server.AddTool(&mcp.Tool{Name: "add_tool", Description: "Adds a tool named by its name argument at runtime.", InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`)}, addToolHandler(server))
	server.AddPrompt(&mcp.Prompt{Name: "greeting", Description: "Greets a person.", Arguments: []*mcp.PromptArgument{{Name: "who", Description: "Who to greet.", Required: true}}}, greetingPrompt)
	server.AddResource(&mcp.Resource{Name: "info", URI: "echo://info", Description: "Static fixture info.", MIMEType: "text/plain"}, infoResource)
	server.AddResourceTemplate(&mcp.ResourceTemplate{Name: "item", URITemplate: "echo://item/{id}", Description: "Fixture item by id.", MIMEType: "text/plain"}, itemResource)
	return server
}

// serveHTTP serves the fixture over Streamable HTTP with era routing.
func serveHTTP(server *mcp.Server, addr string, path string, era string) error {
	// modern serves 2026-07-28 requests without sessions.
	modern := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	// legacy serves 2025-11-25 and earlier requests with sessions.
	legacy := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	// router picks the handler from the MCP-Protocol-Version header.
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if era == "both" && r.Method == http.MethodPost && r.Header.Get("MCP-Protocol-Version") >= "2026-07-28" {
			modern.ServeHTTP(w, r)
			return
		}
		legacy.ServeHTTP(w, r)
	})
	// mux routes only the configured endpoint path.
	mux := http.NewServeMux()
	mux.Handle(path, router)
	// listener holds the bound TCP socket established before the ready marker.
	// listenErr reports the bind failure before the server announces readiness.
	listener, listenErr := net.Listen("tcp", addr)
	if listenErr != nil {
		return listenErr
	}
	fmt.Fprintln(os.Stderr, "echo-mcp ready")
	log.Printf("echo-mcp: listening on %s%s (era %s)", addr, path, era)
	return http.Serve(listener, mux)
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
