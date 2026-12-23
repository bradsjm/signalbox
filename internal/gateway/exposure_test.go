// These tests protect per-client routing and authorization through deferred calls.
// Direct-only tests cannot detect leaked pins, a stale search result, or
// accidental dispatch to a different tool via the wrapper. Saved modes alone
// cannot detect a URL override that leaks to other sessions of the same client.
package gateway

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
)

// TestAutomaticExposure checks both cost triggers and the independent savings floor.
func TestAutomaticExposure(t *testing.T) {
	for _, tc := range []struct {
		tools, direct, deferred int
		want                    string
	}{
		{29, 4999, 200, "direct"},
		{30, 2500, 500, "deferred"},
		{30, 2500, 501, "direct"},
		{1, 5000, 3000, "deferred"},
		{31, 7000, 5001, "direct"},
	} {
		p := ExposurePreview{UpstreamTools: tc.tools, DirectTokens: tc.direct, DeferredTokens: tc.deferred}
		if got := p.automaticMode(); got != tc.want {
			t.Errorf("%+v: got %s, want %s", tc, got, tc.want)
		}
	}
}

// TestAutomaticPins protects client-specific transitions that a profile-wide estimate misses.
func TestAutomaticPins(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addProfile(t, "pa", "PA", "srv-aaa")
	sum := sha256.Sum256([]byte("hybrid"))
	if err := env.st.CreateClient(env.ctx, store.CreateClientParams{
		ID: "hybrid", Name: "hybrid", ProfileID: "pa", Exposure: "auto", TokenHash: sum[:], TokenPrefix: "sb_test",
		PinnedTools: []string{"aaa__repeat"},
	}); err != nil {
		t.Fatal(err)
	}
	env.addClient(t, "plain", "pa", "plain")
	// Move the same cost between two tools. Only the pinned client should change modes.
	setCosts := func(echo, fail int) {
		t.Helper()
		for _, settings := range []store.ToolSettingsParams{
			{ServerID: "srv-aaa", ToolName: "echo", Enabled: true, Alias: "repeat", DescriptionMode: "replace", Description: strings.Repeat("x", echo)},
			{ServerID: "srv-aaa", ToolName: "fail", Enabled: true, DescriptionMode: "replace", Description: strings.Repeat("x", fail)},
		} {
			if err := env.st.SetToolSettings(env.ctx, settings); err != nil {
				t.Fatal(err)
			}
		}
		if err := env.gw.SyncAll(env.ctx); err != nil {
			t.Fatal(err)
		}
	}
	setCosts(10, 21000)
	hybrid := dialLegacy(t, env.url, "hybrid", nil)
	if got := toolNames(t, hybrid); !equalNames(got, []string{"aaa__repeat", "signalbox__call_tool", "signalbox__search_tools"}) {
		t.Fatalf("automatic with alias = %v", got)
	}
	live := liveSessions(env.gw)
	if len(live) != 1 {
		t.Fatalf("live sessions = %d, want 1", len(live))
	}
	plain := dialLegacy(t, env.url, "plain", nil)
	fixed := dialLegacy(t, env.url+"?exposure=deferred", "hybrid", nil)
	setCosts(21000, 10)
	ended := make(chan struct{})
	go func() {
		_ = live[0].Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("automatic session did not end when pins erased savings")
	}
	if got := toolNames(t, fixed); !equalNames(got, []string{"aaa__repeat", "signalbox__call_tool", "signalbox__search_tools"}) {
		t.Fatalf("forced Deferred changed with Automatic: %v", got)
	}
	if got := toolNames(t, plain); !equalNames(got, []string{"signalbox__call_tool", "signalbox__search_tools"}) {
		t.Fatalf("unpinned automatic = %v", got)
	}
	if got := toolNames(t, dialModern(t, env.url, "hybrid", nil)); !equalNames(got, []string{"aaa__add_tool", "aaa__ask_name", "aaa__fail", "aaa__progress", "aaa__repeat", "aaa__slow"}) {
		t.Fatalf("automatic after savings dropped = %v", got)
	}
}

// TestLegacyExposureURL checks a client that drops the query after initialize.
func TestLegacyExposureURL(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addClient(t, "one", "default", "one")
	cs := dialLegacy(t, env.url+"?exposure=deferred", "one", nil)
	req, err := http.NewRequest(http.MethodPost, env.url, strings.NewReader(`{"jsonrpc":"2.0","id":100,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Mcp-Session-Id", cs.ID())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-11-25")
	res, err := httpClient("one").Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || !strings.Contains(string(body), "signalbox__search_tools") {
		t.Fatalf("bare tools/list: %d %s %v", res.StatusCode, body, err)
	}
}

// TestModernExposureURL checks active requests and detached calls across an Automatic flip.
func TestModernExposureURL(t *testing.T) {
	for _, query := range []string{"", "?exposure=direct"} {
		t.Run("url"+query, func(t *testing.T) {
			env := newLegacyEnv(t)
			env.addClient(t, "one", "default", "one")
			// Release the upstream even if an assertion fails before the retry.
			defer env.gw.DisconnectClient("one")
			opts := elicitingOptions("unused")
			opts.MultiRoundTrip = &mcp.MultiRoundTripOptions{Disabled: true}
			cs := dialModern(t, env.url+query, "one", opts)
			first, err := cs.CallTool(env.ctx, &mcp.CallToolParams{Name: "aaa__ask_name"})
			if err != nil || !first.NeedsInput() {
				t.Fatalf("expected pending elicitation, got %+v %v", first, err)
			}
			// Drain the start and end of the first round before waiting for the slow call.
			waitForOut(t, "ask start", env.flight)
			waitForOut(t, "ask end", env.flight)
			plain := dialModern(t, env.url+query, "one", nil)
			done := make(chan error, 1)
			go func() {
				_, err := plain.CallTool(env.ctx, &mcp.CallToolParams{Name: "aaa__slow", Arguments: map[string]any{"ms": 500}})
				done <- err
			}()
			waitForOut(t, "slow start", env.flight)
			if err := env.st.SetToolSettings(env.ctx, store.ToolSettingsParams{
				ServerID: "srv-aaa", ToolName: "echo", DescriptionMode: "replace", Enabled: true, Description: strings.Repeat("a", 21000),
			}); err != nil {
				t.Fatal(err)
			}
			if err := env.gw.SyncAll(env.ctx); err != nil {
				t.Fatal(err)
			}
			if err := waitForOut(t, "slow result", done); (err == nil) != (query != "") {
				t.Fatalf("slow call after Automatic change: %v", err)
			}
			// Retry on Direct even for the saved URL so a missing tool cannot mask a live pending call.
			retry := dialModern(t, env.url+"?exposure=direct", "one", opts)
			res, err := retry.CallTool(env.ctx, &mcp.CallToolParams{
				Name: "aaa__ask_name", RequestState: first.RequestState,
				InputResponses: mcp.InputResponseMap{"e1": &mcp.ElicitResult{Action: "accept", Content: map[string]any{"name": "Ada"}}},
			})
			if query == "" {
				if callCode(t, err) != -32602 {
					t.Fatalf("Automatic retry: %v", err)
				}
			} else if err != nil || textOf(t, res) != "Hello Ada" {
				t.Fatalf("Direct retry: %+v %v", res, err)
			}
		})
	}
}

// TestExposureURL keeps overrides local to one endpoint without changing profile access.
func TestExposureURL(t *testing.T) {
	env := newTestEnv(t, 2)
	env.addProfile(t, "pa", "PA", "srv-aaa")
	for _, mode := range []string{"direct", "deferred"} {
		sum := sha256.Sum256([]byte(mode))
		if err := env.st.CreateClient(env.ctx, store.CreateClientParams{
			ID: mode, Name: mode, ProfileID: "pa", Exposure: mode, TokenHash: sum[:], TokenPrefix: "sb_test",
			PinnedTools: []string{"aaa__echo", "bbb__echo"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.cache.Reload(env.ctx); err != nil {
		t.Fatal(err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatal(err)
	}
	for _, dial := range []func(*testing.T, string, string, *mcp.ClientOptions) *mcp.ClientSession{dialModern, dialLegacy} {
		direct := dial(t, env.url+"?exposure=direct", "deferred", nil)
		deferred := dial(t, env.url+"?exposure=deferred", "direct", nil)
		for _, cs := range []*mcp.ClientSession{direct, dial(t, env.url, "direct", nil)} {
			if got := toolNames(t, cs); !equalNames(got, []string{"aaa__add_tool", "aaa__ask_name", "aaa__echo", "aaa__fail", "aaa__progress", "aaa__slow"}) {
				t.Fatalf("direct list = %v", got)
			}
			if _, err := cs.CallTool(env.ctx, &mcp.CallToolParams{Name: "bbb__echo"}); callCode(t, err) != -32602 {
				t.Fatalf("out-of-profile tool: %v", err)
			}
		}
		for _, cs := range []*mcp.ClientSession{deferred, dial(t, env.url, "deferred", nil)} {
			if got := toolNames(t, cs); !equalNames(got, []string{"aaa__echo", "signalbox__call_tool", "signalbox__search_tools"}) {
				t.Fatalf("deferred list = %v", got)
			}
			if got := textOf(t, callText(t, cs, "signalbox__call_tool", map[string]any{"name": "aaa__echo", "arguments": map[string]any{"text": "wrapped"}})); got != "wrapped" {
				t.Fatalf("wrapped result = %q", got)
			}
		}
	}
	for _, query := range []string{"exposure=", "exposure=%zz", "exposure=auto", "exposure=direct&exposure=deferred"} {
		req := newModernRequest(t, env.url+"?"+query, "direct", "tools/list", modernCallBody("tools/list", ""))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", query, res.StatusCode)
		}
	}
}

// TestDeferredBothEras exercises real sessions sharing a restricted profile.
func TestDeferredBothEras(t *testing.T) {
	env := newTestEnv(t, 2)
	env.addProfile(t, "pa", "PA", "srv-aaa")
	sum := sha256.Sum256([]byte("discover"))
	if err := env.st.CreateClient(env.ctx, store.CreateClientParams{ID: "deferred", Name: "deferred", ProfileID: "pa", Exposure: "deferred", TokenHash: sum[:], TokenPrefix: "sb_test"}); err != nil {
		t.Fatal(err)
	}
	sum = sha256.Sum256([]byte("pinned"))
	if err := env.st.CreateClient(env.ctx, store.CreateClientParams{
		ID: "hybrid", Name: "hybrid", ProfileID: "pa", Exposure: "deferred", TokenHash: sum[:], TokenPrefix: "sb_test",
		PinnedTools: []string{"bbb__echo", "aaa__echo", "signalbox__call_tool", "aaa__echo"},
	}); err != nil {
		t.Fatal(err)
	}
	env.addClient(t, "small", "pa", "small")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatal(err)
	}
	direct := dialModern(t, env.url, "small", nil)
	if got := toolNames(t, direct); !equalNames(got, []string{"aaa__add_tool", "aaa__ask_name", "aaa__echo", "aaa__fail", "aaa__progress", "aaa__slow"}) {
		t.Fatalf("automatic small catalog = %v", got)
	}
	pinned := []*mcp.ClientSession{dialModern(t, env.url, "pinned", nil), dialLegacy(t, env.url, "pinned", nil)}
	for _, cs := range pinned {
		if got := toolNames(t, cs); !equalNames(got, []string{"aaa__echo", "signalbox__call_tool", "signalbox__search_tools"}) {
			t.Fatalf("pinned list = %v", got)
		}
		if got := textOf(t, callText(t, cs, "aaa__echo", map[string]any{"text": "pinned"})); got != "pinned" {
			t.Fatalf("direct pin = %q", got)
		}
		if ev := <-env.calls; ev.Name != "aaa__echo" || ev.ClientID != "hybrid" || ev.Outcome != OutcomeOK {
			t.Fatalf("pinned call record = %+v", ev)
		}
		if _, err := cs.CallTool(env.ctx, &mcp.CallToolParams{Name: "bbb__echo"}); callCode(t, err) != -32602 {
			t.Fatalf("out-of-profile pin: %v", err)
		}
		waitForCall(t, "unavailable pin", time.Second, env.calls, "bbb__echo", OutcomeDenied)
	}
	modern := dialModern(t, env.url, "discover", elicitingOptions("Ada"))
	legacy := dialLegacy(t, env.url, "discover", elicitingOptions("Ada"))
	for _, cs := range []*mcp.ClientSession{modern, legacy} {
		if got := toolNames(t, cs); !equalNames(got, []string{"signalbox__call_tool", "signalbox__search_tools"}) {
			t.Fatalf("deferred list = %v", got)
		}
		if got := textOf(t, callText(t, cs, "signalbox__call_tool", map[string]any{"name": "aaa__echo", "arguments": map[string]any{"text": "first"}})); got != "first" {
			t.Fatalf("call before search = %q", got)
		}
		if ev := <-env.calls; ev.Name != "aaa__echo" || ev.ServerID != "srv-aaa" || ev.Outcome != OutcomeOK || ev.ClientID != "deferred" {
			t.Fatalf("call record = %+v", ev)
		}
		// Neither malformed wrappers nor direct attempts reach the upstream. Both must be recorded.
		if !callText(t, cs, "signalbox__call_tool", map[string]any{"arguments": true}).IsError {
			t.Fatal("malformed wrapper accepted")
		}
		waitForCall(t, "invalid arguments", time.Second, env.calls, "signalbox__call_tool", OutcomeToolError)
		if _, err := cs.CallTool(env.ctx, &mcp.CallToolParams{Name: "aaa__echo"}); err == nil {
			t.Fatal("direct call accepted on deferred server")
		}
		waitForCall(t, "direct attempt", time.Second, env.calls, "aaa__echo", OutcomeDenied)
		search := callText(t, cs, "signalbox__search_tools", map[string]any{"query": "echo"})
		raw, err := json.Marshal(search.StructuredContent)
		if err != nil || !strings.Contains(string(raw), `"name":"aaa__echo"`) || strings.Contains(string(raw), "bbb__") || strings.Contains(textOf(t, search), "bbb__") {
			t.Fatalf("search = %s, %v", raw, err)
		}
		if ev := <-env.calls; ev.Name != "signalbox__search_tools" || ev.ServerID != "signalbox" || ev.Outcome != OutcomeOK {
			t.Fatalf("discovery record = %+v", ev)
		}
		_, err = cs.CallTool(env.ctx, &mcp.CallToolParams{Name: "signalbox__call_tool", Arguments: map[string]any{"name": "bbb__echo"}})
		if code := callCode(t, err); code != -32602 {
			t.Fatalf("denied code = %d", code)
		}
		if ev := <-env.calls; ev.Name != "bbb__echo" || ev.ServerID != "srv-bbb" || ev.Outcome != OutcomeDenied {
			t.Fatalf("denied record = %+v", ev)
		}
	}
	for _, cs := range []*mcp.ClientSession{modern, legacy} {
		if got := textOf(t, callText(t, cs, "signalbox__call_tool", map[string]any{"name": "aaa__ask_name"})); got != "Hello Ada" {
			t.Fatalf("elicitation = %q", got)
		}
	}
	if err := env.st.SaveProfile(env.ctx, "pa", "PA", "", "off", false, nil); err != nil {
		t.Fatal(err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatal(err)
	}
	for _, cs := range pinned {
		if _, err := cs.CallTool(env.ctx, &mcp.CallToolParams{Name: "aaa__echo", Arguments: map[string]any{"text": "withdrawn"}}); callCode(t, err) != -32602 {
			t.Fatalf("withdrawn pin: %v", err)
		}
		waitForCall(t, "withdrawn pin", time.Second, env.calls, "aaa__echo", OutcomeDenied)
	}
	search := callText(t, modern, "signalbox__search_tools", map[string]any{"query": "echo"})
	if strings.Contains(textOf(t, search), "aaa__echo") {
		t.Fatal("withdrawn tool still searchable")
	}
	_, err := legacy.CallTool(env.ctx, &mcp.CallToolParams{Name: "signalbox__call_tool", Arguments: map[string]any{"name": "aaa__echo"}})
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("withdrawn tool code = %d", code)
	}
	waitForCall(t, "withdrawn tool", time.Second, env.calls, "aaa__echo", OutcomeDenied)
}
