// Contract: tearing down a remote session returns when the teardown context
// ends, even while a forwarded call on that session is still running.
// Defect: the SDK's Close waits for every in-flight call, so a restart,
// disable, or health-check restart blocked the supervisor until the last
// call timed out (120 s by default).
// No stronger test covers this: the other dial tests tear down idle sessions.
package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRemoteTeardownDoesNotWaitForCalls(t *testing.T) {
	// entered is closed when the upstream tool starts; release ends it.
	entered, release := make(chan struct{}), make(chan struct{})
	// server holds one tool that blocks until the test releases it.
	server := mcp.NewServer(&mcp.Implementation{Name: "slow", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "wait"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return &mcp.CallToolResult{}, nil, nil
	})
	// upstream serves the blocking tool over Streamable HTTP.
	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	defer upstream.Close()
	// The release runs before upstream.Close, which waits for open requests.
	defer close(release)
	fx := newTestFixture(t)
	// runCtx bounds manager-owned contexts for the direct dial.
	runCtx, stopManager := context.WithCancel(context.Background())
	defer stopManager()
	fx.manager.runCtx = runCtx
	// row holds a remote server for the endpoint.
	row := serverRow{id: "s1", slug: "remote", spec: ServerSpec{
		Kind:   KindRemote,
		Remote: &RemoteSource{URL: upstream.URL, Transport: TransportStreamableHTTP, Auth: RemoteAuth{Type: AuthTypeNone}},
	}}
	// res holds the connected session.
	res, err := fx.manager.dialRemote(context.Background(), row, &supervisor{})
	if err != nil {
		t.Fatalf("dialRemote() = %v", err)
	}
	go func() {
		_, _ = res.session.CallTool(context.Background(), &mcp.CallToolParams{Name: "wait"})
	}()
	<-entered
	// teardownCtx is already ended, so a bounded cleanup returns at once.
	teardownCtx, cancel := context.WithCancel(context.Background())
	cancel()
	// returned is closed when the cleanup returns.
	returned := make(chan struct{})
	go func() {
		res.cleanup(teardownCtx)
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup still waits for the in-flight call")
	}
}
