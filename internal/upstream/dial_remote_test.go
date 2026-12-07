// Contract: a remote server in transport "auto" connects over Streamable
// HTTP when the server speaks it and falls back to legacy HTTP+SSE when it
// does not; an explicit streamable-http transport never falls back.
// Defect: auto never tried SSE, so every legacy SSE-only server failed to
// connect.
// No stronger test covers this: the 401 test only covers the NeedsAuth
// classification, never a successful connect.
package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestDialRemoteAutoFallsBackToSSE dials a Streamable HTTP server, an
// SSE-only server, and an SSE-only server with a streamable-only transport.
func TestDialRemoteAutoFallsBackToSSE(t *testing.T) {
	// newServer builds an empty MCP server for the handlers.
	newServer := func() *mcp.Server {
		return mcp.NewServer(&mcp.Implementation{Name: "remote-target", Version: "1"}, nil)
	}
	// streamable serves Streamable HTTP only.
	streamable := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return newServer() }, nil))
	defer streamable.Close()
	// sseOnly serves legacy HTTP+SSE only.
	sseOnly := httptest.NewServer(mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return newServer() }, nil))
	defer sseOnly.Close()
	// cases holds the endpoint, transport mode, and whether the dial connects.
	cases := []struct {
		// name identifies the case.
		name string
		// url is the remote endpoint.
		url string
		// transport is the configured transport mode.
		transport string
		// wantErr reports whether the dial must fail.
		wantErr bool
	}{
		{name: "auto streamable", url: streamable.URL, transport: TransportAuto},
		{name: "auto sse only", url: sseOnly.URL, transport: TransportAuto},
		{name: "streamable-http sse only", url: sseOnly.URL, transport: TransportStreamableHTTP, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// fx holds a manager for the dial constructor.
			fx := newTestFixture(t)
			// runCtx bounds manager-owned contexts for the direct dial.
			runCtx, stopManager := context.WithCancel(context.Background())
			defer stopManager()
			fx.manager.runCtx = runCtx
			// ctx bounds the dial.
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			// row holds a remote server for the endpoint.
			row := serverRow{id: "s1", slug: "remote", spec: ServerSpec{
				Kind:   KindRemote,
				Remote: &RemoteSource{URL: tc.url, Transport: tc.transport, Auth: RemoteAuth{Type: AuthTypeNone}},
			}}
			// res holds the dial outcome.
			res, err := fx.manager.dialRemote(ctx, row, &supervisor{})
			if (err != nil) != tc.wantErr {
				t.Fatalf("dialRemote() error = %v, wantErr %v", err, tc.wantErr)
			}
			if err == nil {
				res.cleanup(ctx)
			}
		})
	}
}
