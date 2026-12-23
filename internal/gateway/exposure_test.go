// These tests protect per-client routing and authorization through deferred calls.
// Direct-only tests cannot detect leaked pins, a stale search result, or
// accidental dispatch to a different tool via the wrapper.
package gateway

import (
	"crypto/sha256"
	"encoding/json"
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
	if got := toolNames(t, plain); !equalNames(got, []string{"signalbox__call_tool", "signalbox__search_tools"}) {
		t.Fatalf("unpinned automatic = %v", got)
	}
	if got := toolNames(t, dialModern(t, env.url, "hybrid", nil)); !equalNames(got, []string{"aaa__add_tool", "aaa__ask_name", "aaa__fail", "aaa__progress", "aaa__repeat", "aaa__slow"}) {
		t.Fatalf("automatic after savings dropped = %v", got)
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
