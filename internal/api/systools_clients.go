// Signalbox tools for clients: list_clients and save_client (TDS section 5.11).
package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/oklog/ulid/v2"

	"signalbox/internal/policy"
	"signalbox/internal/store/db"
	"signalbox/internal/telemetry"
)

// ---- list_clients ----

// listClientsIn is the input of list_clients.
type listClientsIn struct {
	// Query filters by text.
	Query string `json:"query,omitempty" jsonschema:"Text that the client name, description, or agent name contains." maxLength:"100"`
	// Profile keeps the clients of one profile.
	Profile string `json:"profile,omitempty" jsonschema:"Profile name or ID." maxLength:"128"`
	// Presence keeps the clients with one presence.
	Presence string `json:"presence,omitempty" jsonschema:"Presence filter: active (recent request or open session), idle (seen in the last hour), or offline." enum:"any,active,idle,offline" default:"any"`
	// Detail selects summary or full rows.
	Detail string `json:"detail,omitempty" jsonschema:"full adds denied calls, most-used tools, and connection details; it lowers the maximum limit to 5." enum:"summary,full" default:"summary"`
	// Limit is the page size.
	Limit int `json:"limit,omitempty" jsonschema:"Rows per page: 20 when omitted, 5 with detail full. At most 5 with detail full." minimum:"1" maximum:"50"`
	// PageToken continues a list.
	PageToken string `json:"page_token,omitempty" jsonschema:"Token of the next page from an earlier call." maxLength:"200"`
}

// toolCount is one tool name with a call count.
type toolCount struct {
	// Tool is the exposed name.
	Tool string `json:"tool"`
	// Calls counts the calls.
	Calls int `json:"calls"`
}

// clientRow is one row of list_clients.
type clientRow struct {
	// Client is the client name.
	Client string `json:"client"`
	// Profile is the profile name.
	Profile string `json:"profile"`
	// Presence is active, idle, or offline.
	Presence string `json:"presence"`
	// Agent is the agent name and version that the client reported.
	Agent string `json:"agent"`
	// Era is modern or legacy, empty before the first request.
	Era string `json:"era"`
	// LastSeen is the time of the last request, empty when never seen.
	LastSeen string `json:"last_seen"`
	// Token is active, revoked, or none.
	Token string `json:"token"`
	// Calls24h counts the calls in the last 24 hours.
	Calls24h int `json:"calls_24h"`
	// Errors24h counts the failed calls in the last 24 hours.
	Errors24h int `json:"errors_24h"`
	// IsYou is true for the calling client.
	IsYou bool `json:"is_you"`

	// Description is the client description (full only).
	Description string `json:"description,omitempty"`
	// CreatedAt is the creation time (full only).
	CreatedAt string `json:"created_at,omitempty"`
	// OpenSessions counts the open MCP sessions (full only).
	OpenSessions *int `json:"open_sessions,omitempty"`
	// SourceIP is the address of the last request (full only).
	SourceIP string `json:"source_ip,omitempty"`
	// ProtocolVersion is the MCP version of the last request (full only).
	ProtocolVersion string `json:"protocol_version,omitempty"`
	// TopTools24h lists up to 5 most-called tools in the last 24 hours (full only).
	TopTools24h []toolCount `json:"top_tools_24h,omitempty"`
	// Denied24h lists up to 5 tools that the profile denied in the last 24 hours (full only).
	Denied24h []toolCount `json:"denied_24h,omitempty"`
}

// listClientsOut is the output of list_clients.
type listClientsOut struct {
	// Total counts the clients that match the filters.
	Total int `json:"total"`
	// Clients holds the rows of the page.
	Clients []clientRow `json:"clients"`
	// NextPageToken continues the list; absent on the last page.
	NextPageToken string `json:"next_page_token,omitempty"`
}

// listClientsTool lists the clients.
var listClientsTool = capLimit(defineTool("list_clients", policy.SystemRead, "List clients",
	"List the MCP clients that connect to this gateway, with profile, presence, agent, and call counts. Use when the user asks which agents connect, which profile a client has, or why a client cannot see or call a tool. Set detail to \"full\" for denied calls and most-used tools. Returns one row per client.",
	readOnly(), (*sysTools).listClients), "detail", "full", 5)

// tokenState returns active, revoked, or none for a client row.
func tokenState(row db.Client) string {
	switch {
	case row.RevokedAt.Valid:
		return "revoked"
	case len(row.TokenHash) == 0:
		return "none"
	}
	return "active"
}

// listClients runs the list_clients tool.
func (t *sysTools) listClients(ctx context.Context, c *caller, in listClientsIn) (listClientsOut, string, error) {
	// out holds the output under construction.
	out := listClientsOut{Clients: []clientRow{}}
	// full reports full rows.
	full := in.Detail == "full"
	in.Limit = listLimit(in.Limit, map[bool]int{true: 5, false: 20}[full])
	// profileID holds the resolved profile filter.
	profileID := ""
	if in.Profile != "" {
		// target holds the resolved profile.
		target, err := t.resolveProfile(ctx, in.Profile)
		if err != nil {
			return out, "", err
		}
		profileID = target.id
	}
	// page holds the page position.
	page, err := decodePage(in.PageToken, filterHash("list_clients", in.Query, profileID, in.Presence, in.Detail))
	if err != nil {
		return out, "", err
	}
	// rows holds every client row.
	rows, err := t.s.Store.ListClients(ctx)
	if err != nil {
		return out, "", err
	}
	// profileNames maps profile IDs to names.
	profileNames := map[string]string{}
	// profiles holds every profile row.
	profiles, err := t.s.Store.ListProfiles(ctx)
	if err != nil {
		return out, "", err
	}
	// p holds one profile.
	for _, p := range profiles {
		profileNames[p.ID] = p.Name
	}
	// live maps client IDs to their live state.
	live := map[string]telemetry.ClientLive{}
	// l holds one live client.
	for _, l := range t.s.Live.Snapshot().Clients {
		live[l.ID] = l
	}
	// matched holds the clients that match the filters.
	var matched []db.Client
	// q holds the lower-case query.
	q := strings.ToLower(in.Query)
	// r holds one client row.
	for _, r := range rows {
		// l holds the live state, zero when unknown.
		l := live[r.ID]
		if q != "" && !strings.Contains(strings.ToLower(r.Name+"\n"+r.Description+"\n"+r.AgentName+"\n"+l.AgentName), q) {
			continue
		}
		if profileID != "" && r.ProfileID != profileID {
			continue
		}
		if in.Presence != "" && in.Presence != "any" && presenceOf(l) != in.Presence {
			continue
		}
		matched = append(matched, r)
	}
	out.Total = len(matched)
	// pageRows holds the clients of the page.
	pageRows, next := offsetPage(matched, page, in.Limit)
	out.NextPageToken = next
	// day holds the call counts of the last 24 hours.
	day, err := t.callTotals(ctx, t.now().Add(-24*time.Hour))
	if err != nil {
		return out, "", err
	}
	// r holds one client of the page.
	for _, r := range pageRows {
		// l holds the live state, zero when unknown.
		l := live[r.ID]
		// row holds the output row; the stored agent fields fill in before the first live request.
		row := clientRow{
			Client: r.Name, Profile: profileNames[r.ProfileID], Presence: presenceOf(l),
			Agent: strings.TrimSpace(firstNonEmpty(l.AgentName, r.AgentName) + " " + firstNonEmpty(l.AgentVersion, r.AgentVersion)),
			Era:   firstNonEmpty(l.Era, r.Era), Token: tokenState(r),
			Calls24h: day.byClient[r.ID].calls, Errors24h: day.byClient[r.ID].errors, IsYou: r.ID == c.clientID,
		}
		if r.LastSeenAt.Valid {
			row.LastSeen = rfc3339(time.UnixMilli(r.LastSeenAt.Int64))
		}
		if full {
			row.Description, row.CreatedAt = r.Description, rfc3339(time.UnixMilli(r.CreatedAt))
			row.OpenSessions = new(l.OpenSessions)
			row.SourceIP = firstNonEmpty(l.SourceIP, r.SourceIp)
			row.ProtocolVersion = firstNonEmpty(l.ProtocolVersion, r.ProtocolVersion)
			row.TopTools24h, row.Denied24h = topCounts(day.clientNames[r.ID], 5), topCounts(day.denied[r.ID], 5)
		}
		out.Clients = append(out.Clients, row)
	}
	// now holds the current time for ages.
	now := t.now()
	// b accumulates the text block.
	var b strings.Builder
	fmt.Fprintf(&b, "%d clients", out.Total)
	if in.Query != "" {
		fmt.Fprintf(&b, " matching %q", in.Query)
	}
	if in.Profile != "" {
		fmt.Fprintf(&b, " on profile %q", in.Profile)
	}
	if in.Presence != "" && in.Presence != "any" {
		fmt.Fprintf(&b, " with presence %q", in.Presence)
	}
	b.WriteString(".\n")
	// r holds one row.
	for _, r := range out.Clients {
		fmt.Fprintf(&b, "- %s%s: profile %s, %s, token %s, last seen %s, %d calls and %d errors in 24h",
			r.Client, map[bool]string{true: " (you)", false: ""}[r.IsYou], r.Profile, r.Presence, r.Token,
			age(parseRFC3339(r.LastSeen), now), r.Calls24h, r.Errors24h)
		if r.Agent != "" {
			b.WriteString(", agent " + r.Agent)
		}
		if full {
			fmt.Fprintf(&b, "\n  top tools: %s; denied: %s", countSummary(r.TopTools24h), countSummary(r.Denied24h))
		}
		b.WriteString("\n")
	}
	if out.Total == 0 {
		b.WriteString("No clients match. Call again without filters.\n")
	}
	b.WriteString(pageHint(out.NextPageToken))
	return out, strings.TrimRight(b.String(), "\n"), nil
}

// presenceOf returns the presence of a live client; unknown clients are offline.
func presenceOf(l telemetry.ClientLive) string {
	if l.Presence == "" {
		return telemetry.PresenceOffline
	}
	return l.Presence
}

// firstNonEmpty returns a when it is not empty, else b.
func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// topCounts returns up to n names with the most calls, most first.
func topCounts(counts map[string]int, n int) []toolCount {
	// out holds every name with its count.
	out := make([]toolCount, 0, len(counts))
	// name and calls hold one entry.
	for name, calls := range counts {
		out = append(out, toolCount{Tool: name, Calls: calls})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Calls != out[j].Calls {
			return out[i].Calls > out[j].Calls
		}
		return out[i].Tool < out[j].Tool
	})
	return out[:min(n, len(out))]
}

// countSummary renders tool counts for a text block.
func countSummary(counts []toolCount) string {
	if len(counts) == 0 {
		return "none"
	}
	// parts holds one entry per tool.
	parts := make([]string, 0, len(counts))
	// tc holds one tool count.
	for _, tc := range counts {
		parts = append(parts, fmt.Sprintf("%s (%d)", tc.Tool, tc.Calls))
	}
	return strings.Join(parts, ", ")
}

// ---- save_client ----

// defaultProfileID is the ID of the built-in Default profile.
const defaultProfileID = "default"

// saveClientIn is the input of save_client.
type saveClientIn struct {
	// Action selects create or update.
	Action string `json:"action" jsonschema:"create a new client or update an existing one." enum:"create,update"`
	// Client is the new name, or the client to update.
	Client string `json:"client" jsonschema:"Create: new client name. Update: client name or ID." minLength:"1" maxLength:"128"`
	// Name renames the client.
	Name *string `json:"name,omitempty" jsonschema:"Update only: new client name." minLength:"1" maxLength:"128"`
	// Description describes the client.
	Description *string `json:"description,omitempty" jsonschema:"Client description." maxLength:"500"`
	// Profile is the profile of the client.
	Profile string `json:"profile,omitempty" jsonschema:"Profile name or ID; Default on create when omitted." maxLength:"128"`
	// RevokeToken revokes the token.
	RevokeToken bool `json:"revoke_token,omitempty" jsonschema:"Update only: revoke the token, which disconnects the client. Needs confirm true."`
	// Confirm confirms a token revocation.
	Confirm bool `json:"confirm,omitempty" jsonschema:"Set true to revoke the token after you saw its impact."`
}

// saveClientOut is the output of save_client.
type saveClientOut struct {
	// Client is the client name.
	Client string `json:"client"`
	// Profile is the profile name.
	Profile string `json:"profile"`
	// Token is active, revoked, or none.
	Token string `json:"token"`
	// TokenURL is the page where the user creates or rotates the token.
	TokenURL string `json:"token_url"`
	// Disconnected is true when the change ended the sessions of the client.
	Disconnected bool `json:"disconnected"`
	// Changed is false when the call only returned the impact of a revocation.
	Changed bool `json:"changed"`
}

// saveClientTool creates or changes a client.
var saveClientTool = defineTool("save_client", policy.SystemManage, "Save a client",
	"Create a client, or change its name, description, or profile, or revoke its token. Use when the user asks to add an agent, move an agent to another profile, or cut off an agent. Tokens are never returned: the user creates the token in the Signalbox UI. Returns the client and the URL where the user creates the token.",
	&mcp.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)}, (*sysTools).saveClient)

// saveClient runs the save_client tool.
func (t *sysTools) saveClient(ctx context.Context, c *caller, in saveClientIn) (saveClientOut, string, error) {
	// out holds the output under construction.
	out := saveClientOut{}
	// id holds the client ID after the change.
	id := ""
	// profileID holds the requested profile, empty to keep it.
	profileID := ""
	if in.Profile != "" {
		// target holds the resolved profile.
		target, err := t.resolveProfile(ctx, in.Profile)
		if err != nil {
			return out, "", err
		}
		profileID = target.id
	}
	// text holds the first line of the text block.
	text := ""
	if in.Action == "create" {
		if in.Name != nil || in.RevokeToken {
			return out, "", failf("Parameters \"name\" and \"revoke_token\" apply to update only.")
		}
		if profileID == "" {
			profileID = defaultProfileID
		}
		// body holds the create-client body for validation parity.
		body := &ClientBody{Name: in.Client, ProfileID: profileID}
		if in.Description != nil {
			body.Description = *in.Description
		}
		if err := t.validateBody("create-client", body); err != nil {
			return out, "", err
		}
		id = ulid.Make().String()
		if err := t.s.Store.CreateClientWithoutToken(ctx, id, body.Name, body.Description, body.ProfileID); err != nil {
			return out, "", err
		}
		if err := t.s.Policy.Reload(ctx); err != nil {
			return out, "", err
		}
		t.s.audit(ctx, "client.created", "client", id, "Client "+body.Name+" created")
		out.Changed = true
		text = fmt.Sprintf("Created client %s without a token.", body.Name)
	} else {
		// target holds the resolved client.
		target, err := t.resolveClient(ctx, in.Client)
		if err != nil {
			return out, "", err
		}
		id = target.id
		if id == c.clientID {
			return out, "", failf(selfProtectionText)
		}
		// row holds the stored client.
		row, err := t.s.Store.GetClient(ctx, id)
		if err != nil {
			return out, "", err
		}
		if in.RevokeToken {
			if len(row.TokenHash) == 0 {
				return out, "", failf("Client %q has no token to revoke.", row.Name)
			}
			if !in.Confirm {
				return t.revokeImpact(ctx, row, out)
			}
		}
		// body holds the update-client body with the stored values.
		body := &ClientBody{Name: row.Name, Description: row.Description, ProfileID: row.ProfileID}
		if in.Name != nil {
			body.Name = *in.Name
		}
		if in.Description != nil {
			body.Description = *in.Description
		}
		if profileID != "" {
			body.ProfileID = profileID
		}
		if err := t.validateBody("update-client", body); err != nil {
			return out, "", err
		}
		if body.Name != row.Name || body.Description != row.Description || body.ProfileID != row.ProfileID {
			if _, err := t.s.updateClient(ctx, &UpdateClientInput{ID: id, Body: *body}); err != nil {
				return out, "", err
			}
			out.Disconnected = body.ProfileID != row.ProfileID
			out.Changed = true
		}
		if in.RevokeToken {
			if err := t.s.Store.SetClientToken(ctx, id, nil, ""); err != nil {
				return out, "", err
			}
			if err := t.s.reloadAndDisconnect(ctx, id); err != nil {
				return out, "", err
			}
			t.s.audit(ctx, "client.revoked", "client", id, "Token of client "+body.Name+" revoked")
			out.Disconnected, out.Changed = true, true
		}
		text = fmt.Sprintf("Updated client %s.", body.Name)
		if !out.Changed {
			text = fmt.Sprintf("Client %s already has these values; nothing changed.", body.Name)
		}
	}
	// row holds the stored client after the change.
	row, err := t.s.Store.GetClient(ctx, id)
	if err != nil {
		return out, "", err
	}
	// profile holds the profile row for the name.
	profile, err := t.s.Store.GetProfile(ctx, row.ProfileID)
	if err != nil {
		return out, "", err
	}
	out.Client, out.Profile, out.Token = row.Name, profile.Name, tokenState(row)
	out.TokenURL = strings.TrimRight(t.s.publicURL(ctx), "/") + "/clients/" + row.ID
	// b accumulates the text block.
	var b strings.Builder
	fmt.Fprintf(&b, "%s Profile %s, token %s.", text, out.Profile, out.Token)
	if in.RevokeToken {
		b.WriteString(" The token is revoked and the client is disconnected.")
	} else if out.Disconnected {
		b.WriteString(" The profile change disconnected the client; it reconnects with the new tools.")
	}
	if out.Token != "active" {
		fmt.Fprintf(&b, "\nThe user creates a token for this client in the Signalbox UI at %s.", out.TokenURL)
	}
	return out, b.String(), nil
}

// revokeImpact returns the impact of a token revocation without a change.
func (t *sysTools) revokeImpact(ctx context.Context, row db.Client, out saveClientOut) (saveClientOut, string, error) {
	// l holds the live state of the client.
	var l telemetry.ClientLive
	// cl holds one live client.
	for _, cl := range t.s.Live.Snapshot().Clients {
		if cl.ID == row.ID {
			l = cl
		}
	}
	// profile holds the profile row for the name.
	profile, err := t.s.Store.GetProfile(ctx, row.ProfileID)
	if err != nil {
		return out, "", err
	}
	out.Client, out.Profile, out.Token = row.Name, profile.Name, tokenState(row)
	out.TokenURL = strings.TrimRight(t.s.publicURL(ctx), "/") + "/clients/" + row.ID
	return out, fmt.Sprintf("Revoking the token disconnects client %q (%s, %d open sessions). Nothing changed. Call again with confirm: true.",
		row.Name, presenceOf(l), l.OpenSessions), nil
}
