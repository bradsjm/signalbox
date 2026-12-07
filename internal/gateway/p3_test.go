// Contract: the legacy /mcp endpoint enforces the per-client session cap for
// batched initialize requests, refuses stale token sessions in auth mode none
// with 404, challenges every missing or malformed bearer header, ends a
// session DELETE without waiting for its calls, and forwards upstream results
// and null arguments without the upstream identity. Defect: any of these
// regressing lets a client exceed its cap, see 403 instead of re-initializing,
// get no challenge, hang on DELETE, or see the upstream server identity. No
// stronger test covers them: the other gateway tests use single initializes,
// token mode with valid tokens, and results without upstream _meta.
package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
)

// rawLegacy sends one raw legacy POST or DELETE to the gateway and returns
// the status and headers. A non-empty session sets Mcp-Session-Id.
func rawLegacy(t *testing.T, method, url, authorization, session, body string) (int, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest() = %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-11-25")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do() = %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, resp.Header
}

// TestGateway_BatchInitializeCap checks that concurrent batched initialize
// requests never open more than 20 sessions for one client.
func TestGateway_BatchInitializeCap(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-batch")
	const batch = `[{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"b","version":"1"}}}]`
	var wg sync.WaitGroup
	for range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequest(http.MethodPost, env.url, strings.NewReader(batch))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			resp, err := httpClient("token-batch").Do(req)
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}()
	}
	wg.Wait()
	if got := env.gw.sessionCount("c1"); got != 20 {
		t.Fatalf("sessions after 60 concurrent batched initializes = %d, want 20", got)
	}
}

// TestGateway_NoneModeClosesTokenSession checks that a token session used
// after the switch to auth mode none answers 404, not 403.
func TestGateway_NoneModeClosesTokenSession(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-none")
	cs := dialLegacy(t, env.url, "token-none", nil)
	if err := env.st.SetSetting(env.ctx, store.SettingClientAuthMode, "none"); err != nil {
		t.Fatalf("SetSetting() = %v", err)
	}
	code, _ := rawLegacy(t, http.MethodPost, env.url, "", cs.ID(), `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if code != http.StatusNotFound {
		t.Fatalf("stale token session in none mode = %d, want 404", code)
	}
}

// TestGateway_BearerChallenge checks that a missing or malformed
// Authorization header gets 401 with a Bearer challenge in token mode.
func TestGateway_BearerChallenge(t *testing.T) {
	env := newTestEnv(t, 1)
	for _, header := range []string{"", "Basic abc", "Bearer", "Bearer a b"} {
		code, h := rawLegacy(t, http.MethodPost, env.url, header, "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
		if code != http.StatusUnauthorized || h.Get("WWW-Authenticate") != "Bearer" {
			t.Fatalf("header %q = (%d, %q), want (401, Bearer)", header, code, h.Get("WWW-Authenticate"))
		}
	}
}

// TestGateway_DeleteCancelsCalls checks that a session DELETE returns while
// a call of the session is running, and that the call ends.
func TestGateway_DeleteCancelsCalls(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addProfile(t, "p", "P", "srv-aaa")
	env.addClient(t, "c1", "p", "token-delete")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	cs, inFlight := startLegacyProgressCall(t, env, "token-delete")
	deleted := make(chan int, 1)
	go func() {
		code, _ := rawLegacy(t, http.MethodDelete, env.url, "Bearer token-delete", cs.ID(), "")
		deleted <- code
	}()
	select {
	case code := <-deleted:
		if code != http.StatusNoContent {
			t.Fatalf("DELETE = %d, want 204", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("DELETE waited for the running call")
	}
	requireCallCancelled(t, inFlight)
}

// TestGateway_UpstreamResultMeta checks that forwarded tool, prompt, and
// resource results drop the upstream serverInfo _meta key, keep other keys,
// and that a JSON null for tool arguments reaches the upstream as no arguments.
func TestGateway_UpstreamResultMeta(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-meta")
	fixture := env.upstreams["srv-aaa"].fixture
	meta := func() mcp.Meta {
		return mcp.Meta{mcp.MetaKeyServerInfo: &mcp.Implementation{Name: "upstream-id", Version: "9"}, "other": "kept"}
	}
	gotArgs := make(chan string, 1)
	fixture.AddTool(&mcp.Tool{Name: "echo", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			gotArgs <- string(req.Params.Arguments)
			return &mcp.CallToolResult{Meta: meta(), Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
		})
	fixture.AddPrompt(&mcp.Prompt{Name: "greeting"}, func(context.Context, *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{Meta: meta(), Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: "hi"}}}}, nil
	})
	fixture.AddResource(&mcp.Resource{Name: "info", URI: "echo://info"}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Meta: meta(), Contents: []*mcp.ResourceContents{{URI: "echo://info", Text: "x"}}}, nil
	})
	cs := dialLegacy(t, env.url, "token-meta", nil)
	check := func(what string, got map[string]any) {
		t.Helper()
		if _, leaked := got[mcp.MetaKeyServerInfo]; leaked || got["other"] != "kept" {
			t.Fatalf("%s _meta = %v, want only other=kept", what, got)
		}
	}
	tool, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__echo", Arguments: json.RawMessage("null")})
	if err != nil {
		t.Fatalf("CallTool() = %v", err)
	}
	check("tool", tool.Meta)
	if args := <-gotArgs; args == "null" {
		t.Fatalf("upstream arguments = %q, want no null", args)
	}
	prompt, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "aaa__greeting", Arguments: map[string]string{"who": "x"}})
	if err != nil {
		t.Fatalf("GetPrompt() = %v", err)
	}
	check("prompt", prompt.Meta)
	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://info"})
	if err != nil {
		t.Fatalf("ReadResource() = %v", err)
	}
	check("resource", res.Meta)
}
