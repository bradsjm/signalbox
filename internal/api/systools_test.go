// Contract: the Signalbox tools (TDS section 5.11) list per level 0, 7, 8,
// or 12 tools with the definitions of testdata/signalbox_tools.json (a public
// contract); every input string is bounded and no schema uses a uint format.
// Each tool works over the real /mcp path with a client token. Identifiers
// resolve by name, slug, or ID and fail with close matches or the IDs of an
// ambiguous name. Page tokens are stable and bound to their filters. delete
// and revoke_token change nothing without confirm. The self-protection cases
// change nothing. No tool output contains a secret value, a literal env or
// header value, a client token, or an OAuth token. Payloads appear only while
// capture is on, with their status and bounds. A body that the admin API
// rejects fails the tool at the same field. Changes are audited with actor
// client. control_server waits for a settled state or reports the timeout;
// start of a ready server settles at once and stop settles on disabled. No
// call record or activity event holds an argument value, also after a failed
// call, and failure reasons hold no URL credential. Tool-created volumes get
// the install namespace. search_calls finds a bare Signalbox tool name, and
// list_activity takes the ID of a deleted item. An ecosystem change drops the
// runtime version of the old ecosystem.
// Defect: a tool that leaks a secret into a model transcript, lets a model
// disconnect itself or widen its own access, deletes without confirm, accepts
// a body that the HTTP path rejects, or changes its definitions unnoticed; a
// tool that mounts the gateway data volume, or a call record that stores a
// literal env value from an error text; an ecosystem change that keeps a
// runtime version of the old ecosystem and so fails validation.
// No stronger existing test covers this: the gateway tests use fake tools,
// and the admin API tests never call the tool adapter. The tests dial the real
// /mcp handler instead of in-memory transports, because the tools read the
// calling client from the bearer identity that only the HTTP path sets.
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/gateway"
	"signalbox/internal/store"
	"signalbox/internal/store/db"
	"signalbox/test/fixtures/echoserver"
)

// sysEnv is a harness with one client on a profile with a Signalbox tools level.
type sysEnv struct {
	// e is the admin API harness.
	e *env
	// cookie is the admin session.
	cookie string
	// profileID is the profile of the client.
	profileID string
	// clientID is the calling client.
	clientID string
	// token is the client token.
	token string
	// cs is the MCP session of the client.
	cs *mcp.ClientSession
}

// newProfile creates a profile with the all-servers rule and a level; it returns the ID.
func newProfile(t *testing.T, e *env, cookie, name, level string) string {
	t.Helper()
	// r holds the create response.
	r := e.do(http.MethodPost, "/api/v1/profiles", map[string]any{
		"name": name, "rules": []map[string]string{{"kind": "all"}}, "signalboxTools": level,
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create profile status = %d: %s", r.status, r.body)
	}
	// p holds the created profile.
	var p struct {
		ID string `json:"id"`
	}
	r.decode(t, &p)
	return p.ID
}

// dialClient connects a session with token and closes it at the end of the test.
func dialClient(t *testing.T, e *env, token string) *mcp.ClientSession {
	t.Helper()
	// cs holds the session.
	cs, err := e.dial(token, false)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// newSysEnv starts a harness with client "agent" on profile "agents" at level.
func newSysEnv(t *testing.T, level string) *sysEnv {
	t.Helper()
	return newSysEnvOpts(t, level, envOpts{})
}

// newSysEnvOpts starts a harness like newSysEnv with the collaborators of opts.
func newSysEnvOpts(t *testing.T, level string, opts envOpts) *sysEnv {
	t.Helper()
	// s holds the harness under construction.
	s := &sysEnv{e: newEnvOpts(t, opts)}
	s.cookie = s.e.login()
	s.profileID = newProfile(t, s.e, s.cookie, "agents", level)
	s.clientID, s.token = newClient(t, s.e, s.cookie, "agent", s.profileID)
	s.cs = dialClient(t, s.e, s.token)
	return s
}

// call runs one Signalbox tool and returns its result and the result JSON.
func (s *sysEnv) call(t *testing.T, name string, args map[string]any) (*mcp.CallToolResult, string) {
	t.Helper()
	// res holds the tool result.
	res, err := s.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "signalbox__" + name, Arguments: args})
	if err != nil {
		t.Fatalf("%s(%v) = %v", name, args, err)
	}
	// raw holds the whole result, the text block and the structured content.
	raw, _ := json.Marshal(res)
	return res, string(raw)
}

// ok runs one tool, fails on isError, and decodes the structured content into out.
func (s *sysEnv) ok(t *testing.T, name string, args map[string]any, out any) string {
	t.Helper()
	// res holds the result; raw its JSON.
	res, raw := s.call(t, name, args)
	if res.IsError {
		t.Fatalf("%s(%v) isError: %s", name, args, resultText(res))
	}
	if out != nil {
		// structured holds the structured content as JSON.
		structured, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(structured, out); err != nil {
			t.Fatalf("%s structured content %s = %v", name, structured, err)
		}
	}
	return raw
}

// fails runs one tool and fails unless the result is isError; it returns the text.
func (s *sysEnv) fails(t *testing.T, name string, args map[string]any) string {
	t.Helper()
	// res holds the result.
	res, _ := s.call(t, name, args)
	if !res.IsError {
		t.Fatalf("%s(%v) succeeded, want isError", name, args)
	}
	return resultText(res)
}

// resultText returns the text blocks of a result.
func resultText(res *mcp.CallToolResult) string {
	// parts holds the texts.
	var parts []string
	// c holds one content block.
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// systemNames returns the signalbox__ tool names that a session lists.
func systemNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	// out holds the names.
	out := []string{}
	// name holds one listed tool.
	for _, name := range toolNames(t, cs) {
		if strings.HasPrefix(name, "signalbox__") {
			out = append(out, name)
		}
	}
	return out
}

// checkInputSchema fails for an unbounded string, integer, or array, and for
// a uint format, in one schema node and its children.
func checkInputSchema(t *testing.T, path string, node map[string]any) {
	t.Helper()
	// types holds the type or types of the node.
	types := []string{}
	switch v := node["type"].(type) {
	case string:
		types = append(types, v)
	case []any:
		// x holds one type.
		for _, x := range v {
			types = append(types, x.(string))
		}
	}
	if f, _ := node["format"].(string); strings.HasPrefix(f, "uint") {
		t.Errorf("%s has format %q", path, f)
	}
	if slices.Contains(types, "string") && node["maxLength"] == nil && node["enum"] == nil {
		t.Errorf("%s is a string without maxLength or enum", path)
	}
	if slices.Contains(types, "integer") && (node["minimum"] == nil || node["maximum"] == nil) {
		t.Errorf("%s is an integer without minimum and maximum", path)
	}
	if slices.Contains(types, "array") && node["maxItems"] == nil {
		t.Errorf("%s is an array without maxItems", path)
	}
	if items, ok := node["items"].(map[string]any); ok {
		checkInputSchema(t, path+"[]", items)
	}
	// props holds the properties of an object.
	props, _ := node["properties"].(map[string]any)
	// name and p hold one property.
	for name, p := range props {
		checkInputSchema(t, path+"."+name, p.(map[string]any))
	}
}

// checkNoUint fails for a uint format anywhere in a schema.
func checkNoUint(t *testing.T, path string, v any) {
	t.Helper()
	switch x := v.(type) {
	case map[string]any:
		if f, _ := x["format"].(string); strings.HasPrefix(f, "uint") {
			t.Errorf("%s has format %q", path, f)
		}
		// k and child hold one member.
		for k, child := range x {
			checkNoUint(t, path+"."+k, child)
		}
	case []any:
		// child holds one element.
		for _, child := range x {
			checkNoUint(t, path, child)
		}
	}
}

func TestSystemTools_ListPerLevelAndSnapshot(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// counts holds the expected number of Signalbox tools per level (TDS 5.11).
	counts := map[string]int{"off": 0, "read": 7, "operate": 8, "manage": 12}
	// manage holds the session on the manage level for the snapshot.
	var manage *mcp.ClientSession
	// level and want hold one level case.
	for level, want := range counts {
		// pid holds the profile of the level.
		pid := newProfile(t, e, cookie, "p-"+level, level)
		_, token := newClient(t, e, cookie, "c-"+level, pid)
		cs := dialClient(t, e, token)
		if got := systemNames(t, cs); len(got) != want {
			t.Errorf("level %s lists %d Signalbox tools %v, want %d", level, len(got), got, want)
		}
		if level == "manage" {
			manage = cs
		}
	}
	// list holds the manage tool definitions.
	list, err := manage.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools() = %v", err)
	}
	// defs holds the Signalbox tool definitions sorted by name.
	var defs []*mcp.Tool
	// tool holds one listed tool.
	for _, tool := range list.Tools {
		if strings.HasPrefix(tool.Name, "signalbox__") {
			defs = append(defs, tool)
		}
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
	// tool holds one definition for the schema rules.
	for _, tool := range defs {
		// in and out hold the schemas as generic JSON.
		var in, out map[string]any
		raw, _ := json.Marshal(tool.InputSchema)
		_ = json.Unmarshal(raw, &in)
		raw, _ = json.Marshal(tool.OutputSchema)
		_ = json.Unmarshal(raw, &out)
		checkInputSchema(t, tool.Name, in)
		checkNoUint(t, tool.Name+" output", out)
		if tool.Annotations == nil || tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
			t.Errorf("%s openWorldHint is not false", tool.Name)
		}
	}
	// got holds the snapshot of the definitions.
	got, err := json.MarshalIndent(defs, "", "  ")
	if err != nil {
		t.Fatalf("marshal definitions = %v", err)
	}
	// golden is the committed snapshot; SIGNALBOX_UPDATE_GOLDEN=1 rewrites it.
	golden := filepath.Join("testdata", "signalbox_tools.json")
	if os.Getenv("SIGNALBOX_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, append(got, '\n'), 0o644); err != nil {
			t.Fatalf("write golden = %v", err)
		}
	}
	// want holds the committed snapshot.
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden = %v", err)
	}
	if string(want) != string(got)+"\n" {
		t.Fatalf("Signalbox tool definitions differ from %s; a change is a public contract change (TDS 5.11). Got:\n%s", golden, got)
	}
}

func TestSystemTools_EachToolWorks(t *testing.T) {
	s := newSysEnv(t, "manage")
	aaa := s.e.addRemote(s.cookie, "aaa")
	s.e.insertCalls(db.InsertCallRecordParams{
		ID: "c1", StartedAt: time.Now().Add(-time.Minute).UnixMilli(), ClientID: s.clientID, ServerID: aaa,
		Kind: "tool", Name: "aaa__echo", Outcome: "ok",
	})

	// status holds the status output.
	var status statusOut
	s.ok(t, "status", nil, &status)
	if status.Version != "test-1.2.3" || status.Servers.Ready != 1 {
		t.Errorf("status = %+v, want version test-1.2.3 and 1 ready server", status)
	}
	// servers holds the full server list.
	var servers listServersOut
	s.ok(t, "list_servers", map[string]any{"detail": "full", "limit": 5}, &servers)
	if servers.Total != 1 || servers.Servers[0].Server != "aaa" || servers.Servers[0].State != "ready" ||
		len(servers.Servers[0].Tools) != len(echoTools("aaa", "__")) || servers.Servers[0].Calls1h != 1 {
		t.Errorf("list_servers = %+v, want aaa ready with the echo tools and 1 call", servers)
	}
	// logs holds the log output of the remote server.
	var logs readLogsOut
	s.ok(t, "read_server_logs", map[string]any{"server": "AAA"}, &logs)
	if logs.Server != "aaa" || len(logs.Lines) != 0 {
		t.Errorf("read_server_logs = %+v, want aaa without lines", logs)
	}
	// calls holds the call search output.
	var calls searchCallsOut
	s.ok(t, "search_calls", map[string]any{"server": "aaa", "tool": "echo"}, &calls)
	if len(calls.Calls) != 1 || calls.Calls[0].ID != "c1" || calls.Calls[0].Client != "agent" || calls.Calls[0].Server != "aaa" {
		t.Errorf("search_calls = %+v, want c1 by agent on aaa", calls)
	}
	// groups holds the grouped totals.
	var groups searchCallsOut
	s.ok(t, "search_calls", map[string]any{"group_by": "server"}, &groups)
	if len(groups.Groups) != 1 || groups.Groups[0].Group != "aaa" || groups.Groups[0].Calls != 1 {
		t.Errorf("search_calls group_by server = %+v, want aaa with 1 call", groups.Groups)
	}
	// activity holds the activity output.
	var activity listActivityOut
	s.ok(t, "list_activity", map[string]any{"subject": "aaa"}, &activity)
	if len(activity.Events) == 0 || activity.Events[len(activity.Events)-1].Type != "server.created" || activity.Events[0].Subject != "aaa" {
		t.Errorf("list_activity = %+v, want the server.created event of aaa", activity)
	}
	// clients holds the client list.
	var clients listClientsOut
	s.ok(t, "list_clients", map[string]any{"query": "agent", "detail": "full"}, &clients)
	if clients.Total != 1 || !clients.Clients[0].IsYou || clients.Clients[0].Profile != "agents" || clients.Clients[0].Token != "active" {
		t.Errorf("list_clients = %+v, want agent (you) on agents with an active token", clients)
	}
	// profiles holds the profile list.
	var profiles listProfilesOut
	s.ok(t, "list_profiles", map[string]any{"query": "agents"}, &profiles)
	if profiles.Total != 1 || !profiles.Profiles[0].IsYours || profiles.Profiles[0].SignalboxTools != "manage" ||
		profiles.Profiles[0].ToolsExposed != len(echoTools("aaa", "__"))+12 {
		t.Errorf("list_profiles = %+v, want agents (yours) with the echo tools and 12 Signalbox tools", profiles)
	}
	// control holds the restart output.
	var control controlServerOut
	s.ok(t, "control_server", map[string]any{"server": "aaa", "action": "disable_tools", "tools": []string{"aaa__slow"}}, &control)
	if !reflect.DeepEqual(control.ToolsChanged, []string{"slow"}) || control.State != "ready" {
		t.Errorf("control_server disable_tools = %+v, want slow changed on a ready server", control)
	}
	// fixture serves the echo tools of the new server.
	fixture := httptest.NewServer(echoserver.Handler(echoserver.New("both"), "both"))
	s.e.upstreams = append(s.e.upstreams, fixture)
	// saved holds the create output.
	var saved saveServerOut
	s.ok(t, "save_server", map[string]any{"action": "create", "server": "bbb", "kind": "remote", "url": fixture.URL, "transport": "streamable-http"}, &saved)
	if saved.Server != "bbb" || saved.State != "ready" || !saved.Settled || saved.ToolsTotal != len(echoTools("bbb", "__")) {
		t.Errorf("save_server create = %+v, want bbb ready with the echo tools", saved)
	}
	// client holds the save_client output.
	var client saveClientOut
	s.ok(t, "save_client", map[string]any{"action": "create", "client": "ci"}, &client)
	if client.Client != "ci" || client.Profile != "Default" || client.Token != "none" || !strings.HasSuffix(client.TokenURL, "/clients/"+mustClientID(t, s.e, "ci")) {
		t.Errorf("save_client create = %+v, want ci on Default without token and its token URL", client)
	}
	// profile holds the save_profile output.
	var profile saveProfileOut
	s.ok(t, "save_profile", map[string]any{"action": "create", "profile": "ops", "server": "aaa", "access": "selected", "tools": []string{"echo", "aaa__fail"}}, &profile)
	if want := []serverAccess{{Server: "aaa", Access: "selected", Tools: []string{"echo", "fail"}}}; !reflect.DeepEqual(profile.Access, want) || profile.ToolsExposed != 2 {
		t.Errorf("save_profile create = %+v, want access %+v and 2 tools", profile, want)
	}
	// deleted holds the delete output.
	var deleted deleteOut
	s.ok(t, "delete", map[string]any{"kind": "client", "name": "ci", "confirm": true}, &deleted)
	if !deleted.Deleted {
		t.Errorf("delete = %+v, want deleted", deleted)
	}
	if _, err := s.e.st.GetClient(s.e.ctx, mustClientIDOrEmpty(s.e, "ci")); err == nil {
		t.Errorf("client ci still exists after delete")
	}
}

// mustClientID returns the ID of a client by name or fails.
func mustClientID(t *testing.T, e *env, name string) string {
	t.Helper()
	if id := mustClientIDOrEmpty(e, name); id != "" {
		return id
	}
	t.Fatalf("client %q not found", name)
	return ""
}

// mustClientIDOrEmpty returns the ID of a client by name, or empty.
func mustClientIDOrEmpty(e *env, name string) string {
	// rows holds every client.
	rows, _ := e.st.ListClients(e.ctx)
	// r holds one client.
	for _, r := range rows {
		if r.Name == name {
			return r.ID
		}
	}
	return ""
}

func TestSystemTools_SchemaFailures(t *testing.T) {
	s := newSysEnv(t, "read")
	// cases holds arguments that the input schema rejects, with boundary neighbors.
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"search_calls", map[string]any{"since": "yesterday"}},
		{"search_calls", map[string]any{"since": "10000d"}},
		{"search_calls", map[string]any{"limit": 0}},
		{"search_calls", map[string]any{"limit": 101}},
		{"search_calls", map[string]any{"include_payloads": true, "limit": 11}},
		{"list_servers", map[string]any{"detail": "full", "limit": 6}},
		{"list_clients", map[string]any{"limit": 51}},
		{"read_server_logs", map[string]any{"server": "x", "lines": 501}},
		{"list_activity", map[string]any{"actor": "robot"}},
		{"status", map[string]any{"window": "2h"}},
	}
	// c holds one case.
	for _, c := range cases {
		s.fails(t, c.tool, c.args)
	}
	// accepted holds boundary values that the schema accepts.
	accepted := []struct {
		tool string
		args map[string]any
	}{
		{"search_calls", map[string]any{"since": "1m", "limit": 1}},
		{"search_calls", map[string]any{"since": "9999d", "limit": 100}},
		{"search_calls", map[string]any{"include_payloads": true, "limit": 10}},
		{"list_servers", map[string]any{"detail": "full", "limit": 5}},
		{"list_servers", map[string]any{"limit": 50}},
	}
	// c holds one case.
	for _, c := range accepted {
		s.ok(t, c.tool, c.args, nil)
	}
	s.e.addRemote(s.cookie, "aaa")
	s.ok(t, "read_server_logs", map[string]any{"server": "aaa", "lines": 500}, nil)
}

func TestSystemTools_Identifiers(t *testing.T) {
	s := newSysEnv(t, "manage")
	github := s.e.addRemote(s.cookie, "github")
	gitlab := s.e.addRemote(s.cookie, "gitlab")
	// text holds the error of a misspelled slug.
	text := s.fails(t, "read_server_logs", map[string]any{"server": "githb"})
	if !strings.Contains(text, "github") {
		t.Errorf("unknown server error = %q, want the close match github", text)
	}
	s.ok(t, "read_server_logs", map[string]any{"server": github}, nil)
	s.ok(t, "save_server", map[string]any{"action": "update", "server": "github", "display_name": "Git"}, nil)
	s.ok(t, "save_server", map[string]any{"action": "update", "server": "gitlab", "display_name": "Git"}, nil)
	text = s.fails(t, "read_server_logs", map[string]any{"server": "git"})
	if !strings.Contains(text, github) || !strings.Contains(text, gitlab) {
		t.Errorf("ambiguous server error = %q, want both IDs", text)
	}
	text = s.fails(t, "list_clients", map[string]any{"profile": "agentz"})
	if !strings.Contains(text, "agents") {
		t.Errorf("unknown profile error = %q, want the close match agents", text)
	}
	text = s.fails(t, "control_server", map[string]any{"server": "github", "action": "disable_tools", "tools": []string{"ech"}})
	if !strings.Contains(text, "echo") {
		t.Errorf("unknown tool error = %q, want the close match echo", text)
	}
	// A Signalbox tool name without the prefix finds the records, which store the exposed name.
	s.e.insertCalls(db.InsertCallRecordParams{
		ID: "sys1", StartedAt: time.Now().Add(-time.Minute).UnixMilli(), ClientID: s.clientID, ServerID: "signalbox",
		Kind: "tool", Name: "signalbox__status", Outcome: "ok",
	})
	// calls holds the search by the bare Signalbox tool name.
	var calls searchCallsOut
	s.ok(t, "search_calls", map[string]any{"server": "signalbox", "tool": "status"}, &calls)
	if len(calls.Calls) != 1 || calls.Calls[0].ID != "sys1" {
		t.Errorf("search_calls signalbox status = %+v, want sys1", calls.Calls)
	}
	// The ID of a deleted server still selects its events.
	s.ok(t, "delete", map[string]any{"kind": "server", "name": "gitlab", "confirm": true}, nil)
	// activity holds the events of the deleted server.
	var activity listActivityOut
	s.ok(t, "list_activity", map[string]any{"subject": gitlab}, &activity)
	if len(activity.Events) == 0 || activity.Events[0].Type != "server.deleted" || activity.Events[0].Subject != gitlab {
		t.Errorf("list_activity of deleted %s = %+v, want its server.deleted event first", gitlab, activity.Events)
	}
}

func TestSystemTools_PageTokens(t *testing.T) {
	s := newSysEnv(t, "read")
	newClient(t, s.e, s.cookie, "b-client", "default")
	newClient(t, s.e, s.cookie, "c-client", "default")
	// all holds the client names from the store.
	rows, _ := s.e.st.ListClients(s.e.ctx)
	all := []string{}
	// r holds one client.
	for _, r := range rows {
		all = append(all, r.Name)
	}
	// seen holds the names over all pages; token holds the next page.
	seen, token := []string{}, ""
	for {
		// args holds the page request.
		args := map[string]any{"limit": 1}
		if token != "" {
			args["page_token"] = token
		}
		// page holds one page.
		var page listClientsOut
		s.ok(t, "list_clients", args, &page)
		// again holds the same page requested twice.
		var again listClientsOut
		s.ok(t, "list_clients", args, &again)
		if !reflect.DeepEqual(page, again) {
			t.Fatalf("page token %q is not stable: %+v then %+v", token, page, again)
		}
		// r holds one row.
		for _, r := range page.Clients {
			seen = append(seen, r.Client)
		}
		if token = page.NextPageToken; token == "" {
			break
		}
	}
	if !reflect.DeepEqual(seen, all) {
		t.Errorf("pages = %v, want every client once %v", seen, all)
	}
	// first holds the first page with its token.
	var first listClientsOut
	s.ok(t, "list_clients", map[string]any{"limit": 1}, &first)
	s.fails(t, "list_clients", map[string]any{"limit": 1, "presence": "active", "page_token": first.NextPageToken})
	s.fails(t, "list_servers", map[string]any{"page_token": first.NextPageToken})

	// now and the rows test the error filter across pages: ok, cancelled, and input_required rows sit between errors.
	now := time.Now().Add(-time.Minute).UnixMilli()
	s.e.insertCalls(
		db.InsertCallRecordParams{ID: "e1", StartedAt: now - 1, Kind: "tool", Name: "x", Outcome: "tool_error"},
		db.InsertCallRecordParams{ID: "o1", StartedAt: now - 2, Kind: "tool", Name: "x", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "e2", StartedAt: now - 3, Kind: "tool", Name: "x", Outcome: "timeout"},
		db.InsertCallRecordParams{ID: "o2", StartedAt: now - 4, Kind: "tool", Name: "x", Outcome: "ok"},
		db.InsertCallRecordParams{ID: "x1", StartedAt: now - 5, Kind: "tool", Name: "x", Outcome: "cancelled"},
		db.InsertCallRecordParams{ID: "x2", StartedAt: now - 6, Kind: "tool", Name: "x", Outcome: "input_required"},
		db.InsertCallRecordParams{ID: "e3", StartedAt: now - 7, Kind: "tool", Name: "x", Outcome: "denied"},
	)
	// ids collects the call IDs over all pages of the error filter.
	ids, token := []string{}, ""
	for {
		// args holds the page request.
		args := map[string]any{"outcome": "error", "limit": 2}
		if token != "" {
			args["page_token"] = token
		}
		// page holds one page.
		var page searchCallsOut
		s.ok(t, "search_calls", args, &page)
		// r holds one row.
		for _, r := range page.Calls {
			ids = append(ids, r.ID)
		}
		if token = page.NextPageToken; token == "" {
			break
		}
	}
	if want := []string{"e1", "e2", "e3"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("search_calls error pages = %v, want %v", ids, want)
	}
}

func TestSystemTools_ConfirmGating(t *testing.T) {
	s := newSysEnv(t, "manage")
	ciID, _ := newClient(t, s.e, s.cookie, "ci", "default")
	// before holds the client row before the calls.
	before, _ := s.e.st.GetClient(s.e.ctx, ciID)
	// preview holds the delete preview.
	var preview deleteOut
	s.ok(t, "delete", map[string]any{"kind": "client", "name": "ci"}, &preview)
	if preview.Deleted || preview.WouldDelete == "" || preview.ConfirmHint == "" {
		t.Errorf("delete preview = %+v, want would_delete and confirm_hint without deletion", preview)
	}
	// revoke holds the revocation preview.
	var revoke saveClientOut
	s.ok(t, "save_client", map[string]any{"action": "update", "client": "ci", "revoke_token": true}, &revoke)
	if revoke.Changed || revoke.Token != "active" {
		t.Errorf("revoke preview = %+v, want no change", revoke)
	}
	// after holds the client row after the previews.
	after, err := s.e.st.GetClient(s.e.ctx, ciID)
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Fatalf("client after previews = %+v (%v), want unchanged %+v", after, err, before)
	}
	s.ok(t, "save_client", map[string]any{"action": "update", "client": "ci", "revoke_token": true, "confirm": true}, &revoke)
	if after, _ := s.e.st.GetClient(s.e.ctx, ciID); len(after.TokenHash) != 0 || revoke.Token != "none" || !revoke.Disconnected {
		t.Errorf("confirmed revoke: row %+v, output %+v, want no token hash", after, revoke)
	}
}

func TestSystemTools_SelfProtection(t *testing.T) {
	s := newSysEnv(t, "manage")
	s.e.addRemote(s.cookie, "aaa")
	// beforeClient and beforeRules hold the caller rows before the calls.
	beforeClient, _ := s.e.st.GetClient(s.e.ctx, s.clientID)
	beforeRules, _ := s.e.st.ListProfileRules(s.e.ctx, s.profileID)
	beforeProfile, _ := s.e.st.GetProfile(s.e.ctx, s.profileID)
	// cases holds each blocked call.
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"save_client", map[string]any{"action": "update", "client": "agent", "name": "renamed"}},
		{"save_client", map[string]any{"action": "update", "client": s.clientID, "revoke_token": true, "confirm": true}},
		{"delete", map[string]any{"kind": "client", "name": "agent", "confirm": true}},
		{"save_profile", map[string]any{"action": "update", "profile": "agents", "server": "*", "access": "off"}},
		{"save_profile", map[string]any{"action": "update", "profile": "agents", "name": "wider"}},
		{"delete", map[string]any{"kind": "profile", "name": s.profileID, "confirm": true}},
		{"save_server", map[string]any{"action": "create", "server": "ccc", "kind": "remote", "url": "http://127.0.0.1:1/mcp", "profiles": []string{"agents"}}},
	}
	// c holds one case; the error text is product wording, so the rows below prove the refusal.
	for _, c := range cases {
		s.fails(t, c.tool, c.args)
	}
	afterClient, _ := s.e.st.GetClient(s.e.ctx, s.clientID)
	afterRules, _ := s.e.st.ListProfileRules(s.e.ctx, s.profileID)
	afterProfile, _ := s.e.st.GetProfile(s.e.ctx, s.profileID)
	if !reflect.DeepEqual(afterClient, beforeClient) || !reflect.DeepEqual(afterRules, beforeRules) || !reflect.DeepEqual(afterProfile, beforeProfile) {
		t.Errorf("caller rows changed: client %+v, rules %+v, profile %+v", afterClient, afterRules, afterProfile)
	}
	if _, err := s.e.st.GetServerBySlug(s.e.ctx, "ccc"); err == nil {
		t.Errorf("server ccc exists after the blocked create")
	}
	// The session survives: a blocked change does not disconnect the caller.
	s.ok(t, "status", nil, nil)
}

func TestSystemTools_SecretSentinel(t *testing.T) {
	// recordsMu guards records.
	var recordsMu sync.Mutex
	// records collects every call record of the gateway.
	var records []gateway.CallEvent
	s := newSysEnvOpts(t, "manage", envOpts{onCall: func(ev gateway.CallEvent) {
		recordsMu.Lock()
		defer recordsMu.Unlock()
		records = append(records, ev)
	}})
	// marker is the sentinel in every secret, literal, and token value.
	const marker = "SBMARK7f3a"
	aaa := s.e.addRemote(s.cookie, "aaa")
	if r := s.e.do(http.MethodPost, "/api/v1/secrets", map[string]string{"name": "api", "value": marker + "-secret"}, s.cookie); r.status != http.StatusCreated {
		t.Fatalf("create secret = %d: %s", r.status, r.body)
	}
	if err := s.e.st.SaveOAuthState(s.e.ctx, aaa, []byte(`{"token":{"access_token":"`+marker+`-oauth"}}`)); err != nil {
		t.Fatalf("SaveOAuthState() = %v", err)
	}
	// outputs collects every tool result as JSON.
	var outputs []string
	// run calls one tool that must succeed and keeps its output.
	run := func(name string, args map[string]any) {
		outputs = append(outputs, s.ok(t, name, args, nil))
	}
	run("save_server", map[string]any{"action": "update", "server": "aaa", "headers": []string{"X-Literal: " + marker + "-header", "X-Secret: secret:api"}})
	run("save_server", map[string]any{"action": "create", "server": "box", "kind": "container-stdio", "image": "example/box:1", "enabled": false,
		"env": []string{"PLAIN=" + marker + "-env", "TAGGED=literal:" + marker + "-env2", "KEY=secret:api"}})
	run("status", nil)
	run("list_servers", map[string]any{"detail": "full", "limit": 5})
	run("read_server_logs", map[string]any{"server": "box"})
	run("search_calls", map[string]any{"since": "1d"})
	run("search_calls", map[string]any{"group_by": "client"})
	run("list_activity", map[string]any{"since": "1d"})
	run("list_clients", map[string]any{"detail": "full", "limit": 5})
	run("list_profiles", map[string]any{"detail": "full", "limit": 5})
	run("control_server", map[string]any{"server": "box", "action": "stop"})
	run("save_client", map[string]any{"action": "create", "client": "ci"})
	run("save_client", map[string]any{"action": "update", "client": "ci", "description": "x"})
	run("save_profile", map[string]any{"action": "create", "profile": "ops", "server": "aaa", "access": "all"})
	run("delete", map[string]any{"kind": "server", "name": "box"})
	run("delete", map[string]any{"kind": "profile", "name": "ops"})
	// Malformed env and header entries fail without their text.
	outputs = append(outputs,
		s.fails(t, "save_server", map[string]any{"action": "update", "server": "aaa", "headers": []string{"X-Bad " + marker + "-badheader"}}),
		s.fails(t, "save_server", map[string]any{"action": "create", "server": "bad", "kind": "container-stdio", "image": "example/box:1",
			"enabled": false, "env": []string{"PLAIN=ok", marker + "-badenv"}}))
	// A schema failure quotes the input in its answer to the caller, so only
	// the call record below must stay clean.
	_, _ = s.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "signalbox__save_server", Arguments: map[string]any{
		"action": "create", "server": "big", "kind": "container-stdio", "image": "example/box:1", "enabled": false,
		"env": []string{"BIG=" + marker + strings.Repeat("x", 4100)},
	}})
	// A remote URL with a credential in its query is not searchable.
	run("save_server", map[string]any{"action": "update", "server": "aaa", "url": s.e.upstreams[0].URL + "?key=" + marker + "-url"})
	// byURL holds the search for the query credential; its text repeats the query, so it is not an output to scan.
	var byURL listServersOut
	s.ok(t, "list_servers", map[string]any{"query": marker}, &byURL)
	if byURL.Total != 0 {
		t.Errorf("list_servers query of the URL credential = %d servers, want 0", byURL.Total)
	}
	// activity holds every activity event as JSON.
	activity := s.e.do(http.MethodGet, "/api/v1/activity?limit=100", nil, s.cookie)
	outputs = append(outputs, string(activity.body))
	recordsMu.Lock()
	// ev holds one call record.
	for _, ev := range records {
		// raw holds the record as JSON.
		raw, _ := json.Marshal(ev)
		outputs = append(outputs, string(raw))
	}
	// recorded counts the Signalbox call records, so the scan cannot pass on an unconnected recorder.
	recorded := len(records)
	recordsMu.Unlock()
	if recorded < 20 {
		t.Fatalf("call records = %d, want one per Signalbox call", recorded)
	}
	// o holds one output.
	for _, o := range outputs {
		if strings.Contains(o, marker) || strings.Contains(o, s.token) || strings.Contains(o, s.token[:8]) {
			t.Fatalf("tool output, call record, or activity event leaks a secret, literal, or token: %s", o)
		}
	}
	// full holds the server rows to prove the references are listed without values.
	var full listServersOut
	s.ok(t, "list_servers", map[string]any{"query": "box", "detail": "full", "limit": 5}, &full)
	if want := []string{"PLAIN=literal", "TAGGED=literal", "KEY=secret:api"}; len(full.Servers) != 1 || !reflect.DeepEqual(full.Servers[0].Env, want) {
		t.Errorf("box env = %+v, want %v", full.Servers, want)
	}
}

func TestSystemTools_VolumeNamespace(t *testing.T) {
	s := newSysEnv(t, "manage")
	// id holds the install ID; TDS 5.4.2 makes its last 6 characters in lower case the tag.
	id := s.e.st.InstallID()
	// prefix is the namespace of the volumes that the tools create.
	prefix := "sb-" + strings.ToLower(id[len(id)-6:]) + "-"
	// The gateway data volume gets the namespace; a name that has it keeps it.
	s.ok(t, "save_server", map[string]any{"action": "create", "server": "box", "kind": "container-stdio", "image": "example/box:1",
		"enabled": false, "volumes": []string{"signalbox-data:/data", prefix + "cache:/cache:rw"}}, nil)
	// full holds the server row with its stored mounts.
	var full listServersOut
	s.ok(t, "list_servers", map[string]any{"query": "box", "detail": "full", "limit": 5}, &full)
	if want := []string{prefix + "signalbox-data:/data:ro", prefix + "cache:/cache:rw"}; len(full.Servers) != 1 ||
		full.Servers[0].Runtime == nil || !reflect.DeepEqual(full.Servers[0].Runtime.Mounts, want) {
		t.Errorf("box mounts = %+v, want %v", full.Servers, want)
	}
}

func TestReasonText_DropsURLCredentials(t *testing.T) {
	// cases maps each failure reason to the text that the tools return.
	cases := map[string]string{
		`Post "https://user:pw@mcp.example.com/v1/mcp?key=abc#top": dial tcp: connection refused`: `Post "https://mcp.example.com/…": dial tcp: connection refused`,
		"GET http://a.example/x?t=1 and ws://b.example:8080/?u=2 failed":                          "GET http://a.example/… and ws://b.example:8080/… failed",
		`Post "https://mcp.zapier.com/api/mcp/s/SECRETPATH/mcp": EOF`:                             `Post "https://mcp.zapier.com/…": EOF`,
		"http://[::1 bad":                   "http://… bad",
		"connection refused":                "connection refused",
		"see https://user@host.example/p?q": "see https://host.example/…",
	}
	// in and want hold one case.
	for in, want := range cases {
		if got := reasonText(in); got != want {
			t.Errorf("reasonText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSystemTools_Payloads(t *testing.T) {
	s := newSysEnv(t, "read")
	// at is a start time inside the default since of 1h.
	at := time.Now().Add(-time.Minute).UnixMilli()
	// long holds an argument longer than the list bound.
	long := strings.Repeat("x", 3000)
	s.e.insertCalls(
		db.InsertCallRecordParams{ID: "p1", StartedAt: at - 1, Kind: "tool", Name: "s__echo", Outcome: "ok", ServerID: "s",
			Payload: `{"arguments":{"q":1},"result":{"isError":false},"truncated":false}`},
		db.InsertCallRecordParams{ID: "p2", StartedAt: at - 2, Kind: "tool", Name: "s__echo", Outcome: "ok", ServerID: "s"},
		db.InsertCallRecordParams{ID: "p3", StartedAt: at - 3, Kind: "tool", Name: "signalbox__status", Outcome: "ok", ServerID: "signalbox"},
		db.InsertCallRecordParams{ID: "p4", StartedAt: at - 4, Kind: "tool", Name: "s__echo", Outcome: "ok", ServerID: "s",
			Payload: `{"arguments":{"text":"` + long + `"},"result":null,"truncated":false}`},
	)
	// off holds the result while capture is off.
	var off searchCallsOut
	raw := s.ok(t, "search_calls", map[string]any{"include_payloads": true}, &off)
	if off.PayloadCapture || len(off.Calls) != 4 || strings.Contains(raw, `"arguments"`) || strings.Contains(raw, `"payload"`) {
		t.Errorf("capture off: %s, want 4 rows without payload fields", raw)
	}
	if err := s.e.st.SetSetting(s.e.ctx, store.SettingPayloadCapture, "true"); err != nil {
		t.Fatalf("SetSetting() = %v", err)
	}
	// on holds the result while capture is on.
	var on searchCallsOut
	s.ok(t, "search_calls", map[string]any{"include_payloads": true}, &on)
	// byID maps call IDs to rows.
	byID := map[string]callRow{}
	// r holds one row.
	for _, r := range on.Calls {
		byID[r.ID] = r
	}
	if r := byID["p1"]; r.Payload != "captured" || r.Arguments == nil || *r.Arguments != `{"q":1}` || r.Result == nil || *r.Result != `{"isError":false}` {
		t.Errorf("p1 = %+v, want the captured arguments and result", r)
	}
	if r := byID["p2"]; r.Payload != "not_captured" || r.Arguments != nil {
		t.Errorf("p2 = %+v, want not_captured without arguments", r)
	}
	if r := byID["p3"]; r.Payload != "not_recorded" || r.Arguments != nil {
		t.Errorf("p3 = %+v, want not_recorded without arguments", r)
	}
	if r := byID["p4"]; !r.PayloadTruncated || r.Arguments == nil || len([]rune(*r.Arguments)) != 2001 {
		t.Errorf("p4 in a list: truncated %v, %d characters, want truncated at 2000 plus the mark", r.PayloadTruncated, len([]rune(deref(r.Arguments))))
	}
	// one holds the call_id result of p4.
	var one searchCallsOut
	s.ok(t, "search_calls", map[string]any{"call_id": "p4"}, &one)
	if len(one.Calls) != 1 || one.Calls[0].PayloadTruncated || deref(one.Calls[0].Arguments) != `{"text":"`+long+`"}` {
		t.Errorf("call_id p4 = %+v, want the full arguments", one.Calls)
	}
	s.fails(t, "search_calls", map[string]any{"call_id": "missing"})
}

// deref returns the value of a string pointer, or empty.
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestSystemTools_ValidationParity(t *testing.T) {
	s := newSysEnv(t, "manage")
	// r holds the HTTP response for a call timeout below the minimum.
	r := s.e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "slow", "displayName": "slow", "enabled": false, "profileIds": []string{}, "callTimeoutMs": 500,
		"spec": echoSpec("http://127.0.0.1:1/mcp"),
	}, s.cookie)
	if r.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(r.locations(t), []string{"body.callTimeoutMs"}) {
		t.Fatalf("HTTP create = %d %s, want 422 at body.callTimeoutMs", r.status, r.body)
	}
	// text holds the tool error for the same body.
	text := s.fails(t, "save_server", map[string]any{"action": "create", "server": "slow", "kind": "remote", "enabled": false,
		"url": "http://127.0.0.1:1/mcp", "transport": "streamable-http", "call_timeout_ms": 500})
	if !strings.Contains(text, `"call_timeout_ms"`) {
		t.Errorf("save_server error = %q, want the parameter call_timeout_ms", text)
	}
	if _, err := s.e.st.GetServerBySlug(s.e.ctx, "slow"); err == nil {
		t.Errorf("server slow exists after the rejected create")
	}
}

func TestSystemTools_EcosystemChangeDropsRuntimeVersion(t *testing.T) {
	s := newSysEnv(t, "manage")
	// r holds the HTTP response for a PyPI server with a runtime version.
	r := s.e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "py", "displayName": "py", "enabled": false, "profileIds": []string{},
		"spec": map[string]any{"kind": "package", "env": []any{},
			"package": map[string]any{"ecosystem": "pypi", "name": "pkg", "version": "", "runtimeVersion": "python3.12", "args": []string{}},
			"runtime": map[string]any{"cpus": 1, "memoryMiB": 1024, "network": "network", "mounts": []any{},
				"readOnlyRootFs": false, "keepDefaultCapabilities": false}},
	}, s.cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("HTTP create = %d %s, want 201", r.status, r.body)
	}
	s.ok(t, "save_server", map[string]any{"action": "update", "server": "py", "ecosystem": "npm"}, nil)
	// row holds the stored server.
	row, err := s.e.st.GetServerBySlug(s.e.ctx, "py")
	if err != nil {
		t.Fatal(err)
	}
	// spec holds the stored package source.
	var spec struct {
		Package map[string]any `json:"package"`
	}
	if err := json.Unmarshal([]byte(row.Spec), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Package["ecosystem"] != "npm" || spec.Package["runtimeVersion"] != nil {
		t.Fatalf("stored package = %v, want ecosystem npm without runtimeVersion", spec.Package)
	}
}

func TestSystemTools_ActivityActorClient(t *testing.T) {
	s := newSysEnv(t, "operate")
	s.e.addRemote(s.cookie, "aaa")
	s.ok(t, "control_server", map[string]any{"server": "aaa", "action": "stop"}, nil)
	// page holds the server.stopped events.
	var page ActivityPage
	s.e.do(http.MethodGet, "/api/v1/activity?type=server.stopped", nil, s.cookie).decode(t, &page)
	if len(page.Items) != 1 || page.Items[0].Actor != "client" || !strings.Contains(page.Items[0].Summary, "agent") {
		t.Fatalf("server.stopped events = %+v, want one with actor client by agent", page.Items)
	}
}

func TestSystemTools_ControlServerWait(t *testing.T) {
	s := newSysEnv(t, "operate")
	aaa := s.e.addRemote(s.cookie, "aaa")
	// before is the time before the restart; the returned state must be newer.
	before := time.Now()
	// settled holds the restart output.
	var settled controlServerOut
	s.ok(t, "control_server", map[string]any{"server": "aaa", "action": "restart", "wait_seconds": 15}, &settled)
	if st, _ := s.e.mgr.Status(aaa); !settled.Settled || settled.State != "ready" || st.ChangedAt.Before(before) {
		t.Errorf("restart = %+v, state changed at %v, want settled and ready after the restart at %v", settled, st.ChangedAt, before)
	}
	// started holds the start of a server that is ready already: nothing changes, so it settles at once.
	var started controlServerOut
	s.ok(t, "control_server", map[string]any{"server": "aaa", "action": "start", "wait_seconds": 5}, &started)
	if !started.Settled || started.State != "ready" {
		t.Errorf("start of a ready server = %+v, want settled and ready", started)
	}
	// stopped holds the stop output, which waits for disabled.
	var stopped controlServerOut
	s.ok(t, "control_server", map[string]any{"server": "aaa", "action": "stop", "wait_seconds": 5}, &stopped)
	if !stopped.Settled || stopped.State != "disabled" {
		t.Errorf("stop = %+v, want settled and disabled", stopped)
	}
	// stop releases the hanging requests first at cleanup, so the fixture can close.
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	// hang accepts connections and answers only at cleanup, so the server stays connecting.
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	s.e.upstreams = append(s.e.upstreams, hang)
	if r := s.e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "hang", "displayName": "hang", "enabled": false, "profileIds": []string{}, "spec": echoSpec(hang.URL),
	}, s.cookie); r.status != http.StatusCreated {
		t.Fatalf("create hang = %d: %s", r.status, r.body)
	}
	// timeout holds the start output.
	var timeout controlServerOut
	s.ok(t, "control_server", map[string]any{"server": "hang", "action": "start", "wait_seconds": 0}, &timeout)
	if timeout.Settled || timeout.State == "ready" || timeout.State == "failed" {
		t.Errorf("start of a hanging server = %+v, want not settled", timeout)
	}
}
