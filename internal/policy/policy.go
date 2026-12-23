// Package policy owns client authentication and profile evaluation: a
// SHA-256 token cache reloaded from the store, and the pure
// BuildProfileView function that maps profile rules, server capability
// lists, and tool settings onto the exposed downstream set.
package policy

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yosida95/uritemplate/v3"

	"signalbox/internal/store"
)

// Profile rule kinds from TDS section 5.5.2.
const (
	// RuleAll includes all tools of all servers, including servers added later.
	RuleAll = "all"
	// RuleServer includes all tools, prompts, and resources of one server.
	RuleServer = "server"
	// RuleTool includes one tool of one server.
	RuleTool = "tool"
)

// Description override modes for ToolOverride.DescriptionMode.
const (
	// DescriptionAppend adds the override text after the upstream description.
	DescriptionAppend = "append"
	// DescriptionReplace replaces the upstream description with the override text.
	DescriptionReplace = "replace"
)

// Skip reason codes for ProfileView.Skipped.
const (
	// ReasonBadInputSchema reports an inputSchema that is not a JSON object with type object.
	ReasonBadInputSchema = "bad-input-schema"
	// ReasonBadOutputSchema reports an outputSchema that does not marshal.
	ReasonBadOutputSchema = "bad-output-schema"
	// ReasonBadSchemaJSON reports a schema that does not marshal or parse.
	ReasonBadSchemaJSON = "bad-schema-json"
	// ReasonBadURI reports a resource URI that does not parse.
	ReasonBadURI = "bad-uri"
	// ReasonBadURITemplate reports a resource template that does not parse.
	ReasonBadURITemplate = "bad-uri-template"
	// ReasonNameConflict reports a tool or prompt whose exposed name another
	// server earlier in slug order already uses, for example server "fs"
	// with tool "read-file" and server "fs-read" with tool "file" under
	// separator "-".
	ReasonNameConflict = "name-conflict"
)

// Signalbox tools levels from TDS section 5.11. The levels are cumulative.
const (
	// SystemOff exposes no Signalbox tool; it is the default of every profile.
	SystemOff = "off"
	// SystemRead exposes the tools that inspect the gateway and change nothing.
	SystemRead = "read"
	// SystemOperate adds the tool that starts, stops, and restarts servers and turns tools on or off.
	SystemOperate = "operate"
	// SystemManage adds the tools that create, change, and delete servers, clients, and profiles.
	SystemManage = "manage"
)

// SystemServerID is the server ID and the name prefix of the built-in
// Signalbox tools. Call records of these tools carry it as their server ID.
const SystemServerID = "signalbox"

// systemTools lists the Signalbox tool names with the lowest level that
// exposes each one, in the order of TDS section 5.11.
var systemTools = []struct {
	// name is the tool name after the prefix.
	name string
	// level is the lowest level that exposes the tool.
	level string
}{
	{"status", SystemRead}, {"list_servers", SystemRead}, {"read_server_logs", SystemRead},
	{"search_calls", SystemRead}, {"list_activity", SystemRead}, {"list_clients", SystemRead},
	{"list_profiles", SystemRead}, {"control_server", SystemOperate},
	{"save_server", SystemManage}, {"save_client", SystemManage}, {"save_profile", SystemManage}, {"delete", SystemManage},
}

// SystemLevelRank orders the Signalbox tools levels: off and unknown values
// are 0, read 1, operate 2, manage 3.
func SystemLevelRank(level string) int {
	switch level {
	case SystemRead:
		return 1
	case SystemOperate:
		return 2
	case SystemManage:
		return 3
	}
	return 0
}

// SystemToolNames returns the Signalbox tool names, without the prefix, that
// one level exposes, in the order of TDS section 5.11.
func SystemToolNames(level string) []string {
	// rank holds the order of the requested level.
	rank := SystemLevelRank(level)
	// out holds the names that the level includes.
	var out []string
	// t holds one Signalbox tool with its level.
	for _, t := range systemTools {
		if SystemLevelRank(t.level) <= rank && rank > 0 {
			out = append(out, t.name)
		}
	}
	return out
}

// SystemToolLevel returns the lowest level that exposes one Signalbox tool
// name without the prefix. It reports false for other names.
func SystemToolLevel(name string) (string, bool) {
	// t holds one Signalbox tool with its level.
	for _, t := range systemTools {
		if t.name == name {
			return t.level, true
		}
	}
	return "", false
}

// Profile is one access profile with its rules.
type Profile struct {
	// ID is the profile ID.
	ID string
	// Name is the display name.
	Name string
	// Rules holds the allow rules; empty means deny by default.
	Rules []ProfileRule
	// SignalboxTools is the Signalbox tools level; empty means off.
	SignalboxTools string
}

// ProfileRule is one allow rule from TDS section 5.5.2.
type ProfileRule struct {
	// Kind is all, server, or tool.
	Kind string
	// ServerID scopes server and tool rules; empty for all-servers rules.
	ServerID string
	// ToolName scopes tool rules; empty otherwise.
	ToolName string
}

// ServerCaps is the per-server input to BuildProfileView.
type ServerCaps struct {
	// ServerID is the server row ID.
	ServerID string
	// Slug is the unique server slug used in exposed names.
	Slug string
	// Enabled is false for disabled servers, which contribute nothing.
	Enabled bool
	// ToolsEnabled maps upstream tool names to their enabled flag.
	// A missing entry means enabled.
	ToolsEnabled map[string]bool
	// ToolOverrides maps upstream tool names to their alias and description
	// override. A missing entry means no override.
	ToolOverrides map[string]ToolOverride
	// Presets holds the parameter presets of the server's tools.
	Presets []Preset
	// Cached holds the cached capability lists; nil contributes nothing.
	Cached *store.CachedLists
	// DisplayName is the server name in the profile instructions; empty selects the slug.
	DisplayName string
	// Description is the admin-written server description for the profile instructions.
	Description string
	// Instructions is the cached upstream server instructions text.
	Instructions string
}

// ToolOverride is the admin alias and description override of one upstream tool.
type ToolOverride struct {
	// Alias replaces the upstream name in the exposed name; empty keeps it.
	Alias string
	// Description is the override text.
	Description string
	// DescriptionMode is "append", "replace", or empty for no override.
	DescriptionMode string
}

// Preset is one parameter preset: an extra exposed tool that calls a base
// tool with fixed argument values.
type Preset struct {
	// ID is the preset row ID.
	ID string
	// ToolName is the upstream name of the base tool.
	ToolName string
	// Name is the preset name, used in the exposed name instead of the tool name.
	Name string
	// Description replaces the base description when not empty.
	Description string
	// Arguments holds the fixed argument values as raw JSON, so numbers keep
	// every digit.
	Arguments map[string]json.RawMessage
}

// ToolConfig holds the stored tool settings and presets of all servers, keyed
// by server ID, for BuildProfileView inputs.
type ToolConfig struct {
	// enabled maps server IDs to per-tool enabled flags.
	enabled map[string]map[string]bool
	// overrides maps server IDs to per-tool alias and description overrides.
	overrides map[string]map[string]ToolOverride
	// presets maps server IDs to their decoded presets.
	presets map[string][]Preset
}

// LoadToolConfig reads every tool setting and preset from the store. A preset
// whose arguments do not decode is skipped with a warning.
func LoadToolConfig(ctx context.Context, st *store.Store) (ToolConfig, error) {
	// settings holds every tool setting ordered by server and tool.
	settings, err := st.ListAllToolSettings(ctx)
	if err != nil {
		return ToolConfig{}, err
	}
	// rows holds every preset ordered by server and name.
	rows, err := st.ListAllToolPresets(ctx)
	if err != nil {
		return ToolConfig{}, err
	}
	// cfg holds the maps under construction.
	cfg := ToolConfig{
		enabled: map[string]map[string]bool{}, overrides: map[string]map[string]ToolOverride{},
		presets: map[string][]Preset{},
	}
	// setting holds one tool setting row.
	for _, setting := range settings {
		if cfg.enabled[setting.ServerID] == nil {
			cfg.enabled[setting.ServerID] = map[string]bool{}
		}
		cfg.enabled[setting.ServerID][setting.ToolName] = setting.Enabled != 0
		if setting.Alias == "" && setting.DescriptionMode == "none" {
			continue
		}
		if cfg.overrides[setting.ServerID] == nil {
			cfg.overrides[setting.ServerID] = map[string]ToolOverride{}
		}
		cfg.overrides[setting.ServerID][setting.ToolName] = ToolOverride{
			Alias: setting.Alias, Description: setting.Description, DescriptionMode: setting.DescriptionMode,
		}
	}
	// row holds one preset row.
	for _, row := range rows {
		// args holds the decoded fixed arguments.
		var args map[string]json.RawMessage
		if err := json.Unmarshal([]byte(row.Arguments), &args); err != nil {
			slog.Warn("policy skipped undecodable preset", "server", row.ServerID, "preset", row.Name, "error", err)
			continue
		}
		cfg.presets[row.ServerID] = append(cfg.presets[row.ServerID], Preset{
			ID: row.ID, ToolName: row.ToolName, Name: row.Name, Description: row.Description, Arguments: args,
		})
	}
	return cfg, nil
}

// Apply sets the tool flags, overrides, and presets of the server on caps.
func (c ToolConfig) Apply(caps *ServerCaps) {
	caps.ToolsEnabled = c.enabled[caps.ServerID]
	caps.ToolOverrides = c.overrides[caps.ServerID]
	caps.Presets = c.presets[caps.ServerID]
}

// ExposedTool is one downstream tool name with its upstream origin.
type ExposedTool struct {
	// Name is the exposed name: slug + separator + (alias, preset name, or upstream name).
	Name string
	// ServerID is the owning server row ID.
	ServerID string
	// UpstreamName is the tool name on the upstream server.
	UpstreamName string
	// Tool is the upstream definition with the description override and, for
	// a preset, the reduced input schema applied.
	Tool *mcp.Tool
	// Preset holds the fixed arguments as raw JSON that the gateway merges
	// into each call; nil for a plain tool.
	Preset map[string]json.RawMessage
}

// ExposedPrompt is one downstream prompt name with its upstream origin.
type ExposedPrompt struct {
	// Name is the exposed name: slug + separator + upstream name.
	Name string
	// ServerID is the owning server row ID.
	ServerID string
	// UpstreamName is the prompt name on the upstream server.
	UpstreamName string
	// Prompt is the cached upstream definition.
	Prompt *mcp.Prompt
}

// ExposedResource is one downstream resource URI with its owning server.
type ExposedResource struct {
	// URI is the resource URI, passed through unchanged.
	URI string
	// ServerID is the owning server row ID.
	ServerID string
	// Resource is the cached upstream definition.
	Resource *mcp.Resource
}

// ExposedTemplate is one downstream resource template with its owning server.
type ExposedTemplate struct {
	// URITemplate is the template, passed through unchanged.
	URITemplate string
	// ServerID is the owning server row ID.
	ServerID string
	// Template is the cached upstream definition.
	Template *mcp.ResourceTemplate
}

// URIConflict records two servers that list the same URI or template; the
// first slug in sort order wins and serves it.
type URIConflict struct {
	// URI is the conflicting resource URI or resource template.
	URI string
	// WinnerServerID serves the URI.
	WinnerServerID string
	// LoserServerIDs list the same URI but lose the routing.
	LoserServerIDs []string
}

// SkippedItem is one upstream definition excluded for failing sync
// validation, with a machine-readable reason code.
type SkippedItem struct {
	// ServerID is the owning server row ID.
	ServerID string
	// Name is the upstream tool, resource, or template name.
	Name string
	// Reason is one of the Reason* codes.
	Reason string
}

// ProfileView is the exposed downstream set for one profile.
type ProfileView struct {
	// Tools holds exposed tools sorted by exposed name.
	Tools []ExposedTool
	// Prompts holds exposed prompts sorted by exposed name.
	Prompts []ExposedPrompt
	// Resources holds routed resources sorted by URI.
	Resources []ExposedResource
	// Templates holds routed templates sorted by template.
	Templates []ExposedTemplate
	// Conflicts holds URI conflicts sorted by URI.
	Conflicts []URIConflict
	// Skipped holds invalid definitions sorted by server, then name.
	Skipped []SkippedItem
	// SystemLevel is the Signalbox tools level of the profile: off, read,
	// operate, or manage.
	SystemLevel string
	// SystemTools holds the exposed names of the Signalbox tools of the
	// level, sorted. The rules never add them: only the level does.
	SystemTools []string
	// Instructions is the MCP server instructions text for clients of the
	// profile: a catalog of the Signalbox tools and the included servers,
	// then their upstream instructions. It is empty when the profile
	// includes no server and no Signalbox tool.
	Instructions string
	// Revision is a hash that changes iff the exposed set or the instructions change.
	Revision string
}

// maxUpstreamInstructions caps the upstream instructions of one server in
// the profile instructions, in runes. Clients can truncate the whole text,
// so one long upstream text must not push out the servers after it.
const maxUpstreamInstructions = 1000

// HashToken returns the SHA-256 hex of one client bearer token.
func HashToken(token string) string {
	// sum holds the SHA-256 digest of the token.
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Cache is the in-memory client token map for authentication.
type Cache struct {
	// mu guards the token and client maps.
	mu sync.RWMutex
	// byHash maps token hex hashes to client entries.
	byHash map[string]cacheEntry
	// byClient maps client IDs to profile and exposure routes, including clients without a token.
	byClient map[string]clientRoute
	// store loads the client rows on Reload.
	store *store.Store
	// reloadMu serializes Reload so an older snapshot never replaces a newer one.
	reloadMu sync.Mutex
}

// cacheEntry is one authenticated client with its profile.
type cacheEntry struct {
	// clientID is the client row ID.
	clientID string
	// profileID is the client's profile ID.
	profileID string
}

// clientRoute is the profile, exposure, and pinned tools of one client.
type clientRoute struct {
	// profileID is the client's profile ID.
	profileID string
	// exposure is the client's exposure mode: auto, direct, or deferred.
	exposure string
	// pins holds canonical sorted pinned tool names and must not be modified.
	pins []string
}

// NewCache creates a token cache over the given store.
func NewCache(st *store.Store) *Cache {
	return &Cache{byHash: map[string]cacheEntry{}, byClient: map[string]clientRoute{}, store: st}
}

// Reload rebuilds the token map from the store, dropping revoked clients
// and rows without a token hash.
func (c *Cache) Reload(ctx context.Context) error {
	c.reloadMu.Lock()
	defer c.reloadMu.Unlock()
	// rows holds all client rows for the rebuild.
	rows, err := c.store.ListClients(ctx)
	if err != nil {
		return err
	}
	// next holds the rebuilt map swapped in under the write lock.
	next := make(map[string]cacheEntry, len(rows))
	// routes holds the client to profile and exposure map, including tokenless clients.
	routes := make(map[string]clientRoute, len(rows))
	// row holds one client row for the map entry.
	for _, row := range rows {
		routes[row.ID] = clientRoute{profileID: row.ProfileID, exposure: row.Exposure, pins: store.ParsePinnedTools(row.PinnedTools)}
		if len(row.TokenHash) == 0 || row.RevokedAt.Valid {
			continue
		}
		next[hex.EncodeToString(row.TokenHash)] = cacheEntry{clientID: row.ID, profileID: row.ProfileID}
	}
	c.mu.Lock()
	c.byHash = next
	c.byClient = routes
	c.mu.Unlock()
	return nil
}

// ProfileOf returns the profile ID of one client ID, including tokenless
// clients such as the built-in anonymous client. It reports false when the
// client is unknown. The gateway uses it to select the profile server.
func (c *Cache) ProfileOf(clientID string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	// route holds the route of the client ID.
	route, ok := c.byClient[clientID]
	return route.profileID, ok
}

// ClientRoute returns the profile ID, exposure mode, and canonical sorted
// pinned tool names of one client ID, including tokenless clients, under one
// lock so all values belong to the same reloaded snapshot. The returned pins
// slice is read-only and must not be modified. It reports false when the
// client is unknown.
func (c *Cache) ClientRoute(clientID string) (profileID, exposure string, pins []string, ok bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	// route holds the route of the client ID.
	route, ok := c.byClient[clientID]
	if !ok {
		return "", "", nil, false
	}
	return route.profileID, route.exposure, route.pins, true
}

// UsesPins reports whether any non-direct client of profileID has exactly
// the given pinned tool set. The gateway uses it to evict pinned views.
func (c *Cache) UsesPins(profileID string, pins []string) bool {
	// want holds the canonical form of the candidate pinned set.
	want := store.CanonicalPinnedTools(pins)
	c.mu.RLock()
	defer c.mu.RUnlock()
	// route holds one client route of the cache.
	for _, route := range c.byClient {
		if route.profileID == profileID && route.exposure != "direct" && slices.Equal(route.pins, want) {
			return true
		}
	}
	return false
}

// Authenticate maps one bearer token to its client and profile IDs.
// Unknown, empty, or revoked tokens report ok false.
func (c *Cache) Authenticate(token string) (clientID, profileID string, ok bool) {
	if token == "" {
		return "", "", false
	}
	// want holds the hex hash of the presented token.
	want := HashToken(token)
	c.mu.RLock()
	defer c.mu.RUnlock()
	// h holds one stored hash for the constant-time comparison.
	for h, e := range c.byHash {
		if subtle.ConstantTimeCompare([]byte(h), []byte(want)) == 1 {
			return e.clientID, e.profileID, true
		}
	}
	return "", "", false
}

// BuildProfileView maps profile rules, server capability lists, and tool
// settings onto the exposed downstream set per TDS sections 5.2.3 and
// 5.5.2. Deny is the default: a tool is exposed only if a rule includes it,
// its server is enabled, and the tool is enabled. Servers without a cached
// list contribute nothing. Invalid definitions are skipped with a reason
// code. The revision hash changes iff the exposed set changes, so the same
// set in a different input order yields the same revision.
func BuildProfileView(profile Profile, servers []ServerCaps, separator string) ProfileView {
	// ordered holds the servers sorted by slug for deterministic conflicts.
	ordered := make([]ServerCaps, len(servers))
	copy(ordered, servers)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Slug != ordered[j].Slug {
			return ordered[i].Slug < ordered[j].Slug
		}
		return ordered[i].ServerID < ordered[j].ServerID
	})
	// view accumulates the exposed sets.
	view := ProfileView{SystemLevel: SystemOff}
	if SystemLevelRank(profile.SignalboxTools) > 0 {
		view.SystemLevel = profile.SignalboxTools
	}
	// route maps a resource URI to its winning server index in view.Resources.
	route := map[string]struct{}{}
	// conflictLosers maps a URI to losing server IDs.
	conflictLosers := map[string][]string{}
	// conflictWinner maps a URI to the winning server ID.
	conflictWinner := map[string]string{}
	// toolNames and promptNames hold the exposed names already taken; the
	// first server in slug order keeps a name, like a duplicate URI.
	toolNames := map[string]struct{}{}
	promptNames := map[string]struct{}{}
	// name holds one Signalbox tool name. Its exposed name is reserved
	// before any server, so an upstream server with the slug signalbox
	// loses a colliding tool with reason name-conflict.
	for _, name := range SystemToolNames(view.SystemLevel) {
		// exposed holds the exposed Signalbox tool name.
		exposed := SystemServerID + separator + name
		view.SystemTools = append(view.SystemTools, exposed)
		toolNames[exposed] = struct{}{}
	}
	sort.Strings(view.SystemTools)
	// srv holds one server input for rule evaluation.
	for _, srv := range ordered {
		// all reports whether the rules include every tool of the server.
		// allowed holds the individually included upstream tool names.
		// visible reports whether prompts and resources show for the server.
		all, allowed, visible := rulesForServer(profile.Rules, srv.ServerID)
		if !srv.Enabled || srv.Cached == nil {
			continue
		}
		// tool holds one cached tool for the exposure check.
		for _, tool := range srv.Cached.Tools {
			if tool == nil {
				continue
			}
			// override holds the alias and description override of the tool.
			override := srv.ToolOverrides[tool.Name]
			// matched reports whether a rule includes the tool by upstream name or alias.
			matched := all || allowed[tool.Name] || (override.Alias != "" && allowed[override.Alias])
			if !matched {
				continue
			}
			// enabled reports the per-tool flag; absent means enabled.
			if enabled, ok := srv.ToolsEnabled[tool.Name]; ok && !enabled {
				continue
			}
			// reason reports the sync validation failure, empty when valid.
			if reason := checkTool(tool); reason != "" {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: tool.Name, Reason: reason})
				continue
			}
			// exposed holds the name segment after the separator.
			exposed := tool.Name
			if override.Alias != "" {
				exposed = override.Alias
			}
			// name holds the exposed tool name.
			name := srv.Slug + separator + exposed
			if _, taken := toolNames[name]; taken {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: tool.Name, Reason: ReasonNameConflict})
				continue
			}
			toolNames[name] = struct{}{}
			view.Tools = append(view.Tools, ExposedTool{
				Name:         name,
				ServerID:     srv.ServerID,
				UpstreamName: tool.Name,
				Tool:         withDescriptionOverride(tool, override),
			})
		}
		// preset holds one parameter preset for exposure as a tool.
		for _, preset := range srv.Presets {
			if !all && !allowed[preset.Name] {
				continue
			}
			// base holds the cached base tool of the preset.
			base := findTool(srv.Cached.Tools, preset.ToolName)
			if base == nil {
				continue
			}
			if enabled, ok := srv.ToolsEnabled[base.Name]; ok && !enabled {
				continue
			}
			if reason := checkTool(base); reason != "" {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: preset.Name, Reason: reason})
				continue
			}
			// name holds the exposed preset tool name.
			name := srv.Slug + separator + preset.Name
			if _, taken := toolNames[name]; taken {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: preset.Name, Reason: ReasonNameConflict})
				continue
			}
			toolNames[name] = struct{}{}
			view.Tools = append(view.Tools, ExposedTool{
				Name:         name,
				ServerID:     srv.ServerID,
				UpstreamName: base.Name,
				Tool:         presetTool(base, preset),
				Preset:       preset.Arguments,
			})
		}
		if !visible {
			continue
		}
		// prompt holds one cached prompt for prefix exposure.
		for _, prompt := range srv.Cached.Prompts {
			if prompt == nil {
				continue
			}
			// name holds the exposed prompt name.
			name := srv.Slug + separator + prompt.Name
			if _, taken := promptNames[name]; taken {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: prompt.Name, Reason: ReasonNameConflict})
				continue
			}
			promptNames[name] = struct{}{}
			view.Prompts = append(view.Prompts, ExposedPrompt{
				Name:         name,
				ServerID:     srv.ServerID,
				UpstreamName: prompt.Name,
				Prompt:       prompt,
			})
		}
		// resource holds one cached resource for URI routing.
		for _, resource := range srv.Cached.Resources {
			if resource == nil {
				continue
			}
			if !validURI(resource.URI) {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: resource.Name, Reason: ReasonBadURI})
				continue
			}
			if _, ok := route[resource.URI]; ok {
				conflictLosers[resource.URI] = append(conflictLosers[resource.URI], srv.ServerID)
				continue
			}
			route[resource.URI] = struct{}{}
			conflictWinner[resource.URI] = srv.ServerID
			view.Resources = append(view.Resources, ExposedResource{URI: resource.URI, ServerID: srv.ServerID, Resource: resource})
		}
		// template holds one cached template for routing. Like resources,
		// the first slug in sort order wins a duplicate template.
		for _, template := range srv.Cached.Templates {
			if template == nil {
				continue
			}
			if !validURITemplate(template.URITemplate) {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: template.Name, Reason: ReasonBadURITemplate})
				continue
			}
			if _, ok := route[template.URITemplate]; ok {
				conflictLosers[template.URITemplate] = append(conflictLosers[template.URITemplate], srv.ServerID)
				continue
			}
			route[template.URITemplate] = struct{}{}
			conflictWinner[template.URITemplate] = srv.ServerID
			view.Templates = append(view.Templates, ExposedTemplate{URITemplate: template.URITemplate, ServerID: srv.ServerID, Template: template})
		}
	}
	sort.Slice(view.Tools, func(i, j int) bool { return view.Tools[i].Name < view.Tools[j].Name })
	sort.Slice(view.Prompts, func(i, j int) bool { return view.Prompts[i].Name < view.Prompts[j].Name })
	sort.Slice(view.Resources, func(i, j int) bool { return view.Resources[i].URI < view.Resources[j].URI })
	sort.Slice(view.Templates, func(i, j int) bool { return view.Templates[i].URITemplate < view.Templates[j].URITemplate })
	sort.Slice(view.Skipped, func(i, j int) bool {
		if view.Skipped[i].ServerID != view.Skipped[j].ServerID {
			return view.Skipped[i].ServerID < view.Skipped[j].ServerID
		}
		return view.Skipped[i].Name < view.Skipped[j].Name
	})
	// uri holds one conflicting URI for the sorted conflict list.
	for uri, losers := range conflictLosers {
		sort.Strings(losers)
		view.Conflicts = append(view.Conflicts, URIConflict{URI: uri, WinnerServerID: conflictWinner[uri], LoserServerIDs: losers})
	}
	sort.Slice(view.Conflicts, func(i, j int) bool { return view.Conflicts[i].URI < view.Conflicts[j].URI })
	view.Instructions = buildInstructions(ordered, view, separator)
	view.Revision = hashExposedSet(view)
	return view
}

// systemCatalogLines holds the catalog text of the Signalbox tools for each
// level after the name prefix, from TDS section 5.11.
var systemCatalogLines = map[string]string{
	SystemRead: "Inspect this gateway: server state and logs, calls, activity, clients, and profiles.",
	SystemOperate: "Inspect this gateway: server state and logs, calls, activity, clients, and profiles. " +
		"Start, stop, and restart servers; turn tools on or off.",
	SystemManage: "Inspect this gateway: server state and logs, calls, activity, clients, and profiles. " +
		"Start, stop, and restart servers; turn tools on or off. " +
		"Create, change, and delete servers, clients, and profiles.",
}

// buildInstructions returns the profile instructions: a header, the catalog
// line of the Signalbox tools when the level is not off, one catalog line for
// each server with at least one exposed item in slug order, then the
// upstream instructions of those servers, each capped at
// maxUpstreamInstructions runes. The catalog comes first because clients
// that truncate the text keep its start. It returns "" for an empty view.
func buildInstructions(ordered []ServerCaps, view ProfileView, separator string) string {
	// included marks the servers that own an exposed item.
	included := map[string]bool{}
	// t holds one exposed tool for the server set.
	for _, t := range view.Tools {
		included[t.ServerID] = true
	}
	// p holds one exposed prompt for the server set.
	for _, p := range view.Prompts {
		included[p.ServerID] = true
	}
	// r holds one routed resource for the server set.
	for _, r := range view.Resources {
		included[r.ServerID] = true
	}
	// t holds one routed template for the server set.
	for _, t := range view.Templates {
		included[t.ServerID] = true
	}
	if len(included) == 0 && len(view.SystemTools) == 0 {
		return ""
	}
	// catalog accumulates the header and the server lines.
	var catalog strings.Builder
	catalog.WriteString("Signalbox gateway: tools, prompts, and resources from several MCP servers. ")
	catalog.WriteString("Each tool and prompt name starts with the prefix of its server.\n\nServers:\n")
	// line holds the Signalbox catalog text of the level; empty for off.
	if line := systemCatalogLines[view.SystemLevel]; line != "" {
		fmt.Fprintf(&catalog, "- %s (Signalbox): %s\n", SystemServerID+separator, line)
	}
	// details accumulates the upstream instructions sections.
	var details strings.Builder
	// srv holds one server in slug order.
	for _, srv := range ordered {
		if !included[srv.ServerID] {
			continue
		}
		// name holds the display name, or the slug when it is empty.
		name := oneLine(srv.DisplayName)
		if name == "" {
			name = srv.Slug
		}
		// prefix holds the name prefix of the server's tools and prompts.
		prefix := srv.Slug + separator
		fmt.Fprintf(&catalog, "- %s (%s)", prefix, name)
		// description holds the admin description on one line.
		if description := oneLine(srv.Description); description != "" {
			catalog.WriteString(": " + description)
		}
		catalog.WriteString("\n")
		// upstream holds the trimmed upstream instructions.
		upstream := strings.TrimSpace(srv.Instructions)
		if upstream == "" {
			continue
		}
		// runes holds the upstream text as runes for the cap.
		if runes := []rune(upstream); len(runes) > maxUpstreamInstructions {
			upstream = strings.TrimSpace(string(runes[:maxUpstreamInstructions])) + "…"
		}
		fmt.Fprintf(&details, "\nInstructions from %s (names start with %s):\n%s\n", name, prefix, upstream)
	}
	return catalog.String() + details.String()
}

// oneLine collapses all whitespace runs, including line breaks, to single
// spaces, so a value fits on one catalog line.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// rulesForServer evaluates the profile rules for one server. It returns the
// all-tools flag, the individually allowed upstream tool names, and whether
// prompts and resources stay visible for the server.
func rulesForServer(rules []ProfileRule, serverID string) (all bool, allowed map[string]bool, visible bool) {
	// allowed holds upstream tool names the rules include.
	allowed = map[string]bool{}
	// rule holds one profile rule for evaluation.
	for _, rule := range rules {
		switch rule.Kind {
		case RuleAll:
			all = true
			visible = true
		case RuleServer:
			if rule.ServerID == serverID {
				all = true
				visible = true
			}
		case RuleTool:
			if rule.ServerID == serverID {
				allowed[rule.ToolName] = true
				visible = true
			}
		}
	}
	return all, allowed, visible
}

// findTool returns the cached tool with the upstream name, or nil.
func findTool(tools []*mcp.Tool, name string) *mcp.Tool {
	// t holds one cached tool for the name match.
	for _, t := range tools {
		if t != nil && t.Name == name {
			return t
		}
	}
	return nil
}

// withDescriptionOverride returns the tool with the override description
// applied. It returns the cached tool itself when the override is empty, and
// otherwise a copy, so the cache stays unchanged.
func withDescriptionOverride(tool *mcp.Tool, override ToolOverride) *mcp.Tool {
	switch override.DescriptionMode {
	case DescriptionAppend:
		// cp holds the copy that carries the changed description.
		cp := *tool
		if tool.Description == "" {
			cp.Description = override.Description
		} else {
			cp.Description = tool.Description + "\n\n" + override.Description
		}
		return &cp
	case DescriptionReplace:
		cp := *tool
		cp.Description = override.Description
		return &cp
	}
	return tool
}

// presetTool returns the exposed definition of one preset: a copy of the base
// tool with the preset description, when set, and an input schema without the
// fixed properties. checkTool already accepted the base schema, so the
// remarshal cannot fail for a valid tool.
func presetTool(base *mcp.Tool, preset Preset) *mcp.Tool {
	// cp holds the copy that carries the preset definition.
	cp := *base
	if preset.Description != "" {
		cp.Description = preset.Description
	}
	// raw holds the base schema JSON; schema holds an independent decoded copy.
	raw, _ := json.Marshal(base.InputSchema)
	// schema holds the decoded schema object for the edit.
	var schema map[string]any
	_ = json.Unmarshal(raw, &schema)
	if props, ok := schema["properties"].(map[string]any); ok {
		// name holds one fixed argument name to drop from the schema.
		for name := range preset.Arguments {
			delete(props, name)
		}
	}
	if required, ok := schema["required"].([]any); ok {
		// kept holds the required names that stay open for the caller.
		kept := make([]any, 0, len(required))
		// r holds one required property name.
		for _, r := range required {
			if name, isString := r.(string); isString {
				if _, fixed := preset.Arguments[name]; fixed {
					continue
				}
			}
			kept = append(kept, r)
		}
		if len(kept) == 0 {
			delete(schema, "required")
		} else {
			schema["required"] = kept
		}
	}
	cp.InputSchema = schema
	return &cp
}

// checkTool validates one tool definition per the sync rules. Empty means valid.
func checkTool(tool *mcp.Tool) string {
	// raw holds the remarshaled input schema for the object check.
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return ReasonBadSchemaJSON
	}
	// decoded holds the input schema as a generic object.
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return ReasonBadSchemaJSON
	}
	// typ holds the schema type, which must be the string "object".
	typ, ok := decoded["type"].(string)
	if !ok || typ != "object" {
		return ReasonBadInputSchema
	}
	if tool.OutputSchema != nil {
		if _, err := json.Marshal(tool.OutputSchema); err != nil {
			return ReasonBadOutputSchema
		}
	}
	return ""
}

// validURI reports whether one resource URI parses.
func validURI(uri string) bool {
	if uri == "" {
		return false
	}
	// u holds the parsed URI.
	u, err := url.Parse(uri)
	if err != nil {
		return false
	}
	return u.Scheme != "" || u.Path != "" || u.Host != ""
}

// validURITemplate reports whether one template is valid RFC 6570 syntax, as
// the go-sdk resource router requires, and parses after placeholder
// substitution with balanced non-nested braces.
func validURITemplate(template string) bool {
	if template == "" {
		return false
	}
	if _, err := uritemplate.New(template); err != nil {
		return false
	}
	// depth tracks brace nesting; names must be non-empty and unnested.
	depth := 0
	// start marks the current placeholder start.
	start := -1
	// replaced accumulates the template with placeholders substituted.
	var replaced strings.Builder
	// i scans the template byte indexes; c holds the current byte.
	for i := range len(template) {
		// c holds the current byte.
		c := template[i]
		switch c {
		case '{':
			if depth > 0 {
				return false
			}
			depth = 1
			start = i
		case '}':
			if depth != 1 || i == start+1 {
				return false
			}
			depth = 0
			// A placeholder after a colon can be a port, which must be digits.
			if start > 0 && template[start-1] == ':' {
				replaced.WriteString("1")
			} else {
				replaced.WriteString("x")
			}
		default:
			if depth == 0 {
				replaced.WriteByte(c)
			}
		}
	}
	if depth != 0 {
		return false
	}
	return validURI(replaced.String())
}

// hashExposedSet returns the revision hash over the sorted exposed set and
// the instructions, including the marshaled definitions so a description or
// schema change changes the revision. Definition encoding matches the
// capability cache.
func hashExposedSet(view ProfileView) string {
	// b accumulates the canonical exposed-set encoding.
	var b strings.Builder
	// marshal renders one definition for the hash; unmarshalable values
	// cannot occur for cache-decoded definitions, so errors contribute nothing.
	marshal := func(v any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(raw)
	}
	// t holds one exposed tool for the hash.
	for _, t := range view.Tools {
		fmt.Fprintf(&b, "t:%s:%s:%s:%s:%s\n", t.Name, t.ServerID, t.UpstreamName, marshal(t.Tool), marshal(t.Preset))
	}
	// p holds one exposed prompt for the hash.
	for _, p := range view.Prompts {
		fmt.Fprintf(&b, "p:%s:%s:%s:%s\n", p.Name, p.ServerID, p.UpstreamName, marshal(p.Prompt))
	}
	// r holds one routed resource for the hash.
	for _, r := range view.Resources {
		fmt.Fprintf(&b, "r:%s:%s:%s\n", r.URI, r.ServerID, marshal(r.Resource))
	}
	// t holds one routed template for the hash.
	for _, t := range view.Templates {
		fmt.Fprintf(&b, "tpl:%s:%s:%s\n", t.URITemplate, t.ServerID, marshal(t.Template))
	}
	// name holds one exposed Signalbox tool name for the hash.
	for _, name := range view.SystemTools {
		fmt.Fprintf(&b, "sys:%s:%s\n", view.SystemLevel, name)
	}
	fmt.Fprintf(&b, "i:%s\n", view.Instructions)
	// sum holds the SHA-256 digest of the canonical encoding.
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
