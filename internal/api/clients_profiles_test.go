// Contract: client, profile, and settings changes through the admin API take
// effect on /mcp at once: a created token authenticates, a rotated or
// deleted token stops working and its open session ends, a profile edit or
// profile move ends the sessions of the affected clients and re-syncs the
// exposed tools, a separator change renames exposed tools, the preview
// returns the literal exposed names and the client instructions without
// saving and counts both in its token estimate, and the built-in
// client and profile cannot be deleted.
// Defect: a missing Cache.Reload keeps a revoked token valid, a missing
// DisconnectClient keeps a stale session open, a missing SyncAll leaves old
// tool names, and a delete without the in-use check strands clients.
// No stronger existing test covers this: gateway tests change the store
// directly and never go through the admin API calls that must reload,
// disconnect, and sync.
package api

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
	"signalbox/internal/store/db"
)

// echoTools returns the six fixture tool names behind a slug and separator.
func echoTools(slug, sep string) []string {
	// out holds the prefixed names in sorted order.
	out := []string{}
	// n holds one upstream tool name.
	for _, n := range []string{"add_tool", "ask_name", "echo", "fail", "progress", "slow"} {
		out = append(out, slug+sep+n)
	}
	return out
}

// newClient creates a client through the API and returns its ID and token.
func newClient(t *testing.T, e *env, cookie, name, profileID string) (id, token string) {
	t.Helper()
	// r holds the create response.
	r := e.do(http.MethodPost, "/api/v1/clients", map[string]string{"name": name, "profileId": profileID}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create client status = %d: %s", r.status, r.body)
	}
	// c holds the created client with its token.
	var c struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	r.decode(t, &c)
	return c.ID, c.Token
}

func TestClients_TokenLifecycle(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	id, token := newClient(t, e, cookie, "cursor", "default")
	if !strings.HasPrefix(token, "sb_") || len(token) != 46 {
		t.Fatalf("token = %q, want sb_ plus 43 base64url characters", token)
	}
	// got holds the client read back.
	var got map[string]any
	e.do(http.MethodGet, "/api/v1/clients/"+id, nil, cookie).decode(t, &got)
	if _, has := got["token"]; has || got["tokenPrefix"] != token[:8] {
		t.Fatalf("client = %v, want tokenPrefix %q and no token field", got, token[:8])
	}
	e.do(http.MethodGet, "/api/v1/clients", nil, cookie)
	// Only the create response may carry the token.
	if n := e.occurrences(token); n != 1 {
		t.Fatalf("token appears in %d responses, want 1 (the create response)", n)
	}
	// old is a legacy session that authenticates with the first token.
	old, err := e.dial(token, true)
	if err != nil {
		t.Fatalf("dial with the created token = %v", err)
	}
	t.Cleanup(func() { _ = old.Close() })
	if names := toolNames(t, old); !reflect.DeepEqual(names, echoTools("aaa", "__")) {
		t.Fatalf("tools = %v, want the aaa tools", names)
	}
	// rotated holds the rotate response.
	var rotated struct {
		Token string `json:"token"`
	}
	r := e.do(http.MethodPost, "/api/v1/clients/"+id+"/rotate", nil, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("rotate status = %d: %s", r.status, r.body)
	}
	r.decode(t, &rotated)
	if rotated.Token == token || !strings.HasPrefix(rotated.Token, "sb_") {
		t.Fatalf("rotated token = %q, want a new sb_ token", rotated.Token)
	}
	// bearer holds the Authorization header of the old token.
	if r := e.do(http.MethodPost, "/mcp", nil, "", "Authorization", "Bearer "+token); r.status != http.StatusUnauthorized {
		t.Fatalf("/mcp with the old token = %d, want 401", r.status)
	}
	if _, err := old.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("old legacy session still works after rotate")
	}
	// fresh is a session with the new token.
	fresh, err := e.dial(rotated.Token, true)
	if err != nil {
		t.Fatalf("dial with the rotated token = %v", err)
	}
	t.Cleanup(func() { _ = fresh.Close() })
	if names := toolNames(t, fresh); len(names) != 6 {
		t.Fatalf("tools with the rotated token = %v, want 6", names)
	}
	if r := e.do(http.MethodDelete, "/api/v1/clients/anonymous", nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("delete anonymous = %d, want 409", r.status)
	}
	if r := e.do(http.MethodPost, "/api/v1/clients/anonymous/rotate", nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("rotate anonymous = %d, want 409", r.status)
	}
	if r := e.do(http.MethodDelete, "/api/v1/clients/"+id, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete client = %d, want 204", r.status)
	}
	if r := e.do(http.MethodPost, "/mcp", nil, "", "Authorization", "Bearer "+rotated.Token); r.status != http.StatusUnauthorized {
		t.Fatalf("/mcp with a deleted client's token = %d, want 401", r.status)
	}
	if _, err := fresh.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session of a deleted client still works")
	}
	if r := e.do(http.MethodPost, "/api/v1/clients", map[string]string{"name": "x", "profileId": "missing"}, cookie); r.status != http.StatusUnprocessableEntity ||
		!reflect.DeepEqual(r.locations(t), []string{"body.profileId"}) {
		t.Fatalf("unknown profile = %d %s, want 422 at body.profileId", r.status, r.body)
	}
}

func TestProfiles_PreviewMoveDelete(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	aaa := e.addRemote(cookie, "aaa")
	bbb := e.addRemote(cookie, "bbb")
	// preview returns the exposed names of a candidate rule set.
	preview := func(rules []map[string]string) resp {
		return e.do(http.MethodPost, "/api/v1/profiles/default/preview", map[string]any{"rules": rules}, cookie)
	}
	// tools decodes the preview names.
	tools := func(r resp) []string {
		var out struct {
			Tools []string `json:"tools"`
		}
		r.decode(t, &out)
		return out.Tools
	}
	if got := tools(preview([]map[string]string{{"kind": "server", "serverId": bbb}})); !reflect.DeepEqual(got, echoTools("bbb", "__")) {
		t.Fatalf("preview server rule = %v, want the bbb tools", got)
	}
	if got := tools(preview([]map[string]string{{"kind": "tool", "serverId": aaa, "toolName": "echo"}})); !reflect.DeepEqual(got, []string{"aaa__echo"}) {
		t.Fatalf("preview tool rule = %v, want [aaa__echo]", got)
	}
	if got := tools(preview([]map[string]string{})); len(got) != 0 {
		t.Fatalf("preview of no rules = %v, want empty (deny by default)", got)
	}
	// disabling echo removes it from a server rule preview.
	if r := e.do(http.MethodPut, "/api/v1/servers/"+aaa+"/tools/echo/settings", toolSettings(false), cookie); r.status != http.StatusNoContent {
		t.Fatalf("tool settings status = %d: %s", r.status, r.body)
	}
	if r := e.do(http.MethodPut, "/api/v1/servers/"+aaa+"/tools/nope/settings", toolSettings(false), cookie); r.status != http.StatusNotFound {
		t.Fatalf("unknown tool settings = %d, want 404", r.status)
	}
	if got := tools(preview([]map[string]string{{"kind": "server", "serverId": aaa}})); !reflect.DeepEqual(got, []string{"aaa__add_tool", "aaa__ask_name", "aaa__fail", "aaa__progress", "aaa__slow"}) {
		t.Fatalf("preview after disabling echo = %v", got)
	}
	if r := preview([]map[string]string{{"kind": "server", "serverId": "missing"}}); r.status != http.StatusUnprocessableEntity ||
		!reflect.DeepEqual(r.locations(t), []string{"body.rules[0].serverId"}) {
		t.Fatalf("preview unknown server = %d %s, want 422 at body.rules[0].serverId", r.status, r.body)
	}
	if r := preview([]map[string]string{{"kind": "tool", "serverId": aaa}}); r.status != http.StatusUnprocessableEntity ||
		!reflect.DeepEqual(r.locations(t), []string{"body.rules[0].toolName"}) {
		t.Fatalf("preview tool rule without name = %d %s, want 422 at body.rules[0].toolName", r.status, r.body)
	}
	// profile is the custom profile with a rule for aaa.
	var profile struct {
		ID string `json:"id"`
	}
	r := e.do(http.MethodPost, "/api/v1/profiles", map[string]any{
		"name": "Team", "description": "d", "rules": []map[string]string{{"kind": "server", "serverId": aaa}},
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create profile status = %d: %s", r.status, r.body)
	}
	r.decode(t, &profile)
	_, token := newClient(t, e, cookie, "team-agent", profile.ID)
	// cs is an open legacy session on the profile.
	cs, err := e.dial(token, true)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	if names := toolNames(t, cs); len(names) != 5 || names[0] != "aaa__add_tool" {
		t.Fatalf("tools on the profile = %v, want the five enabled aaa tools", names)
	}
	// Editing the rules ends the session and the reconnect sees the new set.
	r = e.do(http.MethodPut, "/api/v1/profiles/"+profile.ID, map[string]any{
		"name": "Team", "rules": []map[string]string{{"kind": "server", "serverId": bbb}},
	}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("update profile status = %d: %s", r.status, r.body)
	}
	if _, err := cs.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session survived a profile edit")
	}
	cs2, err := e.dial(token, true)
	if err != nil {
		t.Fatalf("redial = %v", err)
	}
	t.Cleanup(func() { _ = cs2.Close() })
	if names := toolNames(t, cs2); !reflect.DeepEqual(names, echoTools("bbb", "__")) {
		t.Fatalf("tools after the profile edit = %v, want the bbb tools", names)
	}
	if r := e.do(http.MethodDelete, "/api/v1/profiles/default", nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("delete default = %d, want 409", r.status)
	}
	if r := e.do(http.MethodDelete, "/api/v1/profiles/"+profile.ID, nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("delete profile in use = %d, want 409", r.status)
	}
	// Moving the client to default ends the session again; the profile is then free.
	var clients []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	e.do(http.MethodGet, "/api/v1/clients", nil, cookie).decode(t, &clients)
	// teamID holds the ID of the team client.
	teamID := ""
	for _, c := range clients {
		if c.Name == "team-agent" {
			teamID = c.ID
		}
	}
	if r := e.do(http.MethodPut, "/api/v1/clients/"+teamID, map[string]string{"name": "team-agent", "profileId": "default"}, cookie); r.status != http.StatusOK {
		t.Fatalf("move client status = %d: %s", r.status, r.body)
	}
	if _, err := cs2.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session survived a profile move")
	}
	if r := e.do(http.MethodDelete, "/api/v1/profiles/"+profile.ID, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete free profile = %d, want 204", r.status)
	}
}

func TestClients_RotateCancelsInFlightCall(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	id, token := newClient(t, e, cookie, "c", "default")
	// firstProgress proves the call reached the upstream before the rotate.
	firstProgress := make(chan struct{}, 1)
	cs, err := e.dialWith(token, false, &mcp.ClientOptions{
		ProgressNotificationHandler: func(context.Context, *mcp.ProgressNotificationClientRequest) {
			select {
			case firstProgress <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	// callErr carries the outcome of the long call.
	callErr := make(chan error, 1)
	go func() {
		// params asks for 500 paced notifications, about 5 s if not cancelled.
		params := &mcp.CallToolParams{Name: "aaa__progress", Arguments: map[string]any{"n": 500}}
		params.SetProgressToken(int64(7))
		_, err := cs.CallTool(context.Background(), params)
		callErr <- err
	}()
	select {
	case <-firstProgress:
	case <-time.After(20 * time.Second):
		t.Fatalf("no progress notification from the in-flight call")
	}
	if r := e.do(http.MethodPost, "/api/v1/clients/"+id+"/rotate", nil, cookie); r.status != http.StatusOK {
		t.Fatalf("rotate status = %d: %s", r.status, r.body)
	}
	select {
	case err := <-callErr:
		if err == nil {
			t.Fatalf("in-flight call succeeded after rotate, want cancellation")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("in-flight call still running 3 s after rotate")
	}
}

func TestSettings_ExtraAllowedHostsValidation(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// bad holds each invalid entry with its error location.
	for i, bad := range []string{"box.lan:8080", "https://box.lan"} {
		// r holds the response for a list with the bad entry second.
		r := e.do(http.MethodPatch, "/api/v1/settings", map[string]any{"extraAllowedHosts": []string{"ok.lan", bad}}, cookie)
		if r.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(r.locations(t), []string{"body.extraAllowedHosts[1]"}) {
			t.Fatalf("case %d %q = %d %s, want 422 at body.extraAllowedHosts[1]", i, bad, r.status, r.body)
		}
	}
	if r := e.do(http.MethodPatch, "/api/v1/settings", map[string]any{"extraAllowedHosts": []string{"box.lan", "192.168.1.5"}}, cookie); r.status != http.StatusOK {
		t.Fatalf("valid hosts status = %d: %s", r.status, r.body)
	}
	// raw holds the stored JSON array that the Host check reads.
	raw, err := e.st.GetSetting(e.ctx, store.SettingExtraAllowedHosts)
	if err != nil || raw != `["box.lan","192.168.1.5"]` {
		t.Fatalf("stored hosts = %q, %v; want the two valid entries only", raw, err)
	}
}

func TestProfilePreview_TokenEstimate(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// srv is an enabled server that cannot connect, so its cache stays as stored below.
	r := e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "est", "displayName": "Est", "enabled": true, "profileIds": []string{}, "spec": echoSpec("http://127.0.0.1:1/mcp"),
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create server status = %d: %s", r.status, r.body)
	}
	var srv struct {
		ID string `json:"id"`
	}
	r.decode(t, &srv)
	// tools holds one tool whose exposed definition JSON is 69 bytes:
	// {"name":"est__t1","description":"ab","inputSchema":{"type":"object"}}
	tools, prompts, resources, templates, hash, err := store.MarshalLists(
		[]*mcp.Tool{{Name: "t1", Description: "ab", InputSchema: map[string]any{"type": "object"}}}, nil, nil, nil)
	if err != nil {
		t.Fatalf("MarshalLists() = %v", err)
	}
	if err := e.st.UpsertServerCapabilities(e.ctx, db.UpsertServerCapabilitiesParams{
		ServerID: srv.ID, Tools: tools, Prompts: prompts, Resources: resources, Templates: templates, Hash: hash, ServerInfo: "{}",
		Instructions: "Use t1 first.",
	}); err != nil {
		t.Fatalf("UpsertServerCapabilities() = %v", err)
	}
	r = e.do(http.MethodPost, "/api/v1/profiles/default/preview", map[string]any{"rules": []map[string]string{{"kind": "all"}}}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("preview status = %d: %s", r.status, r.body)
	}
	var out struct {
		Tools         []string `json:"tools"`
		Instructions  string   `json:"instructions"`
		TokenEstimate int      `json:"tokenEstimate"`
	}
	r.decode(t, &out)
	if !reflect.DeepEqual(out.Tools, []string{"est__t1"}) {
		t.Fatalf("preview tools = %v, want [est__t1]", out.Tools)
	}
	// The instructions name the server with its prefix and carry the stored upstream text.
	if !strings.Contains(out.Instructions, "\n- est__ (Est)\n") || !strings.Contains(out.Instructions, "\nUse t1 first.\n") {
		t.Fatalf("preview instructions = %q, want the est__ line and the upstream text", out.Instructions)
	}
	// The estimate counts the 69 definition bytes and the instruction bytes, divided by 4 and rounded up.
	if want := (69 + len(out.Instructions) + 3) / 4; out.TokenEstimate != want {
		t.Fatalf("preview estimate = %d, want %d", out.TokenEstimate, want)
	}
}

// TestSettings_DefaultCallTimeout checks the default of 120000 ms, the
// 1000 to 600000 range (422 at body.defaultCallTimeoutMs on both sides), and
// that a stored value is read back. A missing range check would let the UI
// store a timeout that cancels every call at once.
func TestSettings_DefaultCallTimeout(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// got holds the setting read back.
	var got struct {
		DefaultCallTimeoutMs int `json:"defaultCallTimeoutMs"`
	}
	e.do(http.MethodGet, "/api/v1/settings", nil, cookie).decode(t, &got)
	if got.DefaultCallTimeoutMs != 120000 {
		t.Fatalf("default timeout = %d, want 120000", got.DefaultCallTimeoutMs)
	}
	// v holds one out-of-range value.
	for _, v := range []int{999, 600001} {
		if r := e.do(http.MethodPatch, "/api/v1/settings", map[string]int{"defaultCallTimeoutMs": v}, cookie); r.status != http.StatusUnprocessableEntity ||
			!reflect.DeepEqual(r.locations(t), []string{"body.defaultCallTimeoutMs"}) {
			t.Fatalf("timeout %d = %d %s, want 422 at body.defaultCallTimeoutMs", v, r.status, r.body)
		}
	}
	if r := e.do(http.MethodPatch, "/api/v1/settings", map[string]int{"defaultCallTimeoutMs": 1000}, cookie); r.status != http.StatusOK {
		t.Fatalf("patch timeout = %d: %s", r.status, r.body)
	}
	e.do(http.MethodGet, "/api/v1/settings", nil, cookie).decode(t, &got)
	if got.DefaultCallTimeoutMs != 1000 {
		t.Fatalf("stored timeout = %d, want 1000", got.DefaultCallTimeoutMs)
	}
	if stored, err := e.st.GetSetting(e.ctx, "default_call_timeout_ms"); err != nil || stored != "1000" {
		t.Fatalf("stored key = %q, %v; want 1000", stored, err)
	}
}

func TestSettings_SeparatorChangeRenamesTools(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	_, token := newClient(t, e, cookie, "c", "default")
	if r := e.do(http.MethodPatch, "/api/v1/settings", map[string]string{"toolSeparator": "::"}, cookie); r.status != http.StatusUnprocessableEntity ||
		!reflect.DeepEqual(r.locations(t), []string{"body.toolSeparator"}) {
		t.Fatalf("invalid separator = %d %s, want 422 at body.toolSeparator", r.status, r.body)
	}
	if r := e.do(http.MethodPatch, "/api/v1/settings", map[string]any{
		"toolSeparator": "-", "payloadCapture": true, "metricsEnabled": true, "extraAllowedHosts": []string{"box.lan"},
	}, cookie); r.status != http.StatusOK {
		t.Fatalf("patch settings = %d: %s", r.status, r.body)
	}
	// st holds the settings read back.
	var st struct {
		ToolSeparator     string   `json:"toolSeparator"`
		ClientAuthMode    string   `json:"clientAuthMode"`
		PayloadCapture    bool     `json:"payloadCapture"`
		MetricsEnabled    bool     `json:"metricsEnabled"`
		ExtraAllowedHosts []string `json:"extraAllowedHosts"`
	}
	e.do(http.MethodGet, "/api/v1/settings", nil, cookie).decode(t, &st)
	if st.ToolSeparator != "-" || st.ClientAuthMode != "token" || !st.PayloadCapture || !st.MetricsEnabled || !reflect.DeepEqual(st.ExtraAllowedHosts, []string{"box.lan"}) {
		t.Fatalf("settings = %+v, want separator - token auth capture on box.lan", st)
	}
	cs, err := e.dial(token, false)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	if names := toolNames(t, cs); !reflect.DeepEqual(names, echoTools("aaa", "-")) {
		t.Fatalf("tools after the separator change = %v, want aaa-* names", names)
	}
}
