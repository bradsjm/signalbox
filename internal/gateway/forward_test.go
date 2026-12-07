// Contract: the gateway forwards one downstream call to its upstream without
// changing its meaning: it accepts a same-host reverse proxy Host header,
// returns each downstream read its own copy of a cached upstream resource
// result, relays progress tokens for prompts and resources, sends omitted
// tool arguments as an empty object, declares roots to a modern upstream only
// when the client declared them, and passes upstream load shedding through
// without a sealed state.
// Defect: a 403 behind a reverse proxy; a data race or crash on a shared
// cached result; silent progress loss; "arguments":null rejected by a strict
// upstream; every client claimed to support roots; load shedding retried ten
// times instead of reported as busy.
// No stronger test covers it: the other gateway tests read static fixture
// results from loopback Host headers, send tool arguments through the SDK
// client, and never serve a cacheable or load-shedding upstream result.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// modernCallBody builds one modern tools/call request without arguments.
func modernCallBody(method, params string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{` + params +
		`"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"raw","version":"1"},` +
		`"io.modelcontextprotocol/clientCapabilities":{}}}}`
}

// newModernRequest builds one authenticated modern POST request for method.
func newModernRequest(t *testing.T, url, token, method, body string) *http.Request {
	t.Helper()
	// req holds the POST request with the modern protocol headers.
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest() = %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	return req
}

// TestGateway_ReverseProxyHost checks that a loopback connection with a
// public Host header, as a same-host reverse proxy sends, is served.
func TestGateway_ReverseProxyHost(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-proxy")
	// req arrives from 127.0.0.1 with the public host name.
	req := newModernRequest(t, "http://gw.example.com/mcp", "token-proxy", "tools/list", modernCallBody("tools/list", ""))
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey,
		&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080}))
	// rec records the gateway response.
	rec := httptest.NewRecorder()
	env.gw.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
}

// TestGateway_ReadResourceCacheNotShared checks that two reads of one
// cacheable upstream resource return separate results. The SDK client hands
// every caller within the TTL the same cached pointer, and the downstream
// server annotates the result it gets, so a shared result is a data race
// between concurrent reads.
func TestGateway_ReadResourceCacheNotShared(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	// the upstream marks each resource read cacheable for a minute.
	env.upstreams["srv-aaa"].fixture.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if r, ok := res.(*mcp.ReadResourceResult); ok && err == nil {
				r.TTLMs = 60000
			}
			return res, err
		}
	})
	// read runs the resource handler of the upstream for one downstream read.
	read := func() *mcp.ReadResourceResult {
		// res holds the handler result.
		res, err := env.gw.makeResourceHandler("srv-aaa")(context.Background(),
			&mcp.ReadResourceRequest{Params: &mcp.ReadResourceParams{URI: "echo://info"}})
		if err != nil {
			t.Fatalf("read = %v", err)
		}
		return res
	}
	// first fills the upstream client cache; second is served from it.
	first, second := read(), read()
	if first == second || first.Contents[0] == second.Contents[0] {
		t.Fatalf("two reads returned the same result pointer")
	}
	// the downstream server writes into Meta, so each read needs its own map.
	first.Meta["marker"] = true
	if _, shared := second.Meta["marker"]; shared {
		t.Fatalf("two reads share one Meta map")
	}
	if second.TTLMs != 60000 || second.Contents[0].Text != "echo info" || second.Contents[0].URI != "echo://info" {
		t.Fatalf("copy lost a field: ttl %d content %+v", second.TTLMs, second.Contents[0])
	}
}

// progressUpstream makes the upstream send one progress notification, with
// the request progress token, before it handles the given method. It then
// holds the call until release closes, so the gateway route stays open
// until the test has seen the relayed notification.
func progressUpstream(fixture *mcp.Server, method string, release <-chan struct{}) {
	fixture.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, got string, req mcp.Request) (mcp.Result, error) {
			if got == method {
				// tok holds the progress token the gateway sent upstream.
				tok := req.GetParams().GetMeta()["progressToken"]
				if tok != nil {
					// ss holds the upstream session that sends the notification.
					ss := req.GetSession().(*mcp.ServerSession)
					_ = ss.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: tok, Progress: 1, Total: 1, Message: "up"})
					select {
					case <-release:
					case <-ctx.Done():
					}
				}
			}
			return next(ctx, got, req)
		}
	})
}

// TestGateway_ProgressRelayPromptResource checks that a downstream prompt
// and resource request with a progress token receives the upstream progress.
func TestGateway_ProgressRelayPromptResource(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-pr")
	// releasePrompt and releaseRead let the held upstream calls finish.
	releasePrompt := make(chan struct{})
	releaseRead := make(chan struct{})
	progressUpstream(env.upstreams["srv-aaa"].fixture, "prompts/get", releasePrompt)
	progressUpstream(env.upstreams["srv-aaa"].fixture, "resources/read", releaseRead)
	// ch collects the progress of the downstream client.
	ch := make(chan progressNote, 4)
	cs := dialModern(t, env.url, "token-pr", progressOpts(ch))
	// promptParams carries the downstream progress token 9.
	promptParams := &mcp.GetPromptParams{Name: "aaa__greeting", Arguments: map[string]string{"who": "Ada"}}
	promptParams.SetProgressToken(int64(9))
	// promptDone carries the prompt call outcome.
	promptDone := make(chan error, 1)
	go func() {
		_, err := cs.GetPrompt(context.Background(), promptParams)
		promptDone <- err
	}()
	// note holds the relayed prompt progress.
	note := readProgress(t, "prompt", ch, 1)[0]
	close(releasePrompt)
	if err := waitForOut(t, "prompt call", promptDone); err != nil {
		t.Fatalf("GetPrompt() = %v", err)
	}
	if note.token != float64(9) || note.message != "up" {
		t.Fatalf("prompt progress = %+v, want token 9 message up", note)
	}
	// readParams carries the downstream progress token 10.
	readParams := &mcp.ReadResourceParams{URI: "echo://info"}
	readParams.SetProgressToken(int64(10))
	// readDone carries the resource call outcome.
	readDone := make(chan error, 1)
	go func() {
		_, err := cs.ReadResource(context.Background(), readParams)
		readDone <- err
	}()
	// note holds the relayed resource progress.
	note = readProgress(t, "resource", ch, 1)[0]
	close(releaseRead)
	if err := waitForOut(t, "resource call", readDone); err != nil {
		t.Fatalf("ReadResource() = %v", err)
	}
	if note.token != float64(10) || note.message != "up" {
		t.Fatalf("resource progress = %+v, want token 10 message up", note)
	}
}

// TestGateway_OmittedArgumentsAreEmptyObject checks that a tools/call
// without arguments reaches the upstream with {} and not null.
func TestGateway_OmittedArgumentsAreEmptyObject(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-args")
	// args receives the raw arguments of each upstream tool call.
	args := make(chan string, 1)
	env.upstreams["srv-aaa"].fixture.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if raw, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
				args <- string(raw.Arguments)
			}
			return next(ctx, method, req)
		}
	})
	// resp holds the gateway response to the argument-less call.
	// call holds the argument-less call; the header names the tool.
	call := newModernRequest(t, env.url, "token-args", "tools/call", modernCallBody("tools/call", `"name":"aaa__echo",`))
	call.Header.Set("Mcp-Name", "aaa__echo")
	resp, err := http.DefaultClient.Do(call)
	if err != nil {
		t.Fatalf("Do() = %v", err)
	}
	defer resp.Body.Close()
	// body holds the response text for the failure message.
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", resp.StatusCode, body)
	}
	if got := waitForOut(t, "upstream args", args); got != "{}" {
		t.Fatalf("upstream arguments = %q, want {}", got)
	}
}

// TestForwardMeta_Roots checks that the forwarded capabilities carry roots
// only when the client declared them and keep the other capabilities.
func TestForwardMeta_Roots(t *testing.T) {
	// g holds a gateway shell: forwardMeta reads no gateway state.
	g := &Gateway{}
	// wireOf returns the forwarded capabilities as decoded JSON.
	wireOf := func(caps *mcp.ClientCapabilities) map[string]any {
		// raw holds the marshaled upstream meta.
		raw, err := json.Marshal(g.forwardMeta(nil, caps, true))
		if err != nil {
			t.Fatalf("Marshal() = %v", err)
		}
		// meta holds the decoded upstream meta.
		var meta map[string]map[string]any
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("Unmarshal(%s) = %v", raw, err)
		}
		return meta[mcp.MetaKeyClientCapabilities]
	}
	// plain holds capabilities without roots and with elicitation.
	plain := wireOf(&mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapabilities{}})
	if _, has := plain["roots"]; has {
		t.Fatalf("capabilities %v claim roots without RootsV2", plain)
	}
	if _, has := plain["elicitation"]; !has {
		t.Fatalf("capabilities %v lost elicitation", plain)
	}
	if _, has := wireOf(nil)["roots"]; has {
		t.Fatalf("nil capabilities claim roots")
	}
	// withRoots holds capabilities with roots list-changed support.
	withRoots := wireOf(&mcp.ClientCapabilities{RootsV2: &mcp.RootCapabilities{ListChanged: true}})
	if got, _ := json.Marshal(withRoots["roots"]); !bytes.Equal(got, []byte(`{"listChanged":true}`)) {
		t.Fatalf("roots = %s, want {\"listChanged\":true}", got)
	}
}

// TestGateway_LoadSheddingPassesUnsealed checks that an upstream
// input-required result without requests or state reaches the downstream
// client with an empty state, for tools, prompts, and resources, so the SDK
// retry logic still sees load shedding.
func TestGateway_LoadSheddingPassesUnsealed(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-shed")
	// the upstream sheds every call, prompt, and read.
	env.upstreams["srv-aaa"].fixture.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case "tools/call":
				return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{}}, nil
			case "prompts/get":
				return &mcp.GetPromptResult{InputRequests: mcp.InputRequestMap{}}, nil
			case "resources/read":
				return &mcp.ReadResourceResult{InputRequests: mcp.InputRequestMap{}}, nil
			}
			return next(ctx, method, req)
		}
	})
	// the manual client shows the raw result instead of retrying.
	cs := dialModern(t, env.url, "token-shed", &mcp.ClientOptions{MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true}})
	// tool holds the downstream tool result.
	tool, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__echo"})
	if err != nil {
		t.Fatalf("CallTool() = %v", err)
	}
	if !tool.NeedsInput() || tool.RequestState != "" || len(tool.InputRequests) != 0 {
		t.Fatalf("tool = needs %v state %q requests %d, want input-required without state", tool.NeedsInput(), tool.RequestState, len(tool.InputRequests))
	}
	// prompt holds the downstream prompt result.
	prompt, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "aaa__greeting", Arguments: map[string]string{"who": "x"}})
	if err != nil {
		t.Fatalf("GetPrompt() = %v", err)
	}
	if !prompt.NeedsInput() || prompt.RequestState != "" {
		t.Fatalf("prompt = needs %v state %q, want input-required without state", prompt.NeedsInput(), prompt.RequestState)
	}
	// read holds the downstream resource result.
	read, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://info"})
	if err != nil {
		t.Fatalf("ReadResource() = %v", err)
	}
	if !read.NeedsInput() || read.RequestState != "" {
		t.Fatalf("read = needs %v state %q, want input-required without state", read.NeedsInput(), read.RequestState)
	}
}
