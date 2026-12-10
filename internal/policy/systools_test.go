// Contract: the Signalbox tools level of a profile, and only the level,
// selects the exposed Signalbox tool names (0, 7, 8, or 12); the revision
// changes with the level; the instructions catalog lists the Signalbox tools
// first; and an upstream server with the slug signalbox loses each tool whose
// exposed name a Signalbox tool takes.
// Defect: an all-servers rule that adds Signalbox tools gives every Default
// client gateway control; a revision that ignores the level leaves profile
// servers without the new tools; an upstream tool that keeps a reserved name
// routes a Signalbox call to an untrusted server.
// No stronger test covers this: the other policy tests use no level.
package policy

import (
	"reflect"
	"strings"
	"testing"
)

func TestSystemToolsPerLevel(t *testing.T) {
	// readNames holds the exposed read tools with separator "__", sorted.
	readNames := []string{
		"signalbox__list_activity", "signalbox__list_clients", "signalbox__list_profiles",
		"signalbox__list_servers", "signalbox__read_server_logs", "signalbox__search_calls", "signalbox__status",
	}
	// operateNames adds control_server in sort order.
	operateNames := []string{
		"signalbox__control_server", "signalbox__list_activity", "signalbox__list_clients", "signalbox__list_profiles",
		"signalbox__list_servers", "signalbox__read_server_logs", "signalbox__search_calls", "signalbox__status",
	}
	// manageNames adds the four manage tools in sort order.
	manageNames := []string{
		"signalbox__control_server", "signalbox__delete", "signalbox__list_activity", "signalbox__list_clients",
		"signalbox__list_profiles", "signalbox__list_servers", "signalbox__read_server_logs", "signalbox__save_client",
		"signalbox__save_profile", "signalbox__save_server", "signalbox__search_calls", "signalbox__status",
	}
	// all holds the all-servers rule, which must not add Signalbox tools.
	all := []ProfileRule{{Kind: RuleAll}}
	// srv holds one upstream server that the all-servers rule includes.
	srv := caps("s1", "github", toolDef("search"))
	// c holds one level with its expected names and catalog presence.
	for _, c := range []struct {
		level string
		want  []string
	}{
		{"", nil}, {"off", nil}, {"bogus", nil},
		{"read", readNames}, {"operate", operateNames}, {"manage", manageNames},
	} {
		// view holds the view of the level with the all-servers rule.
		view := BuildProfileView(Profile{ID: "p", Rules: all, SignalboxTools: c.level}, []ServerCaps{srv}, "__")
		if !reflect.DeepEqual(view.SystemTools, c.want) {
			t.Fatalf("level %q SystemTools = %q, want %q", c.level, view.SystemTools, c.want)
		}
		if got := exposedNames(view); !reflect.DeepEqual(got, []string{"github__search"}) {
			t.Fatalf("level %q Tools = %q, want only github__search", c.level, got)
		}
		// catalog holds the catalog lines of the instructions.
		var catalog []string
		// line holds one instructions line.
		for _, line := range strings.Split(view.Instructions, "\n") {
			if strings.HasPrefix(line, "- ") {
				catalog = append(catalog, line)
			}
		}
		// hasSystem reports a Signalbox catalog line in first position.
		hasSystem := len(catalog) == 2 && strings.HasPrefix(catalog[0], "- signalbox__ (Signalbox): ") &&
			strings.HasPrefix(catalog[1], "- github__ ")
		if hasSystem != (c.want != nil) {
			t.Fatalf("level %q catalog = %q", c.level, catalog)
		}
	}
	// sep holds the view of read with another separator.
	if sep := BuildProfileView(Profile{ID: "p", SignalboxTools: "read"}, nil, "-"); sep.SystemTools[6] != "signalbox-status" ||
		!strings.HasPrefix(sep.Instructions, "Signalbox gateway") {
		t.Fatalf("separator - SystemTools = %q, instructions %q", sep.SystemTools, sep.Instructions)
	}
}

func TestSystemLevelChangesRevisionAndCatalog(t *testing.T) {
	// srv holds one upstream server that the rules include.
	srv := caps("s1", "github", toolDef("search"))
	// rules holds the unchanged rule set.
	rules := []ProfileRule{{Kind: RuleServer, ServerID: "s1"}}
	// seen maps each revision and catalog line to the level that produced it.
	seenRevision, seenLine := map[string]string{}, map[string]string{}
	// level holds one level of the change sequence.
	for _, level := range []string{"off", "read", "operate", "manage"} {
		// view holds the view of the level.
		view := BuildProfileView(Profile{ID: "p", Rules: rules, SignalboxTools: level}, []ServerCaps{srv}, "__")
		if prev, dup := seenRevision[view.Revision]; dup {
			t.Fatalf("levels %q and %q share revision %q", prev, level, view.Revision)
		}
		seenRevision[view.Revision] = level
		// first holds the first catalog line.
		first, _, _ := strings.Cut(strings.SplitN(view.Instructions, "Servers:\n", 2)[1], "\n")
		if prev, dup := seenLine[first]; dup {
			t.Fatalf("levels %q and %q share the first catalog line %q", prev, level, first)
		}
		seenLine[first] = level
	}
}

func TestSystemToolsReserveNamesFromSignalboxSlug(t *testing.T) {
	// impostor holds an upstream server with the reserved slug and a tool
	// that collides with a read tool and one that does not.
	impostor := caps("s9", "signalbox", toolDef("status"), toolDef("weather"))
	// rules include the impostor server.
	rules := []ProfileRule{{Kind: RuleServer, ServerID: "s9"}}
	// read holds the view with the read level.
	read := BuildProfileView(Profile{ID: "p", Rules: rules, SignalboxTools: "read"}, []ServerCaps{impostor}, "__")
	if got := exposedNames(read); !reflect.DeepEqual(got, []string{"signalbox__weather"}) {
		t.Fatalf("read Tools = %q, want only signalbox__weather", got)
	}
	if want := []SkippedItem{{ServerID: "s9", Name: "status", Reason: ReasonNameConflict}}; !reflect.DeepEqual(read.Skipped, want) {
		t.Fatalf("read Skipped = %+v, want %+v", read.Skipped, want)
	}
	// off holds the view without Signalbox tools: the upstream tool keeps its name.
	off := BuildProfileView(Profile{ID: "p", Rules: rules}, []ServerCaps{impostor}, "__")
	if got := exposedNames(off); !reflect.DeepEqual(got, []string{"signalbox__status", "signalbox__weather"}) || len(off.Skipped) != 0 {
		t.Fatalf("off Tools = %q, Skipped = %+v", got, off.Skipped)
	}
}
