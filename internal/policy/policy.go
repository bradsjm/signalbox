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
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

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
)

// Profile is one access profile with its rules.
type Profile struct {
	// ID is the profile ID.
	ID string
	// Name is the display name.
	Name string
	// Rules holds the allow rules; empty means deny by default.
	Rules []ProfileRule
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

// CachedLists holds one server's cached upstream definitions as go-sdk types.
type CachedLists struct {
	// Tools holds the cached tool definitions.
	Tools []*mcp.Tool
	// Prompts holds the cached prompt definitions.
	Prompts []*mcp.Prompt
	// Resources holds the cached resource definitions.
	Resources []*mcp.Resource
	// Templates holds the cached resource templates.
	Templates []*mcp.ResourceTemplate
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
	// Cached holds the cached capability lists; nil contributes nothing.
	Cached *CachedLists
}

// ExposedTool is one downstream tool name with its upstream origin.
type ExposedTool struct {
	// Name is the exposed name: slug + separator + upstream name.
	Name string
	// ServerID is the owning server row ID.
	ServerID string
	// UpstreamName is the tool name on the upstream server.
	UpstreamName string
	// Tool is the cached upstream definition.
	Tool *mcp.Tool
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

// URIConflict records two servers that list the same URI; the first slug in
// sort order wins and serves the URI.
type URIConflict struct {
	// URI is the conflicting resource URI.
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
	// Revision is a hash that changes iff the exposed set changes.
	Revision string
}

// HashToken returns the SHA-256 hex of one client bearer token.
func HashToken(token string) string {
	// sum holds the SHA-256 digest of the token.
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Cache is the in-memory client token map for authentication.
type Cache struct {
	// mu guards the token map.
	mu sync.RWMutex
	// byHash maps token hex hashes to client entries.
	byHash map[string]cacheEntry
	// store loads the client rows on Reload.
	store *store.Store
}

// cacheEntry is one authenticated client with its profile.
type cacheEntry struct {
	// clientID is the client row ID.
	clientID string
	// profileID is the client's profile ID.
	profileID string
}

// NewCache creates a token cache over the given store.
func NewCache(st *store.Store) *Cache {
	return &Cache{byHash: map[string]cacheEntry{}, store: st}
}

// Reload rebuilds the token map from the store, dropping revoked clients
// and rows without a token hash.
func (c *Cache) Reload(ctx context.Context) error {
	// rows holds all client rows for the rebuild.
	rows, err := c.store.ListClients(ctx)
	if err != nil {
		return err
	}
	// next holds the rebuilt map swapped in under the write lock.
	next := make(map[string]cacheEntry, len(rows))
	// row holds one client row for the map entry.
	for _, row := range rows {
		if len(row.TokenHash) == 0 || row.RevokedAt.Valid {
			continue
		}
		next[hex.EncodeToString(row.TokenHash)] = cacheEntry{clientID: row.ID, profileID: row.ProfileID}
	}
	c.mu.Lock()
	c.byHash = next
	c.mu.Unlock()
	return nil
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
	view := ProfileView{}
	// route maps a resource URI to its winning server index in view.Resources.
	route := map[string]struct{}{}
	// conflictLosers maps a URI to losing server IDs.
	conflictLosers := map[string][]string{}
	// conflictWinner maps a URI to the winning server ID.
	conflictWinner := map[string]string{}
	// srv holds one server input for rule evaluation.
	for _, srv := range ordered {
		// allowed holds upstream tool names the rules include.
		// visible reports whether prompts and resources show for the server.
		allowed, visible := rulesForServer(profile.Rules, srv.ServerID)
		if !srv.Enabled || srv.Cached == nil {
			continue
		}
		// tool holds one cached tool for the exposure check.
		for _, tool := range srv.Cached.Tools {
			if tool == nil {
				continue
			}
			if !allowed["*"] && !allowed[tool.Name] {
				continue
			}
			if enabled, ok := srv.ToolsEnabled[tool.Name]; ok && !enabled {
				continue
			}
			if reason := checkTool(tool); reason != "" {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: tool.Name, Reason: reason})
				continue
			}
			view.Tools = append(view.Tools, ExposedTool{
				Name:         srv.Slug + separator + tool.Name,
				ServerID:     srv.ServerID,
				UpstreamName: tool.Name,
				Tool:         tool,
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
			view.Prompts = append(view.Prompts, ExposedPrompt{
				Name:         srv.Slug + separator + prompt.Name,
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
		// template holds one cached template for routing.
		for _, template := range srv.Cached.Templates {
			if template == nil {
				continue
			}
			if !validURITemplate(template.URITemplate) {
				view.Skipped = append(view.Skipped, SkippedItem{ServerID: srv.ServerID, Name: template.Name, Reason: ReasonBadURITemplate})
				continue
			}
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
	view.Revision = hashExposedSet(view)
	return view
}

// rulesForServer evaluates the profile rules for one server. It returns the
// allowed upstream tool names ("*" for all) and whether prompts and
// resources stay visible for the server.
func rulesForServer(rules []ProfileRule, serverID string) (allowed map[string]bool, visible bool) {
	// allowed holds upstream tool names the rules include.
	allowed = map[string]bool{}
	// rule holds one profile rule for evaluation.
	for _, rule := range rules {
		switch rule.Kind {
		case RuleAll:
			allowed["*"] = true
			visible = true
		case RuleServer:
			if rule.ServerID == serverID {
				allowed["*"] = true
				visible = true
			}
		case RuleTool:
			if rule.ServerID == serverID {
				allowed[rule.ToolName] = true
				visible = true
			}
		}
	}
	return allowed, visible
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

// validURITemplate reports whether one RFC 6570 template parses after
// placeholder substitution, with balanced non-nested braces.
func validURITemplate(template string) bool {
	if template == "" {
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
			replaced.WriteString("x")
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

// MarshalLists encodes cached capability lists to the server_capabilities
// JSON columns and returns the content hash over the encoded bytes.
func MarshalLists(tools []*mcp.Tool, prompts []*mcp.Prompt, resources []*mcp.Resource, templates []*mcp.ResourceTemplate) (toolsJSON, promptsJSON, resourcesJSON, templatesJSON, hash string, err error) {
	// encode marshals one list to JSON, using [] for a nil list.
	encode := func(v any) (string, error) {
		// raw holds the encoded list bytes.
		raw, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		if string(raw) == "null" {
			return "[]", nil
		}
		return string(raw), nil
	}
	// err reports the first list encoding failure.
	if toolsJSON, err = encode(tools); err != nil {
		return "", "", "", "", "", err
	}
	if promptsJSON, err = encode(prompts); err != nil {
		return "", "", "", "", "", err
	}
	if resourcesJSON, err = encode(resources); err != nil {
		return "", "", "", "", "", err
	}
	if templatesJSON, err = encode(templates); err != nil {
		return "", "", "", "", "", err
	}
	// sum holds the SHA-256 digest over the four encoded lists.
	sum := sha256.Sum256([]byte(toolsJSON + "\n" + promptsJSON + "\n" + resourcesJSON + "\n" + templatesJSON))
	return toolsJSON, promptsJSON, resourcesJSON, templatesJSON, hex.EncodeToString(sum[:]), nil
}

// UnmarshalLists decodes the server_capabilities JSON columns back to go-sdk types.
func UnmarshalLists(toolsJSON, promptsJSON, resourcesJSON, templatesJSON string) (CachedLists, error) {
	// out holds the decoded lists.
	var out CachedLists
	// decode unmarshals one column, treating empty as an empty list.
	decode := func(raw string, v any) error {
		if raw == "" {
			raw = "[]"
		}
		return json.Unmarshal([]byte(raw), v)
	}
	if err := decode(toolsJSON, &out.Tools); err != nil {
		return CachedLists{}, fmt.Errorf("policy: decode tools: %w", err)
	}
	if err := decode(promptsJSON, &out.Prompts); err != nil {
		return CachedLists{}, fmt.Errorf("policy: decode prompts: %w", err)
	}
	if err := decode(resourcesJSON, &out.Resources); err != nil {
		return CachedLists{}, fmt.Errorf("policy: decode resources: %w", err)
	}
	if err := decode(templatesJSON, &out.Templates); err != nil {
		return CachedLists{}, fmt.Errorf("policy: decode templates: %w", err)
	}
	return out, nil
}

// hashExposedSet returns the revision hash over the sorted exposed set.
func hashExposedSet(view ProfileView) string {
	// b accumulates the canonical exposed-set encoding.
	var b strings.Builder
	// t holds one exposed tool for the hash.
	for _, t := range view.Tools {
		fmt.Fprintf(&b, "t:%s:%s:%s\n", t.Name, t.ServerID, t.UpstreamName)
	}
	// p holds one exposed prompt for the hash.
	for _, p := range view.Prompts {
		fmt.Fprintf(&b, "p:%s:%s:%s\n", p.Name, p.ServerID, p.UpstreamName)
	}
	// r holds one routed resource for the hash.
	for _, r := range view.Resources {
		fmt.Fprintf(&b, "r:%s:%s\n", r.URI, r.ServerID)
	}
	// t holds one routed template for the hash.
	for _, t := range view.Templates {
		fmt.Fprintf(&b, "tpl:%s:%s\n", t.URITemplate, t.ServerID)
	}
	// sum holds the SHA-256 digest of the canonical encoding.
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
