// Contract: the tool settings and preset operations store an alias, a
// description override, and parameter presets per server; a profile client
// sees the aliased tool name, the changed description, and each preset as its
// own tool whose schema lacks the fixed parameters, and a preset call sends
// the fixed values upstream over the downstream values. The API rejects names
// that collide with a tool, alias, or preset of the server (409) and fixed
// arguments that are no parameter of the base tool (422), and each write
// records an activity event.
// Defect: a name collision that reaches the profile view hides a tool
// silently, a preset that does not override the downstream value lets a client
// change fixed parameters, and a schema that keeps the fixed parameter lets
// the model fill it.
// No stronger existing test covers this: the policy tests build views from
// literal inputs and never see the stored rows, the HTTP validation, or a
// live /mcp session.
package api

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// toolSettings returns a complete tool settings body without overrides.
func toolSettings(enabled bool) map[string]any {
	return map[string]any{"enabled": enabled, "alias": "", "description": "", "descriptionMode": "none"}
}

// putToolSettings sends a tool settings body and returns the response.
func putToolSettings(e *env, cookie, serverID, tool string, body map[string]any) resp {
	return e.do(http.MethodPut, "/api/v1/servers/"+serverID+"/tools/"+tool+"/settings", body, cookie)
}

func TestToolOverrides_ProfileClientSeesAliasDescriptionAndPreset(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	aaa := e.addRemote(cookie, "aaa")
	// profile holds a profile with a server rule for aaa.
	var profile struct {
		ID string `json:"id"`
	}
	e.do(http.MethodPost, "/api/v1/profiles", map[string]any{
		"name": "Team", "rules": []map[string]string{{"kind": "server", "serverId": aaa}},
	}, cookie).decode(t, &profile)
	_, token := newClient(t, e, cookie, "team-agent", profile.ID)

	if r := putToolSettings(e, cookie, aaa, "slow", map[string]any{
		"enabled": true, "alias": "wait", "description": "Extra.", "descriptionMode": "append",
	}); r.status != http.StatusNoContent {
		t.Fatalf("alias settings = %d: %s", r.status, r.body)
	}
	// created holds the new preset.
	var created struct {
		ID string `json:"id"`
	}
	r := e.do(http.MethodPost, "/api/v1/servers/"+aaa+"/presets", map[string]any{
		"toolName": "slow", "name": "quick", "description": "Instant.", "arguments": map[string]any{"ms": 30000},
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create preset = %d: %s", r.status, r.body)
	}
	r.decode(t, &created)
	// Changing only the fixed value must rebind the tool handler: the call below is fast only with ms 0.
	if r := e.do(http.MethodPut, "/api/v1/servers/"+aaa+"/presets/"+created.ID, map[string]any{
		"toolName": "slow", "name": "quick", "description": "Instant.", "arguments": map[string]any{"ms": 0},
	}, cookie); r.status != http.StatusOK {
		t.Fatalf("update preset value = %d: %s", r.status, r.body)
	}

	cs, err := e.dial(token, true)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	// tools holds the listed tools by name.
	tools, err := cs.ListTools(e.ctx, nil)
	if err != nil {
		t.Fatalf("ListTools() = %v", err)
	}
	// byName maps listed names to their definitions.
	byName := map[string]map[string]any{}
	// names holds the listed names in order.
	names := []string{}
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		byName[tool.Name] = map[string]any{"description": tool.Description, "schema": tool.InputSchema}
	}
	if want := []string{"aaa__add_tool", "aaa__ask_name", "aaa__echo", "aaa__fail", "aaa__progress", "aaa__quick", "aaa__wait"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
	if got := byName["aaa__wait"]["description"]; got != "Waits ms milliseconds or until cancelled.\n\nExtra." {
		t.Fatalf("aliased description = %q", got)
	}
	if got := byName["aaa__quick"]["description"]; got != "Instant." {
		t.Fatalf("preset description = %q", got)
	}
	// quickProps holds the properties that the preset schema keeps.
	quickProps := byName["aaa__quick"]["schema"].(map[string]any)["properties"].(map[string]any)
	if len(quickProps) != 0 {
		t.Fatalf("preset schema properties = %v, want none (ms is fixed)", quickProps)
	}

	// The preset value wins over the downstream value: slow would wait 30 seconds with ms 30000.
	callCtx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
	defer cancel()
	res, err := cs.CallTool(callCtx, &mcp.CallToolParams{Name: "aaa__quick", Arguments: map[string]any{"ms": 30000}})
	if err != nil || res.IsError {
		t.Fatalf("call preset = %v, %+v", err, res)
	}

	// caps holds the capability view with the override fields.
	var caps struct {
		Tools []struct {
			Name                string `json:"name"`
			Alias               string `json:"alias"`
			Description         string `json:"description"`
			DescriptionOverride string `json:"descriptionOverride"`
			DescriptionMode     string `json:"descriptionMode"`
			ExposedName         string `json:"exposedName"`
		} `json:"tools"`
	}
	e.do(http.MethodGet, "/api/v1/servers/"+aaa+"/capabilities", nil, cookie).decode(t, &caps)
	// got holds the slow and echo entries by name.
	got := map[string][5]string{}
	for _, tl := range caps.Tools {
		got[tl.Name] = [5]string{tl.Alias, tl.Description, tl.DescriptionOverride, tl.DescriptionMode, tl.ExposedName}
	}
	if want := ([5]string{"wait", "Waits ms milliseconds or until cancelled.", "Extra.", "append", "aaa__wait"}); got["slow"] != want {
		t.Fatalf("slow capability = %v, want %v", got["slow"], want)
	}
	if want := ([5]string{"", "Returns its text argument.", "", "none", "aaa__echo"}); got["echo"] != want {
		t.Fatalf("echo capability = %v, want %v", got["echo"], want)
	}

	// Rename and delete go through the API and reach the activity log.
	if r := e.do(http.MethodPut, "/api/v1/servers/"+aaa+"/presets/"+created.ID, map[string]any{
		"toolName": "slow", "name": "fast", "description": "", "arguments": map[string]any{"ms": 0},
	}, cookie); r.status != http.StatusOK {
		t.Fatalf("update preset = %d: %s", r.status, r.body)
	}
	if r := e.do(http.MethodDelete, "/api/v1/servers/"+aaa+"/presets/"+created.ID, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete preset = %d: %s", r.status, r.body)
	}
	if r := e.do(http.MethodDelete, "/api/v1/servers/"+aaa+"/presets/"+created.ID, nil, cookie); r.status != http.StatusNotFound {
		t.Fatalf("delete missing preset = %d, want 404", r.status)
	}
	// list holds the presets after the delete.
	var list []map[string]any
	e.do(http.MethodGet, "/api/v1/servers/"+aaa+"/presets", nil, cookie).decode(t, &list)
	if len(list) != 0 {
		t.Fatalf("presets after delete = %v, want none", list)
	}
	// events holds the activity event types.
	var events struct {
		Items []struct {
			Type string `json:"type"`
		} `json:"items"`
	}
	e.do(http.MethodGet, "/api/v1/activity", nil, cookie).decode(t, &events)
	// seen counts the events by type.
	seen := map[string]int{}
	for _, it := range events.Items {
		seen[it.Type]++
	}
	for _, typ := range []string{"server.tool_updated", "server.preset_created", "server.preset_updated", "server.preset_deleted"} {
		// want counts the writes of the type: two preset updates ran.
		want := 1
		if typ == "server.preset_updated" {
			want = 2
		}
		if seen[typ] != want {
			t.Fatalf("activity %s = %d, want %d (seen %v)", typ, seen[typ], want, seen)
		}
	}
}

func TestToolOverrides_Validation(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	aaa := e.addRemote(cookie, "aaa")
	// preset builds a create body for the slow tool.
	preset := func(name string, args map[string]any) map[string]any {
		return map[string]any{"toolName": "slow", "name": name, "description": "", "arguments": args}
	}
	if r := putToolSettings(e, cookie, aaa, "slow", map[string]any{
		"enabled": true, "alias": "wait", "description": "", "descriptionMode": "none",
	}); r.status != http.StatusNoContent {
		t.Fatalf("alias settings = %d: %s", r.status, r.body)
	}
	if r := e.do(http.MethodPost, "/api/v1/servers/"+aaa+"/presets", preset("quick", map[string]any{"ms": 1}), cookie); r.status != http.StatusCreated {
		t.Fatalf("create preset = %d: %s", r.status, r.body)
	}
	// cases holds each rejected request with its status and error location.
	cases := []struct {
		name   string
		resp   resp
		status int
		loc    string
	}{
		{"alias equals another tool", putToolSettings(e, cookie, aaa, "progress", map[string]any{"enabled": true, "alias": "echo", "description": "", "descriptionMode": "none"}), http.StatusConflict, "body.alias"},
		{"alias equals another alias", putToolSettings(e, cookie, aaa, "progress", map[string]any{"enabled": true, "alias": "wait", "description": "", "descriptionMode": "none"}), http.StatusConflict, "body.alias"},
		{"alias equals a preset", putToolSettings(e, cookie, aaa, "progress", map[string]any{"enabled": true, "alias": "quick", "description": "", "descriptionMode": "none"}), http.StatusConflict, "body.alias"},
		{"alias pattern", putToolSettings(e, cookie, aaa, "progress", map[string]any{"enabled": true, "alias": "a b", "description": "", "descriptionMode": "none"}), http.StatusUnprocessableEntity, "body.alias"},
		{"alias longer than 64", putToolSettings(e, cookie, aaa, "progress", map[string]any{"enabled": true, "alias": strings.Repeat("a", 65), "description": "", "descriptionMode": "none"}), http.StatusUnprocessableEntity, "body.alias"},
		{"preset equals a tool", e.do(http.MethodPost, "/api/v1/servers/"+aaa+"/presets", preset("echo", map[string]any{}), cookie), http.StatusConflict, "body.name"},
		{"preset equals an alias", e.do(http.MethodPost, "/api/v1/servers/"+aaa+"/presets", preset("wait", map[string]any{}), cookie), http.StatusConflict, "body.name"},
		{"preset equals a preset", e.do(http.MethodPost, "/api/v1/servers/"+aaa+"/presets", preset("quick", map[string]any{}), cookie), http.StatusConflict, "body.name"},
		{"preset argument is no parameter", e.do(http.MethodPost, "/api/v1/servers/"+aaa+"/presets", preset("other", map[string]any{"nope": 1}), cookie), http.StatusUnprocessableEntity, "body.arguments.nope"},
		{"preset base tool unknown", e.do(http.MethodPost, "/api/v1/servers/"+aaa+"/presets", map[string]any{"toolName": "missing", "name": "other", "description": "", "arguments": map[string]any{}}, cookie), http.StatusUnprocessableEntity, "body.toolName"},
		{"preset name pattern", e.do(http.MethodPost, "/api/v1/servers/"+aaa+"/presets", preset("bad name", map[string]any{}), cookie), http.StatusUnprocessableEntity, "body.name"},
	}
	// c holds one rejected request.
	for _, c := range cases {
		if c.resp.status != c.status || !reflect.DeepEqual(c.resp.locations(t), []string{c.loc}) {
			t.Errorf("%s = %d %s, want %d at %s", c.name, c.resp.status, c.resp.body, c.status, c.loc)
		}
	}
	// A tool keeps its own alias on a repeated save, and a preset keeps its own name on update.
	if r := putToolSettings(e, cookie, aaa, "slow", map[string]any{"enabled": true, "alias": "wait", "description": "", "descriptionMode": "none"}); r.status != http.StatusNoContent {
		t.Errorf("save the own alias again = %d: %s", r.status, r.body)
	}
	// list holds the stored presets for the update below.
	var list []struct {
		ID string `json:"id"`
	}
	e.do(http.MethodGet, "/api/v1/servers/"+aaa+"/presets", nil, cookie).decode(t, &list)
	if len(list) != 1 {
		t.Fatalf("presets = %v, want one", list)
	}
	if r := e.do(http.MethodPut, "/api/v1/servers/"+aaa+"/presets/"+list[0].ID, preset("quick", map[string]any{"ms": 2}), cookie); r.status != http.StatusOK {
		t.Errorf("update with the own name = %d: %s", r.status, r.body)
	}
	// An integer above 2^53 keeps every digit through save and list.
	if r := e.do(http.MethodPut, "/api/v1/servers/"+aaa+"/presets/"+list[0].ID, preset("quick", map[string]any{"ms": int64(9007199254740993)}), cookie); r.status != http.StatusOK {
		t.Fatalf("update with a large integer = %d: %s", r.status, r.body)
	}
	if r := e.do(http.MethodGet, "/api/v1/servers/"+aaa+"/presets", nil, cookie); !strings.Contains(string(r.body), `"ms":9007199254740993`) {
		t.Errorf("presets after a large integer = %s, want ms 9007199254740993", r.body)
	}
}
