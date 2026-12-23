// Contract: BuildProfileView exposes exactly the tools, prompts, resources,
// and templates the profile rules allow, with deterministic names and order,
// instructions that list exactly the included servers with capped upstream
// text, and a revision hash that tracks the exposed set and the
// instructions; Authenticate maps tokens to clients through the reloaded
// cache, and ClientRoute returns a client's profile, exposure, and pinned
// tools together, while UsesPins includes Direct clients that can request Deferred by URL.
// Defect: a wrong rule evaluation leaks tools to another profile or hides
// allowed tools; an unstable revision causes endless downstream resyncs; two
// servers that expose the same tool or prompt name route calls to whichever
// registered last; a valid RFC 6570 template with a port placeholder is
// rejected as a bad URI template and its resources vanish from the view;
// instructions name an excluded or disabled server, cut multi-byte upstream
// text by bytes, or keep a stale description because the revision ignores it.
// No stronger test covers this: no earlier test exercises profile evaluation
// or template validation with a port placeholder.
package policy

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
)

// toolDef builds a cached tool with a valid object input schema.
func toolDef(name string) *mcp.Tool {
	return &mcp.Tool{Name: name, Description: "d " + name, InputSchema: map[string]any{"type": "object"}}
}

// badTool builds a cached tool with an invalid input schema.
func badTool(name string) *mcp.Tool {
	return &mcp.Tool{Name: name, Description: "bad " + name, InputSchema: map[string]any{"type": "array"}}
}

// promptDef builds a cached prompt.
func promptDef(name string) *mcp.Prompt {
	return &mcp.Prompt{Name: name, Description: "p " + name}
}

// resourceDef builds a cached resource.
func resourceDef(name, uri string) *mcp.Resource {
	return &mcp.Resource{Name: name, URI: uri, MIMEType: "text/plain"}
}

// templateDef builds a cached resource template.
func templateDef(name, template string) *mcp.ResourceTemplate {
	return &mcp.ResourceTemplate{Name: name, URITemplate: template}
}

// caps builds server input with the given slug and tools.
func caps(id, slug string, tools ...*mcp.Tool) ServerCaps {
	return ServerCaps{
		ServerID: id, Slug: slug, Enabled: true,
		Cached: &store.CachedLists{Tools: tools},
	}
}

// exposedNames returns the exposed tool names in order.
func exposedNames(view ProfileView) []string {
	// out holds the names in view order.
	out := make([]string, 0, len(view.Tools))
	for _, t := range view.Tools {
		out = append(out, t.Name)
	}
	return out
}

func TestBuildProfileViewRules(t *testing.T) {
	// github holds a server with two tools, one prompt, and one resource.
	github := caps("s1", "github", toolDef("search"), toolDef("create"))
	github.Cached.Prompts = []*mcp.Prompt{promptDef("review")}
	github.Cached.Resources = []*mcp.Resource{resourceDef("docs", "doc://readme")}
	github.Cached.Templates = []*mcp.ResourceTemplate{templateDef("item", "doc://item/{id}")}
	// pg holds a second server with one tool.
	pg := caps("s2", "pg", toolDef("query"))

	t.Run("all rule exposes all sorted", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// view holds the exposed set.
		view := BuildProfileView(profile, []ServerCaps{pg, github}, "__")
		// want holds the sorted exposed names.
		want := []string{"github__create", "github__search", "pg__query"}
		if got := exposedNames(view); stringsJoin(got) != stringsJoin(want) {
			t.Fatalf("tools = %v, want %v", got, want)
		}
		if len(view.Prompts) != 1 || view.Prompts[0].Name != "github__review" {
			t.Fatalf("prompts = %+v, want [github__review]", view.Prompts)
		}
		if len(view.Resources) != 1 || view.Resources[0].URI != "doc://readme" {
			t.Fatalf("resources = %+v, want [doc://readme]", view.Resources)
		}
		if len(view.Templates) != 1 || view.Templates[0].URITemplate != "doc://item/{id}" {
			t.Fatalf("templates = %+v, want [doc://item/{id}]", view.Templates)
		}
		if len(view.Skipped) != 0 {
			t.Fatalf("skipped = %+v, want none", view.Skipped)
		}
	})

	t.Run("server rule includes later tools", func(t *testing.T) {
		// profile holds a server rule for github only.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleServer, ServerID: "s1"}}}
		// view holds the first exposure.
		view := BuildProfileView(profile, []ServerCaps{github}, "__")
		if got := exposedNames(view); stringsJoin(got) != "github__create,github__search" {
			t.Fatalf("tools = %v, want both github tools", got)
		}
		// later holds the same server with a tool added upstream.
		later := caps("s1", "github", toolDef("search"), toolDef("create"), toolDef("close"))
		// next holds the exposure after the upstream adds a tool.
		next := BuildProfileView(profile, []ServerCaps{later}, "__")
		if got := exposedNames(next); stringsJoin(got) != "github__close,github__create,github__search" {
			t.Fatalf("tools = %v, want the new tool included", got)
		}
	})

	t.Run("tool rule excludes new tools but shows prompts", func(t *testing.T) {
		// profile holds a single tool rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleTool, ServerID: "s1", ToolName: "search"}}}
		// wider holds the server with a tool added upstream.
		wider := caps("s1", "github", toolDef("search"), toolDef("create"))
		wider.Cached.Prompts = []*mcp.Prompt{promptDef("review")}
		wider.Cached.Resources = []*mcp.Resource{resourceDef("docs", "doc://readme")}
		// view holds the exposure.
		view := BuildProfileView(profile, []ServerCaps{wider}, "__")
		if got := exposedNames(view); stringsJoin(got) != "github__search" {
			t.Fatalf("tools = %v, want only github__search", got)
		}
		if len(view.Prompts) != 1 || view.Prompts[0].Name != "github__review" {
			t.Fatalf("prompts = %+v, want [github__review]", view.Prompts)
		}
		if len(view.Resources) != 1 || view.Resources[0].URI != "doc://readme" {
			t.Fatalf("resources = %+v, want [doc://readme]", view.Resources)
		}
	})

	t.Run("tool rule named star does not expose every tool", func(t *testing.T) {
		// profile holds a tool rule whose upstream tool name is a literal star.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleTool, ServerID: "s1", ToolName: "*"}}}
		// view holds the exposure for a server without a tool named star.
		view := BuildProfileView(profile, []ServerCaps{caps("s1", "github", toolDef("a"), toolDef("b"))}, "__")
		if got := exposedNames(view); len(got) != 0 {
			t.Fatalf("tools = %v, want none", got)
		}
	})

	t.Run("disabled server excluded", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// off holds a disabled server.
		off := caps("s1", "github", toolDef("search"))
		off.Enabled = false
		// view holds the exposure.
		view := BuildProfileView(profile, []ServerCaps{off}, "__")
		if len(view.Tools) != 0 {
			t.Fatalf("tools = %+v, want none", view.Tools)
		}
	})

	t.Run("disabled tool excluded", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// srv holds a server with one disabled tool.
		srv := caps("s1", "github", toolDef("search"), toolDef("create"))
		srv.ToolsEnabled = map[string]bool{"create": false}
		// view holds the exposure.
		view := BuildProfileView(profile, []ServerCaps{srv}, "__")
		if got := exposedNames(view); stringsJoin(got) != "github__search" {
			t.Fatalf("tools = %v, want only github__search", got)
		}
	})

	t.Run("server without cache contributes nothing", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// view holds the exposure for a cacheless server.
		view := BuildProfileView(profile, []ServerCaps{{ServerID: "s1", Slug: "github", Enabled: true}}, "__")
		if len(view.Tools) != 0 || len(view.Prompts) != 0 || len(view.Resources) != 0 {
			t.Fatalf("view = %+v, want empty", view)
		}
	})

	t.Run("template conflict first slug wins", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// a holds the later slug, b the earlier slug, both listing one template.
		a := caps("sa", "zzz", toolDef("t"))
		a.Cached.Templates = []*mcp.ResourceTemplate{templateDef("t", "doc://item/{id}")}
		b := caps("sb", "aaa", toolDef("t"))
		b.Cached.Templates = []*mcp.ResourceTemplate{templateDef("t", "doc://item/{id}")}
		// view holds the routed exposure.
		view := BuildProfileView(profile, []ServerCaps{a, b}, "__")
		if len(view.Templates) != 1 || view.Templates[0].ServerID != "sb" {
			t.Fatalf("templates = %+v, want the aaa server to win", view.Templates)
		}
		if len(view.Conflicts) != 1 || view.Conflicts[0].URI != "doc://item/{id}" || view.Conflicts[0].WinnerServerID != "sb" ||
			stringsJoin(view.Conflicts[0].LoserServerIDs) != "sa" {
			t.Fatalf("conflicts = %+v, want doc://item/{id} won by sb", view.Conflicts)
		}
	})

	t.Run("uri conflict first slug wins", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// a holds the later slug, b the earlier slug, both listing one URI.
		a := caps("sa", "zzz", toolDef("t"))
		a.Cached.Resources = []*mcp.Resource{resourceDef("r", "doc://same")}
		b := caps("sb", "aaa", toolDef("t"))
		b.Cached.Resources = []*mcp.Resource{resourceDef("r", "doc://same")}
		// view holds the routed exposure.
		view := BuildProfileView(profile, []ServerCaps{a, b}, "__")
		if len(view.Resources) != 1 || view.Resources[0].ServerID != "sb" {
			t.Fatalf("resources = %+v, want the aaa server to win", view.Resources)
		}
		if len(view.Conflicts) != 1 || view.Conflicts[0].URI != "doc://same" || view.Conflicts[0].WinnerServerID != "sb" ||
			stringsJoin(view.Conflicts[0].LoserServerIDs) != "sa" {
			t.Fatalf("conflicts = %+v, want doc://same won by sb", view.Conflicts)
		}
	})

	t.Run("invalid definitions skipped with reasons", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// srv holds invalid tool, resource, and template definitions.
		srv := caps("s1", "github", toolDef("ok"), badTool("bad"))
		srv.Cached.Resources = []*mcp.Resource{resourceDef("r", "http://exa mple.com")}
		srv.Cached.Templates = []*mcp.ResourceTemplate{templateDef("t", "doc://{unclosed")}
		// view holds the exposure.
		view := BuildProfileView(profile, []ServerCaps{srv}, "__")
		if got := exposedNames(view); stringsJoin(got) != "github__ok" {
			t.Fatalf("tools = %v, want only github__ok", got)
		}
		// reasons maps skipped names to reason codes.
		reasons := map[string]string{}
		for _, s := range view.Skipped {
			reasons[s.Name] = s.Reason
		}
		if reasons["bad"] != ReasonBadInputSchema {
			t.Fatalf("bad tool reason = %q, want %q", reasons["bad"], ReasonBadInputSchema)
		}
		if reasons["r"] != ReasonBadURI {
			t.Fatalf("bad resource reason = %q, want %q", reasons["r"], ReasonBadURI)
		}
		if reasons["t"] != ReasonBadURITemplate {
			t.Fatalf("bad template reason = %q, want %q", reasons["t"], ReasonBadURITemplate)
		}
	})

	t.Run("template with invalid RFC 6570 syntax is skipped", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// srv holds one valid template and one with a space in the variable name.
		srv := caps("s1", "github", toolDef("ok"))
		srv.Cached.Templates = []*mcp.ResourceTemplate{templateDef("good", "file:///docs/{id}"), templateDef("bad", "file:///{bad name}")}
		// view holds the exposure.
		view := BuildProfileView(profile, []ServerCaps{srv}, "__")
		if len(view.Templates) != 1 || view.Templates[0].URITemplate != "file:///docs/{id}" {
			t.Fatalf("templates = %+v, want only file:///docs/{id}", view.Templates)
		}
		if len(view.Skipped) != 1 || view.Skipped[0].Name != "bad" || view.Skipped[0].Reason != ReasonBadURITemplate {
			t.Fatalf("skipped = %+v, want bad with %q", view.Skipped, ReasonBadURITemplate)
		}
	})

	t.Run("dash separator", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// view holds the exposure with the dash separator.
		view := BuildProfileView(profile, []ServerCaps{pg}, "-")
		if got := exposedNames(view); stringsJoin(got) != "pg-query" {
			t.Fatalf("tools = %v, want [pg-query]", got)
		}
	})

	t.Run("exposed name conflict first slug wins", func(t *testing.T) {
		// profile holds the all-servers rule.
		profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
		// later and earlier both expose fs-read-file under the dash separator.
		later := caps("s-later", "fs-read", toolDef("file"))
		later.Cached.Prompts = []*mcp.Prompt{promptDef("file")}
		earlier := caps("s-earlier", "fs", toolDef("read-file"))
		earlier.Cached.Prompts = []*mcp.Prompt{promptDef("read-file")}
		// Both input orders must give the same owner.
		for _, servers := range [][]ServerCaps{{later, earlier}, {earlier, later}} {
			view := BuildProfileView(profile, servers, "-")
			if len(view.Tools) != 1 || view.Tools[0].Name != "fs-read-file" || view.Tools[0].ServerID != "s-earlier" {
				t.Fatalf("tools = %+v, want one fs-read-file owned by s-earlier", view.Tools)
			}
			if len(view.Prompts) != 1 || view.Prompts[0].ServerID != "s-earlier" {
				t.Fatalf("prompts = %+v, want one owned by s-earlier", view.Prompts)
			}
			if len(view.Skipped) != 2 || view.Skipped[0].ServerID != "s-later" || view.Skipped[0].Reason != ReasonNameConflict ||
				view.Skipped[1].ServerID != "s-later" || view.Skipped[1].Reason != ReasonNameConflict {
				t.Fatalf("skipped = %+v, want the s-later tool and prompt with %q", view.Skipped, ReasonNameConflict)
			}
		}
	})

	t.Run("deny by default", func(t *testing.T) {
		// view holds the exposure with no rules.
		view := BuildProfileView(Profile{ID: "p"}, []ServerCaps{github, pg}, "__")
		if len(view.Tools) != 0 || len(view.Prompts) != 0 || len(view.Resources) != 0 {
			t.Fatalf("view = %+v, want empty", view)
		}
	})
}

// stringsJoin joins names for literal comparison.
func stringsJoin(names []string) string {
	// out accumulates the comma-joined names.
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ","
		}
		out += n
	}
	return out
}

// TestBuildProfileViewInstructions checks the instructions catalog: only
// servers with an exposed item, in slug order, with the separator prefix and
// a one-line description; upstream text capped at 1000 runes; an empty text
// for an empty view; and a new revision when only a description changes.
func TestBuildProfileViewInstructions(t *testing.T) {
	// zeta exposes one tool and sends upstream text longer than the cap in
	// two-byte runes, so a byte cut would differ from a rune cut.
	zeta := caps("s3", "zeta", toolDef("a"), toolDef("b"))
	zeta.DisplayName = "Zeta"
	zeta.Instructions = "  " + strings.Repeat("é", 1005) + "\n"
	// alpha exposes only a resource and has a multi-line description and no display name.
	alpha := ServerCaps{
		ServerID: "s1", Slug: "alpha", Enabled: true, Description: "Line one\n  line two",
		Cached: &store.CachedLists{Resources: []*mcp.Resource{resourceDef("r", "res://a")}},
	}
	// mid has tools but no rule.
	mid := caps("s2", "mid", toolDef("m"))
	mid.Instructions = "mid text"
	// off has a rule but is disabled.
	off := caps("s4", "off", toolDef("o"))
	off.Enabled = false
	off.Instructions = "off text"
	// profile includes alpha, one zeta tool, and the disabled server.
	profile := Profile{ID: "p", Rules: []ProfileRule{
		{Kind: RuleServer, ServerID: "s1"}, {Kind: RuleTool, ServerID: "s3", ToolName: "a"}, {Kind: RuleServer, ServerID: "s4"},
	}}
	// view holds the built view for the four servers.
	view := BuildProfileView(profile, []ServerCaps{zeta, off, mid, alpha}, "-")
	// lines holds the catalog lines of the instructions.
	var lines []string
	// line holds one instructions line.
	for _, line := range strings.Split(view.Instructions, "\n") {
		if strings.HasPrefix(line, "- ") {
			lines = append(lines, line)
		}
	}
	if want := []string{"- alpha- (alpha): Line one line two", "- zeta- (Zeta)"}; stringsJoin(lines) != stringsJoin(want) {
		t.Fatalf("catalog = %q, want %q", lines, want)
	}
	if !strings.Contains(view.Instructions, "\n"+strings.Repeat("é", 1000)+"…\n") {
		t.Fatalf("instructions lack the zeta text capped at 1000 runes: %q", view.Instructions)
	}
	if strings.Contains(view.Instructions, "mid text") || strings.Contains(view.Instructions, "off text") {
		t.Fatalf("instructions include an excluded server: %q", view.Instructions)
	}
	// empty holds the view of a profile without rules.
	if empty := BuildProfileView(Profile{ID: "none"}, []ServerCaps{zeta, alpha}, "-"); empty.Instructions != "" {
		t.Fatalf("empty view instructions = %q, want empty", empty.Instructions)
	}
	// redescribed holds alpha with only its description changed.
	redescribed := alpha
	redescribed.Description = "Other"
	if got := BuildProfileView(profile, []ServerCaps{zeta, off, mid, redescribed}, "-"); got.Revision == view.Revision {
		t.Fatalf("description change kept revision %q", got.Revision)
	}
}

func TestBuildProfileViewRevision(t *testing.T) {
	// github holds two tools and one prompt.
	github := caps("s1", "github", toolDef("b"), toolDef("a"))
	github.Cached.Prompts = []*mcp.Prompt{promptDef("p")}
	github.Cached.Resources = []*mcp.Resource{resourceDef("r", "doc://r")}
	// pg holds one tool.
	pg := caps("s2", "pg", toolDef("q"))
	// profile holds the all-servers rule.
	profile := Profile{ID: "p", Rules: []ProfileRule{{Kind: RuleAll}}}
	// base holds the revision for the canonical input order.
	base := BuildProfileView(profile, []ServerCaps{github, pg}, "__").Revision
	if base == "" {
		t.Fatalf("revision is empty")
	}
	// permutations holds input orders of the same exposed set.
	permutations := [][]ServerCaps{
		{pg, github},
		{github, pg},
		{{ServerID: "s2", Slug: "pg", Enabled: true, Cached: &store.CachedLists{Tools: []*mcp.Tool{toolDef("q")}}},
			{ServerID: "s1", Slug: "github", Enabled: true, Cached: &store.CachedLists{
				Tools:     []*mcp.Tool{toolDef("a"), toolDef("b")},
				Prompts:   []*mcp.Prompt{promptDef("p")},
				Resources: []*mcp.Resource{resourceDef("r", "doc://r")},
			}}},
	}
	for i, in := range permutations {
		if got := BuildProfileView(profile, in, "__").Revision; got != base {
			t.Fatalf("permutation %d revision = %q, want %q", i, got, base)
		}
	}
	// changed holds a server with one more tool.
	changed := caps("s1", "github", toolDef("b"), toolDef("a"), toolDef("c"))
	changed.Cached.Prompts = []*mcp.Prompt{promptDef("p")}
	changed.Cached.Resources = []*mcp.Resource{resourceDef("r", "doc://r")}
	if got := BuildProfileView(profile, []ServerCaps{changed, pg}, "__").Revision; got == base {
		t.Fatalf("changed set revision = %q, want a different revision", got)
	}
	// disabled holds the same set with one tool disabled.
	disabled := caps("s1", "github", toolDef("b"), toolDef("a"))
	disabled.Cached.Prompts = []*mcp.Prompt{promptDef("p")}
	disabled.Cached.Resources = []*mcp.Resource{resourceDef("r", "doc://r")}
	disabled.ToolsEnabled = map[string]bool{"a": false}
	if got := BuildProfileView(profile, []ServerCaps{disabled, pg}, "__").Revision; got == base {
		t.Fatalf("disabled tool revision = %q, want a different revision", got)
	}
	// redescribed holds the same set with one tool description changed.
	described := caps("s1", "github", toolDef("b"), toolDef("a"))
	described.Cached.Tools[1].Description = "changed description"
	described.Cached.Prompts = []*mcp.Prompt{promptDef("p")}
	described.Cached.Resources = []*mcp.Resource{resourceDef("r", "doc://r")}
	if got := BuildProfileView(profile, []ServerCaps{described, pg}, "__").Revision; got == base {
		t.Fatalf("changed description revision = %q, want a different revision", got)
	}
}

func TestAuthenticate(t *testing.T) {
	// ctx bounds the store calls.
	ctx := context.Background()
	t.Setenv("SIGNALBOX_MASTER_KEY", freshMasterKey(t))
	// st holds a store with the seeded default profile.
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// raw holds the token bytes; sum holds the SHA-256 digest.
	raw := "sb_test-token-value"
	sum := sha256.Sum256([]byte(raw))
	if err := st.CreateClient(ctx, store.CreateClientParams{
		ID: "c1", Name: "cursor", ProfileID: "default", Exposure: "deferred", PinnedTools: []string{"b", "a", "b"}, TokenHash: sum[:], TokenPrefix: "sb_t",
	}); err != nil {
		t.Fatalf("CreateClient() = %v", err)
	}
	// cache holds the reloaded token map.
	cache := NewCache(st)
	if err := cache.Reload(ctx); err != nil {
		t.Fatalf("Reload() = %v", err)
	}
	// clientID holds the authenticated client; profileID holds its profile.
	clientID, profileID, ok := cache.Authenticate(raw)
	if !ok || clientID != "c1" || profileID != "default" {
		t.Fatalf("Authenticate() = (%q, %q, %v), want (c1, default, true)", clientID, profileID, ok)
	}
	if _, _, ok := cache.Authenticate("sb_wrong"); ok {
		t.Fatalf("Authenticate(wrong) = true, want false")
	}
	if _, _, ok := cache.Authenticate(""); ok {
		t.Fatalf("Authenticate(empty) = true, want false")
	}
	// ClientRoute returns the profile, exposure, and pinned tools of token and tokenless clients.
	if profileID, exposure, pins, ok := cache.ClientRoute("anonymous"); !ok || profileID != "default" || exposure != "direct" || len(pins) != 0 {
		t.Fatalf("ClientRoute(anonymous) = (%q, %q, %v, %v), want (default, direct, [], true)", profileID, exposure, pins, ok)
	}
	if profileID, exposure, pins, ok := cache.ClientRoute("c1"); !ok || profileID != "default" || exposure != "deferred" || !slices.Equal(pins, []string{"a", "b"}) {
		t.Fatalf("ClientRoute(c1) = (%q, %q, %v, %v), want (default, deferred, [a b], true)", profileID, exposure, pins, ok)
	}
	if _, _, _, ok := cache.ClientRoute("missing"); ok {
		t.Fatalf("ClientRoute(missing) = true, want false")
	}
	// UsesPins matches clients of the same profile by exact pinned set.
	if !cache.UsesPins("default", []string{"b", "a"}) {
		t.Fatalf("UsesPins(default, [b a]) = false, want true")
	}
	if cache.UsesPins("default", []string{"a"}) {
		t.Fatalf("UsesPins(default, [a]) = true, want false")
	}
	if cache.UsesPins("other", []string{"a", "b"}) {
		t.Fatalf("UsesPins(other, [a b]) = true, want false")
	}
	if _, _, err := st.UpdateClientWithExposure(ctx, "c1", "cursor", "", "default", "direct"); err != nil {
		t.Fatalf("UpdateClientWithExposure() = %v", err)
	}
	if err := cache.Reload(ctx); err != nil {
		t.Fatalf("Reload() = %v", err)
	}
	if profileID, exposure, pins, ok := cache.ClientRoute("c1"); !ok || profileID != "default" || exposure != "direct" || !slices.Equal(pins, []string{"a", "b"}) {
		t.Fatalf("ClientRoute(c1) after reload = (%q, %q, %v, %v), want (default, direct, [a b], true)", profileID, exposure, pins, ok)
	}
	// A Direct client can still request its pinned presentation by URL.
	if !cache.UsesPins("default", []string{"a", "b"}) {
		t.Fatal("Direct client lost its pinned presentation for a Deferred URL")
	}
	// Another non-direct client on another profile matches only its own profile.
	if err := st.CreateProfile(ctx, "other", "Other"); err != nil {
		t.Fatalf("CreateProfile() = %v", err)
	}
	if err := st.CreateClient(ctx, store.CreateClientParams{
		ID: "c2", Name: "laptop", ProfileID: "other", PinnedTools: []string{"x"},
	}); err != nil {
		t.Fatalf("CreateClient(c2) = %v", err)
	}
	if err := cache.Reload(ctx); err != nil {
		t.Fatalf("Reload() = %v", err)
	}
	if !cache.UsesPins("other", []string{"x"}) || cache.UsesPins("default", []string{"x"}) {
		t.Fatalf("UsesPins on profiles = wrong profile matched")
	}
	// want holds the known SHA-256 hex of "abc".
	want := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := HashToken("abc"); got != want {
		t.Fatalf("HashToken(abc) = %q, want %q", got, want)
	}
}

// freshMasterKey returns a base64 32-byte zero key for store tests.
func freshMasterKey(t *testing.T) string {
	t.Helper()
	return base64.StdEncoding.EncodeToString(make([]byte, 32))
}

// TestValidURITemplate_Port checks that a template with a port placeholder
// is valid RFC 6570, and that a malformed one stays invalid.
func TestValidURITemplate_Port(t *testing.T) {
	for template, want := range map[string]bool{
		"https://example.com:{port}/items/{id}": true,
		"{scheme}://example.com/{id}":           true,
		"doc://item/{id}":                       true,
		"https://example.com:{port/items":       false,
		"https://example.com:{}/items":          false,
	} {
		if got := validURITemplate(template); got != want {
			t.Errorf("validURITemplate(%q) = %v, want %v", template, got, want)
		}
	}
}
