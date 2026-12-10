// Contract: the gateway serves the Signalbox tools of each profile's level
// (0, 7, 8, or 12 tools) to modern and legacy clients, installs them when
// SetSystemTools runs after the first sync, records each Signalbox call with
// the server ID signalbox and its outcome and without a payload also when
// payload capture is on, records a call to a Signalbox tool
// above the caller's level as denied, and announces a level change with
// tools/list_changed.
// Defect: tools that the first sync lists but never installs; a level change
// that leaves the old tools callable; a Signalbox call that is not recorded or
// is recorded under an empty server ID; a call above the level recorded as
// unknown, which hides an attempt to widen access.
// No stronger test covers this: the policy tests stop at the view names, and
// the API tests use the real tools, not the gateway install and diff path.
package gateway

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/policy"
	"signalbox/internal/store"
)

// fakeSystemTools returns the 12 Signalbox tools with handlers that answer
// "ok <name>"; list_servers answers with isError, so the record shows tool_error.
func fakeSystemTools() []SystemTool {
	// out holds the tools in level order.
	var out []SystemTool
	// name holds one Signalbox tool name.
	for _, name := range policy.SystemToolNames(policy.SystemManage) {
		// level holds the lowest level of the tool.
		level, _ := policy.SystemToolLevel(name)
		// base holds the name for the handler closure.
		base := name
		out = append(out, SystemTool{Name: base, Level: level, Install: func(srv *mcp.Server, exposed string) {
			srv.AddTool(&mcp.Tool{Name: exposed, InputSchema: map[string]any{"type": "object"}},
				func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					return &mcp.CallToolResult{
						Content: []mcp.Content{&mcp.TextContent{Text: "ok " + base}}, IsError: base == "list_servers",
					}, nil
				})
		}})
	}
	return out
}

// addLevelProfile creates one profile without rules at a Signalbox tools level.
func (env *testEnv) addLevelProfile(t *testing.T, id, level string) {
	t.Helper()
	if err := env.st.SaveProfile(env.ctx, id, id, "", level, true, nil); err != nil {
		t.Fatalf("SaveProfile(%s) = %v", id, err)
	}
}

func TestGateway_SystemToolsPerLevel(t *testing.T) {
	// env holds one upstream that the Default all-servers rule includes.
	env := newTestEnv(t, 1)
	// want maps each level to its exposed Signalbox tool names in list order.
	want := map[string][]string{
		"off": nil,
		"read": {"signalbox__list_activity", "signalbox__list_clients", "signalbox__list_profiles",
			"signalbox__list_servers", "signalbox__read_server_logs", "signalbox__search_calls", "signalbox__status"},
		"operate": {"signalbox__control_server", "signalbox__list_activity", "signalbox__list_clients",
			"signalbox__list_profiles", "signalbox__list_servers", "signalbox__read_server_logs",
			"signalbox__search_calls", "signalbox__status"},
		"manage": {"signalbox__control_server", "signalbox__delete", "signalbox__list_activity",
			"signalbox__list_clients", "signalbox__list_profiles", "signalbox__list_servers",
			"signalbox__read_server_logs", "signalbox__save_client", "signalbox__save_profile",
			"signalbox__save_server", "signalbox__search_calls", "signalbox__status"},
	}
	// level holds one level to set up.
	for level := range want {
		env.addLevelProfile(t, "p-"+level, level)
		env.addClient(t, "c-"+level, "p-"+level, "token-"+level)
	}
	env.addClient(t, "c-default", "default", "token-default")
	// The first sync runs before SetSystemTools, as in serve.
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	env.gw.SetSystemTools(fakeSystemTools())
	// level and names hold one expected tool set.
	for level, names := range want {
		// era names one dial; cs holds its session.
		for era, cs := range map[string]*mcp.ClientSession{
			"modern": dialModern(t, env.url, "token-"+level, nil), "legacy": dialLegacy(t, env.url, "token-"+level, nil),
		} {
			if got := toolNames(t, cs); !equalNames(got, names) {
				t.Fatalf("%s %s tools = %s, want %s", level, era, joinNames(got), joinNames(names))
			}
		}
	}
	// def holds the Default client: the all-servers rule adds no Signalbox tool.
	for _, name := range toolNames(t, dialModern(t, env.url, "token-default", nil)) {
		if strings.HasPrefix(name, "signalbox__") {
			t.Fatalf("Default profile lists %s", name)
		}
	}
}

func TestGateway_SystemToolCallsRecorded(t *testing.T) {
	env := newTestEnv(t, 0)
	env.addLevelProfile(t, "p-read", "read")
	env.addClient(t, "c-read", "p-read", "token-read")
	// Capture is on, so a payload in the record would come from a missing Signalbox exception.
	if err := env.st.SetSetting(env.ctx, store.SettingPayloadCapture, "true"); err != nil {
		t.Fatalf("SetSetting() = %v", err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	env.gw.SetSystemTools(fakeSystemTools())
	// era names one dial; cs holds its session.
	for era, cs := range map[string]*mcp.ClientSession{
		"modern": dialModern(t, env.url, "token-read", nil), "legacy": dialLegacy(t, env.url, "token-read", nil),
	} {
		drainCalls(env.calls)
		if got := textOf(t, callText(t, cs, "signalbox__status", map[string]any{})); got != "ok status" {
			t.Fatalf("%s status = %q", era, got)
		}
		// ok holds the record of the successful call.
		ok := waitForCall(t, era+" status", 10*time.Second, env.calls, "signalbox__status", OutcomeOK)
		if ok.ServerID != "signalbox" || ok.ClientID != "c-read" || ok.Kind != KindTool || ok.Arguments != nil || ok.Result != nil {
			t.Fatalf("%s status record = %+v", era, ok)
		}
		callText(t, cs, "signalbox__list_servers", map[string]any{})
		// failed holds the record of the isError result.
		if failed := waitForCall(t, era+" list_servers", 10*time.Second, env.calls, "signalbox__list_servers", OutcomeToolError); failed.ServerID != "signalbox" {
			t.Fatalf("%s list_servers record = %+v", era, failed)
		}
		// No profile has manage, so the denial cannot come from another view.
		_, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "signalbox__delete", Arguments: map[string]any{}})
		if code := callCode(t, err); code != -32602 {
			t.Fatalf("%s delete code = %d, want -32602", era, code)
		}
		// denied holds the record of the call above the level.
		if denied := waitForCall(t, era+" delete", 10*time.Second, env.calls, "signalbox__delete", OutcomeDenied); denied.ServerID != "signalbox" || denied.ClientID != "c-read" {
			t.Fatalf("%s delete record = %+v", era, denied)
		}
	}
}

func TestGateway_SystemLevelChangeNotifies(t *testing.T) {
	env := newTestEnv(t, 0)
	env.addLevelProfile(t, "p", "off")
	env.addClient(t, "c", "p", "token-c")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	env.gw.SetSystemTools(fakeSystemTools())
	// changed receives one signal per tools/list_changed of each era.
	modernChanged, legacyChanged := make(chan struct{}, 16), make(chan struct{}, 16)
	// modern and legacy hold the two sessions of the client.
	modern := dialModern(t, env.url, "token-c", &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) { modernChanged <- struct{}{} },
	})
	legacy := dialLegacy(t, env.url, "token-c", &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) { legacyChanged <- struct{}{} },
	})
	if got := toolNames(t, legacy); len(got) != 0 {
		t.Fatalf("off tools = %s, want none", joinNames(got))
	}
	if err := env.st.SaveProfile(env.ctx, "p", "p", "", "operate", false, nil); err != nil {
		t.Fatalf("SaveProfile(operate) = %v", err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	waitForStruct(t, "modern list_changed", 20*time.Second, modernChanged)
	waitForStruct(t, "legacy list_changed", 20*time.Second, legacyChanged)
	if got := toolNames(t, modern); len(got) != 8 || got[0] != "signalbox__control_server" {
		t.Fatalf("operate tools = %s, want 8 starting with control_server", joinNames(got))
	}
	// Back to read: control_server leaves the client.
	if err := env.st.SaveProfile(env.ctx, "p", "p", "", "read", false, nil); err != nil {
		t.Fatalf("SaveProfile(read) = %v", err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	if got := toolNames(t, legacy); len(got) != 7 || got[0] != "signalbox__list_activity" {
		t.Fatalf("read tools = %s, want the 7 read tools", joinNames(got))
	}
}
