// Signalbox tools for profiles and deletion: list_profiles, save_profile, and
// delete (TDS section 5.11).
package api

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/policy"
	"signalbox/internal/store/db"
	"signalbox/internal/telemetry"
	"signalbox/internal/upstream"
)

// ---- Shared profile data ----

// serverAccess is the access of one profile to one server.
type serverAccess struct {
	// Server is the server slug, or * for the all-servers rule.
	Server string `json:"server"`
	// Access is all or selected.
	Access string `json:"access"`
	// Tools lists the selected tool and preset names (selected only).
	Tools []string `json:"tools,omitempty"`
}

// apiRules converts stored rule rows to API rules.
func apiRules(rows []db.ProfileRule) []Rule {
	// out holds the converted rules.
	out := make([]Rule, 0, len(rows))
	// r holds one stored rule.
	for _, r := range rows {
		out = append(out, Rule{Kind: r.Kind, ServerID: r.ServerID.String, ToolName: r.ToolName.String})
	}
	return out
}

// accessList renders rules as per-server access: the all-servers rule first,
// then servers by slug.
func accessList(rules []Rule, n names) []serverAccess {
	// out holds the access rows.
	out := []serverAccess{}
	// byServer maps server IDs to their access row.
	byServer := map[string]*serverAccess{}
	// order holds the server IDs in first-rule order.
	var order []string
	// r holds one rule.
	for _, r := range rules {
		if r.Kind == policy.RuleAll {
			out = append(out, serverAccess{Server: "*", Access: "all"})
			continue
		}
		// a holds the access row of the server.
		a := byServer[r.ServerID]
		if a == nil {
			a = &serverAccess{Server: n.server(r.ServerID), Access: "selected"}
			byServer[r.ServerID] = a
			order = append(order, r.ServerID)
		}
		if r.Kind == policy.RuleServer {
			a.Access, a.Tools = "all", nil
		} else if a.Access == "selected" {
			a.Tools = append(a.Tools, r.ToolName)
		}
	}
	sort.Slice(order, func(i, j int) bool { return n.server(order[i]) < n.server(order[j]) })
	// id holds one server ID.
	for _, id := range order {
		out = append(out, *byServer[id])
	}
	return out
}

// accessText renders an access list for a text block.
func accessText(list []serverAccess) string {
	if len(list) == 0 {
		return "no servers"
	}
	// parts holds one entry per server.
	parts := make([]string, 0, len(list))
	// a holds one access row.
	for _, a := range list {
		if a.Access == "selected" {
			parts = append(parts, fmt.Sprintf("%s (selected: %s)", a.Server, strings.Join(a.Tools, ", ")))
		} else {
			parts = append(parts, a.Server+" (all)")
		}
	}
	return strings.Join(parts, ", ")
}

// profileClients returns the client names of one profile, sorted.
func profileClients(clients []db.Client, profileID string) []string {
	// out holds the names.
	out := []string{}
	// c holds one client row.
	for _, c := range clients {
		if c.ProfileID == profileID {
			out = append(out, c.Name)
		}
	}
	sort.Strings(out)
	return out
}

// exposedCount returns the number of tools that a rule set exposes, with the
// Signalbox tools of the level.
func (t *sysTools) exposedCount(ctx context.Context, profileID string, rules []Rule) (int, error) {
	// preview holds the tools of the rules.
	preview, err := t.preview(ctx, profileID, rules)
	if err != nil {
		return 0, err
	}
	return len(preview.Body.Tools), nil
}

// preview runs preview-profile for rules with the stored level of the profile.
func (t *sysTools) preview(ctx context.Context, profileID string, rules []Rule) (*PreviewOutput, error) {
	// in holds the preview request.
	in := &PreviewInput{ID: profileID}
	in.Body.Rules = rules
	return t.s.previewProfile(ctx, in)
}

// ---- list_profiles ----

// listProfilesIn is the input of list_profiles.
type listProfilesIn struct {
	// Query filters by text.
	Query string `json:"query,omitempty" jsonschema:"Text that the profile name or description contains." maxLength:"100"`
	// Detail selects summary or full rows.
	Detail string `json:"detail,omitempty" jsonschema:"full adds the exposed tool names, client names, skipped tools, and the instructions text; it lowers the maximum limit to 5." enum:"summary,full" default:"summary"`
	// Limit is the page size.
	Limit int `json:"limit,omitempty" jsonschema:"Rows per page: 20 when omitted, 5 with detail full. At most 5 with detail full." minimum:"1" maximum:"50"`
	// PageToken continues a list.
	PageToken string `json:"page_token,omitempty" jsonschema:"Token of the next page from an earlier call." maxLength:"200"`
}

// profileRow is one row of list_profiles.
type profileRow struct {
	// Profile is the profile name.
	Profile string `json:"profile"`
	// Description is the profile description.
	Description string `json:"description"`
	// BuiltIn is true for the Default profile.
	BuiltIn bool `json:"built_in"`
	// SignalboxTools is the Signalbox tools level.
	SignalboxTools string `json:"signalbox_tools"`
	// Access lists the servers that the profile includes.
	Access []serverAccess `json:"access"`
	// ToolsExposed counts the exposed tools, with the Signalbox tools.
	ToolsExposed int `json:"tools_exposed"`
	// Clients counts the clients of the profile.
	Clients int `json:"clients"`
	// TokenEstimate is the rough size of the tool definitions and instructions in tokens.
	TokenEstimate int `json:"token_estimate"`
	// IsYours is true for the profile of the calling client.
	IsYours bool `json:"is_yours"`

	// ExposedTools lists up to 500 exposed names (full only).
	ExposedTools []string `json:"exposed_tools,omitempty"`
	// ClientNames lists the clients of the profile (full only).
	ClientNames []string `json:"client_names,omitempty"`
	// Skipped lists definitions that the gateway skipped (full only).
	Skipped []skippedRow `json:"skipped,omitempty"`
	// Conflicts lists resource URIs that more than one server lists (full only).
	Conflicts []string `json:"conflicts,omitempty"`
	// Instructions is the instructions text, cut to 4000 characters (full only).
	Instructions string `json:"instructions,omitempty"`
	// Truncated is true when the tool list or the instructions were cut (full only).
	Truncated bool `json:"truncated,omitempty"`
}

// listProfilesOut is the output of list_profiles.
type listProfilesOut struct {
	// Total counts the profiles that match the query.
	Total int `json:"total"`
	// Profiles holds the rows of the page.
	Profiles []profileRow `json:"profiles"`
	// NextPageToken continues the list; absent on the last page.
	NextPageToken string `json:"next_page_token,omitempty"`
}

// listProfilesTool lists the profiles.
var listProfilesTool = capLimit(defineTool("list_profiles", policy.SystemRead, "List profiles",
	"List access profiles with the servers and tools each one exposes. Use when the user asks what a client can see, which profile exposes a tool, or before changing a profile. Set detail to \"full\" for the exposed tool names and the instructions text. Returns one row per profile.",
	readOnly(), (*sysTools).listProfiles), "detail", "full", 5)

// listProfiles runs the list_profiles tool.
func (t *sysTools) listProfiles(ctx context.Context, c *caller, in listProfilesIn) (listProfilesOut, string, error) {
	// out holds the output under construction.
	out := listProfilesOut{Profiles: []profileRow{}}
	// full reports full rows.
	full := in.Detail == "full"
	in.Limit = listLimit(in.Limit, map[bool]int{true: 5, false: 20}[full])
	// page holds the page position.
	page, err := decodePage(in.PageToken, filterHash("list_profiles", in.Query, in.Detail))
	if err != nil {
		return out, "", err
	}
	// profiles and rules hold every profile with its rules.
	profiles, rules, err := t.profilesWithRules(ctx)
	if err != nil {
		return out, "", err
	}
	// matched holds the profiles that match the query.
	var matched []db.Profile
	// q holds the lower-case query.
	q := strings.ToLower(in.Query)
	// p holds one profile.
	for _, p := range profiles {
		if q == "" || strings.Contains(strings.ToLower(p.Name+"\n"+p.Description), q) {
			matched = append(matched, p)
		}
	}
	out.Total = len(matched)
	// pageRows holds the profiles of the page.
	pageRows, next := offsetPage(matched, page, in.Limit)
	out.NextPageToken = next
	// n holds the server names.
	n, err := t.loadNames(ctx)
	if err != nil {
		return out, "", err
	}
	// clients holds every client row.
	clients, err := t.s.Store.ListClients(ctx)
	if err != nil {
		return out, "", err
	}
	// p holds one profile of the page.
	for _, p := range pageRows {
		// pr holds the API rules.
		pr := apiRules(rules[p.ID])
		// preview holds the exposed tools and instructions of the stored rules.
		preview, err := t.preview(ctx, p.ID, pr)
		if err != nil {
			return out, "", err
		}
		// names holds the client names of the profile.
		names := profileClients(clients, p.ID)
		// row holds the output row.
		row := profileRow{
			Profile: p.Name, Description: p.Description, BuiltIn: p.BuiltIn != 0, SignalboxTools: p.SignalboxTools,
			Access: accessList(pr, n), ToolsExposed: len(preview.Body.Tools), Clients: len(names),
			TokenEstimate: preview.Body.TokenEstimate, IsYours: p.ID == c.profileID,
		}
		if full {
			if err := t.fillFullProfile(ctx, &row, p, pr, preview.Body.Tools, preview.Body.Instructions, n); err != nil {
				return out, "", err
			}
			row.ClientNames = names
		}
		out.Profiles = append(out.Profiles, row)
	}
	// b accumulates the text block.
	var b strings.Builder
	fmt.Fprintf(&b, "%d profiles", out.Total)
	if in.Query != "" {
		fmt.Fprintf(&b, " matching %q", in.Query)
	}
	b.WriteString(".\n")
	// r holds one row.
	for _, r := range out.Profiles {
		fmt.Fprintf(&b, "- %s%s: %s; %d tools (about %d tokens), Signalbox tools %s, %d clients",
			r.Profile, map[bool]string{true: " (yours)", false: ""}[r.IsYours], accessText(r.Access),
			r.ToolsExposed, r.TokenEstimate, r.SignalboxTools, r.Clients)
		if full {
			fmt.Fprintf(&b, "\n  tools: %s\n  clients: %s", strings.Join(r.ExposedTools, ", "), strings.Join(r.ClientNames, ", "))
			// s holds one skipped definition.
			for _, s := range r.Skipped {
				fmt.Fprintf(&b, "\n  skipped: %s %s (%s)", s.Server, s.Name, s.Reason)
			}
			if r.Instructions != "" {
				b.WriteString("\n  instructions:\n" + r.Instructions)
			}
		}
		b.WriteString("\n")
	}
	if out.Total == 0 {
		b.WriteString("No profiles match. Call again without query.\n")
	}
	b.WriteString(pageHint(out.NextPageToken))
	return out, strings.TrimRight(b.String(), "\n"), nil
}

// fillFullProfile adds the full fields to one profile row.
func (t *sysTools) fillFullProfile(ctx context.Context, row *profileRow, p db.Profile, rules []Rule, tools []string, instructions string, n names) error {
	// inputs holds the view inputs of every server.
	inputs, err := t.s.serverCaps(ctx)
	if err != nil {
		return err
	}
	// separator joins slug and name.
	separator, err := t.separator(ctx)
	if err != nil {
		return err
	}
	// pr holds the rules in policy form.
	pr := make([]policy.ProfileRule, 0, len(rules))
	// r holds one rule.
	for _, r := range rules {
		pr = append(pr, policy.ProfileRule{Kind: r.Kind, ServerID: r.ServerID, ToolName: r.ToolName})
	}
	// view holds the exposed set with the skipped definitions and conflicts.
	view := policy.BuildProfileView(policy.Profile{ID: p.ID, Name: p.Name, Rules: pr, SignalboxTools: p.SignalboxTools}, inputs, separator)
	row.ExposedTools = tools[:min(500, len(tools))]
	row.Truncated = len(tools) > 500
	row.Skipped = []skippedRow{}
	// s holds one skipped definition.
	for _, s := range view.Skipped {
		row.Skipped = append(row.Skipped, skippedRow{Server: n.server(s.ServerID), Name: s.Name, Reason: s.Reason})
	}
	row.Conflicts = []string{}
	// c holds one URI conflict.
	for _, c := range view.Conflicts {
		// losers holds the slugs of the losing servers.
		losers := make([]string, 0, len(c.LoserServerIDs))
		// id holds one losing server ID.
		for _, id := range c.LoserServerIDs {
			losers = append(losers, n.server(id))
		}
		row.Conflicts = append(row.Conflicts, fmt.Sprintf("%s: served by %s, not by %s", c.URI, n.server(c.WinnerServerID), strings.Join(losers, ", ")))
	}
	// cutInstructions reports a cut.
	var cutInstructions bool
	row.Instructions, cutInstructions = cut(instructions, 4000)
	row.Truncated = row.Truncated || cutInstructions
	return nil
}

// ---- save_profile ----

// saveProfileIn is the input of save_profile.
type saveProfileIn struct {
	// Action selects create or update.
	Action string `json:"action" jsonschema:"create a new profile or update an existing one." enum:"create,update"`
	// Profile is the new name, or the profile to update.
	Profile string `json:"profile" jsonschema:"Create: new profile name. Update: profile name or ID." minLength:"1" maxLength:"128"`
	// Name renames the profile.
	Name *string `json:"name,omitempty" jsonschema:"Update only: new profile name." minLength:"1" maxLength:"128"`
	// Description describes the profile.
	Description *string `json:"description,omitempty" jsonschema:"Profile description." maxLength:"500"`
	// CopyFrom names the profile whose rules a new profile copies.
	CopyFrom string `json:"copy_from,omitempty" jsonschema:"Create only: profile whose server access to copy. The Signalbox tools level is not copied." maxLength:"128"`
	// Server names the server whose access changes.
	Server string `json:"server,omitempty" jsonschema:"Server slug, name, or ID, or * for every server. Required with access." maxLength:"128"`
	// Access sets the access to the server.
	Access string `json:"access,omitempty" jsonschema:"off removes the server, selected includes only tools, all includes every tool, also tools that the server adds later. * takes off or all." enum:"off,selected,all"`
	// Tools lists the selected tools.
	Tools []string `json:"tools,omitempty" jsonschema:"Tool or preset names for selected: upstream, alias, or exposed names. Replaces the selection." minItems:"1" maxItems:"500" itemMaxLength:"200"`
}

// saveProfileOut is the output of save_profile.
type saveProfileOut struct {
	// Profile is the profile name.
	Profile string `json:"profile"`
	// Action is create or update.
	Action string `json:"action"`
	// Access lists the servers that the profile includes after the change.
	Access []serverAccess `json:"access"`
	// ToolsExposedBefore counts the exposed tools before the change; 0 on create.
	ToolsExposedBefore int `json:"tools_exposed_before"`
	// ToolsExposed counts the exposed tools after the change.
	ToolsExposed int `json:"tools_exposed"`
	// ClientsDisconnected lists the clients that the change disconnected.
	ClientsDisconnected []string `json:"clients_disconnected"`
}

// saveProfileTool creates or changes a profile.
var saveProfileTool = defineTool("save_profile", policy.SystemManage, "Save a profile",
	"Create a profile, rename it, or set which tools of one server it exposes. Use when the user asks to give or remove access to a server or to specific tools. Access \"all\" includes tools that the server adds later; \"selected\" includes only the listed tools; \"off\" removes the server. Set server to \"*\" to include or remove every server. Returns the profile with its access list and exposed tool count.",
	&mcp.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)}, (*sysTools).saveProfile)

// saveProfile runs the save_profile tool.
func (t *sysTools) saveProfile(ctx context.Context, c *caller, in saveProfileIn) (saveProfileOut, string, error) {
	// out holds the output under construction.
	out := saveProfileOut{Action: in.Action, Access: []serverAccess{}, ClientsDisconnected: []string{}}
	if (in.Server == "") != (in.Access == "") {
		return out, "", failf("Parameters \"server\" and \"access\" go together. Give both, or neither.")
	}
	if (in.Access == "selected") != (in.Tools != nil) {
		return out, "", failf("Parameter \"tools\" is required for access \"selected\" and applies to it only.")
	}
	if in.Server == "*" && in.Access == "selected" {
		return out, "", failf("Parameter \"access\": server \"*\" takes \"off\" or \"all\".")
	}
	// body holds the profile body; id holds the profile ID on update.
	body, id := &ProfileBody{Name: in.Profile, Rules: []Rule{}, SignalboxTools: policy.SystemOff}, ""
	if in.Action == "create" {
		if in.Name != nil {
			return out, "", failf("Parameter \"name\" applies to update only. Give the new name in \"profile\".")
		}
		if in.CopyFrom != "" {
			// source holds the profile to copy.
			source, err := t.resolveProfile(ctx, in.CopyFrom)
			if err != nil {
				return out, "", err
			}
			// rows holds the rules to copy.
			rows, err := t.s.Store.ListProfileRules(ctx, source.id)
			if err != nil {
				return out, "", err
			}
			body.Rules = apiRules(rows)
		}
	} else {
		if in.CopyFrom != "" {
			return out, "", failf("Parameter \"copy_from\" applies to create only.")
		}
		// target holds the resolved profile.
		target, err := t.resolveProfile(ctx, in.Profile)
		if err != nil {
			return out, "", err
		}
		if target.id == c.profileID {
			return out, "", failf(selfProtectionText)
		}
		id = target.id
		// row holds the stored profile; its level stays, as only the admin sets it.
		row, err := t.s.Store.GetProfile(ctx, id)
		if err != nil {
			return out, "", err
		}
		// rows holds the stored rules.
		rows, err := t.s.Store.ListProfileRules(ctx, id)
		if err != nil {
			return out, "", err
		}
		body.Name, body.Description, body.SignalboxTools, body.Rules = row.Name, row.Description, row.SignalboxTools, apiRules(rows)
		if in.Name != nil {
			body.Name = *in.Name
		}
		if out.ToolsExposedBefore, err = t.exposedCount(ctx, id, body.Rules); err != nil {
			return out, "", err
		}
	}
	if in.Description != nil {
		body.Description = *in.Description
	}
	if in.Server != "" {
		// rules holds the rules with the new access of the server.
		rules, err := t.setAccess(ctx, body.Rules, in)
		if err != nil {
			return out, "", err
		}
		body.Rules = rules
	}
	if err := t.validateBody(map[bool]string{true: "create-profile", false: "update-profile"}[id == ""], body); err != nil {
		return out, "", err
	}
	// saved holds the stored profile.
	var saved *ProfileOutput
	var err error
	if id == "" {
		saved, err = t.s.createProfile(ctx, &CreateProfileInput{Body: *body})
	} else {
		saved, err = t.s.updateProfile(ctx, &UpdateProfileInput{ID: id, Body: *body})
	}
	if err != nil {
		return out, "", err
	}
	// n holds the server names.
	n, err := t.loadNames(ctx)
	if err != nil {
		return out, "", err
	}
	out.Profile, out.Access = saved.Body.Name, accessList(saved.Body.Rules, n)
	if out.ToolsExposed, err = t.exposedCount(ctx, saved.Body.ID, saved.Body.Rules); err != nil {
		return out, "", err
	}
	if id != "" {
		// clients holds every client row for the disconnected names.
		clients, err := t.s.Store.ListClients(ctx)
		if err != nil {
			return out, "", err
		}
		out.ClientsDisconnected = profileClients(clients, id)
	}
	// b accumulates the text block.
	var b strings.Builder
	fmt.Fprintf(&b, "%s profile %s: %s. Tools exposed: %d (before %d).",
		map[string]string{"create": "Created", "update": "Updated"}[in.Action], out.Profile, accessText(out.Access), out.ToolsExposed, out.ToolsExposedBefore)
	if len(out.ClientsDisconnected) > 0 {
		fmt.Fprintf(&b, "\nDisconnected clients, which reconnect with the new tools: %s.", strings.Join(out.ClientsDisconnected, ", "))
	}
	if in.Action == "create" {
		b.WriteString("\nNo client uses the profile yet. Use save_client to move a client to it.")
	}
	return out, b.String(), nil
}

// setAccess returns rules with the access of one server, or of the
// all-servers rule, replaced as the profile editor does (TDS 5.5.2).
func (t *sysTools) setAccess(ctx context.Context, rules []Rule, in saveProfileIn) ([]Rule, error) {
	// out holds the rules that stay.
	out := []Rule{}
	if in.Server == "*" {
		// r holds one rule.
		for _, r := range rules {
			if r.Kind != policy.RuleAll {
				out = append(out, r)
			}
		}
		if in.Access == "all" {
			out = append(out, Rule{Kind: policy.RuleAll})
		}
		return out, nil
	}
	// target holds the resolved server.
	target, err := t.resolveServer(ctx, in.Server)
	if err != nil {
		return nil, err
	}
	// r holds one rule.
	for _, r := range rules {
		if r.ServerID != target.id {
			out = append(out, r)
		}
	}
	switch in.Access {
	case "all":
		out = append(out, Rule{Kind: policy.RuleServer, ServerID: target.id})
	case "selected":
		// names holds the resolved tool and preset names.
		names, err := t.selectableTools(ctx, target, in.Tools)
		if err != nil {
			return nil, err
		}
		// name holds one resolved name.
		for _, name := range names {
			out = append(out, Rule{Kind: policy.RuleTool, ServerID: target.id, ToolName: name})
		}
	}
	return out, nil
}

// selectableTools resolves tool names of one server for tool rules. Only
// tools that the server lists now and its presets are accepted.
func (t *sysTools) selectableTools(ctx context.Context, target candidate, inputs []string) ([]string, error) {
	// lists holds the cached tools.
	lists, err := t.s.cachedLists(ctx, target.id)
	if err != nil {
		return nil, err
	}
	// settings holds the aliases.
	settings, err := t.s.Store.ListToolSettings(ctx, target.id)
	if err != nil {
		return nil, err
	}
	// presets holds the presets.
	presets, err := t.s.Store.ListToolPresets(ctx, target.id)
	if err != nil {
		return nil, err
	}
	// separator joins slug and name.
	separator, err := t.separator(ctx)
	if err != nil {
		return nil, err
	}
	// byTool maps upstream names to their settings.
	byTool := map[string]db.ToolSetting{}
	// st holds one setting.
	for _, st := range settings {
		byTool[st.ToolName] = st
	}
	// out holds the names without duplicates.
	out := []string{}
	// input holds one requested name.
	for _, input := range inputs {
		// name holds the resolved name.
		name, err := resolveToolName(target.name, separator, input, lists.Tools, byTool, presets, true)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

// ---- delete ----

// deleteIn is the input of delete.
type deleteIn struct {
	// Kind selects what to delete.
	Kind string `json:"kind" jsonschema:"What to delete." enum:"server,client,profile"`
	// Name names the item.
	Name string `json:"name" jsonschema:"Server slug, name, or ID; client or profile name or ID." maxLength:"128"`
	// Confirm confirms the deletion.
	Confirm bool `json:"confirm,omitempty" jsonschema:"Set true to delete after you saw the impact."`
}

// deleteImpact is what a deletion removes and whom it affects.
type deleteImpact struct {
	// Profiles lists the profiles that lose tools (server).
	Profiles []string `json:"profiles,omitempty"`
	// Clients lists the clients on those profiles (server), or the clients that block the deletion (profile).
	Clients []string `json:"clients,omitempty"`
	// Tools counts the tools of the server (server).
	Tools *int `json:"tools,omitempty"`
	// CacheVolume is true when the server has a package cache volume (server).
	CacheVolume bool `json:"cache_volume,omitempty"`
	// Presence is the presence of the client (client).
	Presence string `json:"presence,omitempty"`
	// OpenSessions counts the open sessions of the client (client).
	OpenSessions *int `json:"open_sessions,omitempty"`
	// Rules counts the rules of the profile (profile).
	Rules *int `json:"rules,omitempty"`
}

// deleteOut is the output of delete.
type deleteOut struct {
	// Kind is server, client, or profile.
	Kind string `json:"kind"`
	// Name is the slug or name.
	Name string `json:"name"`
	// Deleted is true when the item was deleted.
	Deleted bool `json:"deleted"`
	// WouldDelete names the item that a confirmed call deletes; empty after the deletion.
	WouldDelete string `json:"would_delete,omitempty"`
	// Impact is what the deletion removes and whom it affects.
	Impact deleteImpact `json:"impact"`
	// ConfirmHint tells how to delete; empty after the deletion.
	ConfirmHint string `json:"confirm_hint,omitempty"`
}

// deleteTool deletes a server, client, or profile.
var deleteTool = defineTool("delete", policy.SystemManage, "Delete a server, client, or profile",
	"Delete a server, client, or profile. Use when the user asks to remove one. Without confirm: true, changes nothing and returns what the deletion removes and which clients it affects. Call again with confirm: true to delete. A profile that clients use cannot be deleted; move the clients first.",
	&mcp.ToolAnnotations{DestructiveHint: new(true), OpenWorldHint: new(false)}, (*sysTools).deleteItem)

// deleteItem runs the delete tool.
func (t *sysTools) deleteItem(ctx context.Context, c *caller, in deleteIn) (deleteOut, string, error) {
	// out holds the output under construction.
	out := deleteOut{Kind: in.Kind}
	// target holds the resolved item.
	var target candidate
	// impact holds the impact sentence.
	impact := ""
	// clients holds every client row.
	clients, err := t.s.Store.ListClients(ctx)
	if err != nil {
		return out, "", err
	}
	switch in.Kind {
	case "server":
		if target, err = t.resolveServer(ctx, in.Name); err != nil {
			return out, "", err
		}
		if impact, err = t.serverImpact(ctx, target, clients, &out.Impact); err != nil {
			return out, "", err
		}
	case "client":
		if target, err = t.resolveClient(ctx, in.Name); err != nil {
			return out, "", err
		}
		if target.id == c.clientID {
			return out, "", failf(selfProtectionText)
		}
		// l holds the live state of the client.
		var l telemetry.ClientLive
		// cl holds one live client.
		for _, cl := range t.s.Live.Snapshot().Clients {
			if cl.ID == target.id {
				l = cl
			}
		}
		out.Impact.Presence, out.Impact.OpenSessions = presenceOf(l), new(l.OpenSessions)
		impact = fmt.Sprintf("Deleting client %q revokes its token and disconnects it (%s, %d open sessions).", target.name, presenceOf(l), l.OpenSessions)
	case "profile":
		if target, err = t.resolveProfile(ctx, in.Name); err != nil {
			return out, "", err
		}
		if target.id == c.profileID {
			return out, "", failf(selfProtectionText)
		}
		// rows holds the rules of the profile.
		rows, err := t.s.Store.ListProfileRules(ctx, target.id)
		if err != nil {
			return out, "", err
		}
		out.Impact.Rules, out.Impact.Clients = new(len(rows)), profileClients(clients, target.id)
		impact = fmt.Sprintf("Deleting profile %q removes its %d rules.", target.name, len(rows))
		if len(out.Impact.Clients) > 0 {
			return out, "", failf("Profile %q is used by clients %s. Move them to another profile with save_client first.", target.name, strings.Join(out.Impact.Clients, ", "))
		}
	}
	out.Name = target.name
	if !in.Confirm {
		out.WouldDelete = in.Kind + " " + target.name
		out.ConfirmHint = "Call delete again with confirm: true to delete."
		return out, impact + " Nothing changed. " + out.ConfirmHint, nil
	}
	// id holds the item ID for the handler.
	id := &IDInput{ID: target.id}
	switch in.Kind {
	case "server":
		_, err = t.s.deleteServer(ctx, id)
	case "client":
		_, err = t.s.deleteClient(ctx, id)
	case "profile":
		_, err = t.s.deleteProfile(ctx, id)
	}
	if err != nil {
		return out, "", err
	}
	out.Deleted = true
	return out, fmt.Sprintf("Deleted %s %s. %s", in.Kind, target.name, impact), nil
}

// serverImpact fills the impact of a server deletion and returns its sentence.
func (t *sysTools) serverImpact(ctx context.Context, target candidate, clients []db.Client, impact *deleteImpact) (string, error) {
	// sv holds the server with its capability counts.
	sv, err := t.s.serverByID(ctx, target.id)
	if err != nil {
		return "", err
	}
	// profiles and rules hold every profile with its rules.
	profiles, rules, err := t.profilesWithRules(ctx)
	if err != nil {
		return "", err
	}
	impact.Profiles, impact.Clients = []string{}, []string{}
	// byName maps profile names to IDs for the client list.
	byName := map[string]string{}
	// p holds one profile.
	for _, p := range profiles {
		byName[p.Name] = p.ID
	}
	// a holds one profile access.
	for _, a := range profileAccess(target.id, profiles, rules) {
		impact.Profiles = append(impact.Profiles, a.Profile)
		impact.Clients = append(impact.Clients, profileClients(clients, byName[a.Profile])...)
	}
	sort.Strings(impact.Clients)
	impact.Tools = new(sv.Capabilities.Tools)
	impact.CacheVolume = sv.Spec.Kind == upstream.KindPackage
	// text holds the sentence under construction.
	text := fmt.Sprintf("Deleting server %q removes its %d tools from profiles %s (clients: %s).",
		target.name, sv.Capabilities.Tools, joinOrNone(impact.Profiles), joinOrNone(impact.Clients))
	if impact.CacheVolume {
		text += " The cleanup sweep removes its package cache volume."
	}
	return text, nil
}

// joinOrNone joins names with commas, or returns none.
func joinOrNone(list []string) string {
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}
