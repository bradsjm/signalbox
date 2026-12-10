// Contract: BuildProfileView applies tool aliases, description overrides, and
// presets: the exposed name uses the alias or preset name, append and replace
// change a copy of the description, a preset becomes its own tool whose input
// schema lacks the fixed properties and their required entries, tool rules
// match by upstream name, alias, or preset name, a server rule includes the
// presets, and a name collision skips the later item.
// Defect: a description override that edits the cached tool leaks into every
// other view; a preset schema that keeps a fixed property lets the model
// fill it; a rule by alias that matches nothing hides the tool from a
// profile; a preset that shadows a real tool name routes the call wrongly.
// No stronger existing test covers this: the rules test uses tools without
// overrides or presets.
package policy

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// searchTool builds a cached tool with two properties, one required.
func searchTool() *mcp.Tool {
	return &mcp.Tool{
		Name: "search", Description: "Searches.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"q": map[string]any{"type": "string"}, "repo": map[string]any{"type": "string"}},
			"required":   []any{"q", "repo"},
		},
	}
}

func TestBuildProfileViewOverrides(t *testing.T) {
	// base holds a server whose search tool has an alias and an appended description.
	base := func() ServerCaps {
		srv := caps("s1", "gh", searchTool(), toolDef("create"))
		srv.ToolOverrides = map[string]ToolOverride{"search": {Alias: "find", Description: "More.", DescriptionMode: DescriptionAppend}}
		srv.Presets = []Preset{{ID: "p1", ToolName: "search", Name: "in_repo", Description: "Searches one repo.", Arguments: map[string]json.RawMessage{"repo": json.RawMessage(`"signalbox"`)}}}
		return srv
	}
	// all includes every tool of every server.
	all := Profile{Rules: []ProfileRule{{Kind: RuleAll}}}
	view := BuildProfileView(all, []ServerCaps{base()}, "__")
	if want := []string{"gh__create", "gh__find", "gh__in_repo"}; !reflect.DeepEqual(exposedNames(view), want) {
		t.Fatalf("names = %v, want %v", exposedNames(view), want)
	}
	// byName maps exposed names to tools.
	byName := map[string]ExposedTool{}
	for _, tool := range view.Tools {
		byName[tool.Name] = tool
	}
	if got := byName["gh__find"].Tool.Description; got != "Searches.\n\nMore." {
		t.Fatalf("appended description = %q", got)
	}
	if got := byName["gh__find"].UpstreamName; got != "search" {
		t.Fatalf("alias upstream name = %q, want search", got)
	}
	preset := byName["gh__in_repo"]
	if preset.UpstreamName != "search" || preset.Tool.Description != "Searches one repo." || !reflect.DeepEqual(preset.Preset, map[string]json.RawMessage{"repo": json.RawMessage(`"signalbox"`)}) {
		t.Fatalf("preset tool = %+v", preset)
	}
	// schema holds the preset input schema.
	schema := preset.Tool.InputSchema.(map[string]any)
	if want := map[string]any{"q": map[string]any{"type": "string"}}; !reflect.DeepEqual(schema["properties"], want) {
		t.Fatalf("preset properties = %v, want only q", schema["properties"])
	}
	if want := []any{"q"}; !reflect.DeepEqual(schema["required"], want) {
		t.Fatalf("preset required = %v, want [q]", schema["required"])
	}
	// The cached tool stays unchanged by the copies.
	cached := searchTool()
	srv := base()
	BuildProfileView(all, []ServerCaps{srv}, "__")
	if srv.Cached.Tools[0].Description != cached.Description || len(srv.Cached.Tools[0].InputSchema.(map[string]any)["properties"].(map[string]any)) != 2 {
		t.Fatalf("cached tool changed: %+v", srv.Cached.Tools[0])
	}

	// replace swaps the description; a preset without a description keeps the base one.
	rep := base()
	rep.ToolOverrides["search"] = ToolOverride{Alias: "find", Description: "Only this.", DescriptionMode: DescriptionReplace}
	rep.Presets[0].Description = ""
	repView := BuildProfileView(all, []ServerCaps{rep}, "__")
	for _, tool := range repView.Tools {
		switch tool.Name {
		case "gh__find":
			if tool.Tool.Description != "Only this." {
				t.Fatalf("replaced description = %q", tool.Tool.Description)
			}
		case "gh__in_repo":
			if tool.Tool.Description != "Searches." {
				t.Fatalf("preset keeps base description, got %q", tool.Tool.Description)
			}
		}
	}

	// cases holds the rules with the exact exposed names each yields.
	cases := []struct {
		name  string
		rules []ProfileRule
		want  []string
	}{
		{"tool rule by upstream name", []ProfileRule{{Kind: RuleTool, ServerID: "s1", ToolName: "search"}}, []string{"gh__find"}},
		{"tool rule by alias", []ProfileRule{{Kind: RuleTool, ServerID: "s1", ToolName: "find"}}, []string{"gh__find"}},
		{"tool rule by preset name", []ProfileRule{{Kind: RuleTool, ServerID: "s1", ToolName: "in_repo"}}, []string{"gh__in_repo"}},
		{"server rule includes presets", []ProfileRule{{Kind: RuleServer, ServerID: "s1"}}, []string{"gh__create", "gh__find", "gh__in_repo"}},
		{"unrelated tool rule", []ProfileRule{{Kind: RuleTool, ServerID: "s1", ToolName: "create"}}, []string{"gh__create"}},
	}
	// c holds one rule case.
	for _, c := range cases {
		got := exposedNames(BuildProfileView(Profile{Rules: c.rules}, []ServerCaps{base()}, "__"))
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, got, c.want)
		}
	}

	// A disabled base tool removes the tool and its presets; the alias keeps no ghost.
	off := base()
	off.ToolsEnabled = map[string]bool{"search": false}
	if got := exposedNames(BuildProfileView(all, []ServerCaps{off}, "__")); !reflect.DeepEqual(got, []string{"gh__create"}) {
		t.Fatalf("with search disabled = %v, want [gh__create]", got)
	}
	// A preset of a tool that left the cache is not exposed.
	gone := base()
	gone.Presets[0].ToolName = "missing"
	if got := exposedNames(BuildProfileView(all, []ServerCaps{gone}, "__")); !reflect.DeepEqual(got, []string{"gh__create", "gh__find"}) {
		t.Fatalf("with a preset of a missing tool = %v", got)
	}
}

func TestBuildProfileViewOverrideConflicts(t *testing.T) {
	// srv holds an alias that equals another tool and a preset that equals a tool.
	srv := caps("s1", "gh", searchTool(), toolDef("create"))
	srv.ToolOverrides = map[string]ToolOverride{"search": {Alias: "create"}}
	srv.Presets = []Preset{{ID: "p1", ToolName: "search", Name: "create", Arguments: map[string]json.RawMessage{}}}
	view := BuildProfileView(Profile{Rules: []ProfileRule{{Kind: RuleAll}}}, []ServerCaps{srv}, "__")
	// The first item in cache order keeps the name; both later items are skipped.
	if want := []string{"gh__create"}; !reflect.DeepEqual(exposedNames(view), want) {
		t.Fatalf("names = %v, want %v", exposedNames(view), want)
	}
	if view.Tools[0].UpstreamName != "search" {
		t.Fatalf("winner upstream = %q, want search (first in cache order)", view.Tools[0].UpstreamName)
	}
	if len(view.Skipped) != 2 || view.Skipped[0].Reason != ReasonNameConflict || view.Skipped[1].Reason != ReasonNameConflict {
		t.Fatalf("skipped = %+v, want two name conflicts", view.Skipped)
	}
}

func TestBuildProfileViewRevisionTracksOverrides(t *testing.T) {
	// revision builds the revision for one override set.
	revision := func(mutate func(*ServerCaps)) string {
		srv := caps("s1", "gh", searchTool())
		mutate(&srv)
		return BuildProfileView(Profile{Rules: []ProfileRule{{Kind: RuleAll}}}, []ServerCaps{srv}, "__").Revision
	}
	plain := revision(func(*ServerCaps) {})
	// seen holds every revision to prove that each change differs from the others.
	seen := map[string]string{"plain": plain}
	for name, mutate := range map[string]func(*ServerCaps){
		"alias": func(s *ServerCaps) { s.ToolOverrides = map[string]ToolOverride{"search": {Alias: "find"}} },
		"description": func(s *ServerCaps) {
			s.ToolOverrides = map[string]ToolOverride{"search": {Description: "x", DescriptionMode: DescriptionAppend}}
		},
		"preset one": func(s *ServerCaps) {
			s.Presets = []Preset{{Name: "a", ToolName: "search", Arguments: map[string]json.RawMessage{"repo": json.RawMessage(`"one"`)}}}
		},
		"preset two": func(s *ServerCaps) {
			s.Presets = []Preset{{Name: "a", ToolName: "search", Arguments: map[string]json.RawMessage{"repo": json.RawMessage(`"two"`)}}}
		},
	} {
		got := revision(mutate)
		for other, rev := range seen {
			if rev == got {
				t.Errorf("revision of %s equals revision of %s", name, other)
			}
		}
		seen[name] = got
	}
}
