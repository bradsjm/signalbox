// Command echo-mcp is a small MCP test fixture server used by the
// Signalbox integration tests. It speaks stdio or Streamable HTTP, in the
// modern era or restricted to the legacy era. The server itself lives in
// the echoserver package so integration tests can also serve it in-process.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/test/fixtures/echoserver"
)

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
	server := echoserver.New(*era)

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

// serveHTTP serves the fixture over Streamable HTTP with era routing.
func serveHTTP(server *mcp.Server, addr string, path string, era string) error {
	// mux routes only the configured endpoint path.
	mux := http.NewServeMux()
	mux.Handle(path, echoserver.Handler(server, era))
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
