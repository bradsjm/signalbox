// Contract: clients store pinned tool names as a canonical sorted unique JSON
// array defaulting to [], updates preserve them when omitted and clear them
// when explicitly empty, and imports apply the same presence rules.
// Defect: unordered or duplicate names produce unstable stored values, and a
// nil slice that clears or a non-nil empty slice that preserves loses user pins.
// No stronger test covers this: client_update_test.go covers only profile and
// exposure fields, and import_store_test.go never inspects pinned tools.
package store

import (
	"database/sql"
	"errors"
	"testing"
)

func TestClientPinnedToolsCanonicalAndUpdates(t *testing.T) {
	st, ctx := openTestStore(t)
	// Existing rows migrate to an empty pinned array.
	anon, err := st.GetClient(ctx, "anonymous")
	if err != nil || anon.PinnedTools != `[]` {
		t.Fatalf("anonymous pinned_tools = %q, %v; want []", anon.PinnedTools, err)
	}
	// Unsorted duplicates store as a sorted unique JSON array.
	if err := st.CreateClient(ctx, CreateClientParams{
		ID: "c1", Name: "pinned", ProfileID: "default", PinnedTools: []string{"b", "a", "b"},
	}); err != nil {
		t.Fatalf("CreateClient() = %v", err)
	}
	row, err := st.GetClient(ctx, "c1")
	if err != nil || row.PinnedTools != `["a","b"]` {
		t.Fatalf("created pinned_tools = %q, %v; want [\"a\",\"b\"]", row.PinnedTools, err)
	}
	// Omitted pinned tools default to an empty array.
	if err := st.CreateClient(ctx, CreateClientParams{ID: "c2", Name: "plain", ProfileID: "default"}); err != nil {
		t.Fatalf("CreateClient(plain) = %v", err)
	}
	row, err = st.GetClient(ctx, "c2")
	if err != nil || row.PinnedTools != `[]` {
		t.Fatalf("default pinned_tools = %q, %v; want []", row.PinnedTools, err)
	}
	// Rename through UpdateClient preserves the stored pins.
	if _, err := st.UpdateClient(ctx, "c1", "renamed", "", "default"); err != nil {
		t.Fatalf("UpdateClient() = %v", err)
	}
	row, err = st.GetClient(ctx, "c1")
	if err != nil || row.PinnedTools != `["a","b"]` {
		t.Fatalf("pinned_tools after rename = %q, %v; want [\"a\",\"b\"]", row.PinnedTools, err)
	}
	// A nil pinned slice on an update keeps the stored set and returns the old canonical pins.
	previousProfile, previousExposure, previousPins, err := st.UpdateClientWithExposureAndPins(ctx, "c1", "renamed", "", "default", "deferred", nil)
	if err != nil || previousProfile != "default" || previousExposure != "auto" || len(previousPins) != 2 || previousPins[0] != "a" || previousPins[1] != "b" {
		t.Fatalf("UpdateClientWithExposureAndPins(nil) = (%q, %q, %v, %v); want (default, auto, [a b], nil)", previousProfile, previousExposure, previousPins, err)
	}
	row, err = st.GetClient(ctx, "c1")
	if err != nil || row.PinnedTools != `["a","b"]` {
		t.Fatalf("pinned_tools after nil update = %q, %v; want [\"a\",\"b\"]", row.PinnedTools, err)
	}
	// A non-nil empty slice clears the stored pins.
	_, _, previousPins, err = st.UpdateClientWithExposureAndPins(ctx, "c1", "renamed", "", "default", "", []string{})
	if err != nil || len(previousPins) != 2 || previousPins[0] != "a" || previousPins[1] != "b" {
		t.Fatalf("UpdateClientWithExposureAndPins(empty) previousPins = %v, %v; want [a b]", previousPins, err)
	}
	row, err = st.GetClient(ctx, "c1")
	if err != nil || row.PinnedTools != `[]` {
		t.Fatalf("pinned_tools after clear = %q, %v; want []", row.PinnedTools, err)
	}
	// A new non-empty slice is stored canonically.
	if _, _, _, err := st.UpdateClientWithExposureAndPins(ctx, "c1", "renamed", "", "default", "", []string{"z", "a", "z"}); err != nil {
		t.Fatalf("UpdateClientWithExposureAndPins(set) = %v", err)
	}
	row, err = st.GetClient(ctx, "c1")
	if err != nil || row.PinnedTools != `["a","z"]` {
		t.Fatalf("pinned_tools after set = %q, %v; want [\"a\",\"z\"]", row.PinnedTools, err)
	}
	if _, _, _, err := st.UpdateClientWithExposureAndPins(ctx, "missing", "x", "", "default", "", nil); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("UpdateClientWithExposureAndPins(missing) = %v, want sql.ErrNoRows", err)
	}
}

func TestImportClientPinnedToolsPresence(t *testing.T) {
	st, ctx := openTestStore(t)
	update := func(plan ImportPlan) {
		t.Helper()
		if err := st.ApplyImport(ctx, plan); err != nil {
			t.Fatalf("ApplyImport() = %v", err)
		}
	}
	// A created client stores canonical pins.
	update(ImportPlan{Clients: []ImportClient{{ID: "imp1", Create: true, Name: "imp", ProfileID: "default", PinnedTools: []string{"b", "a", "a"}}}})
	row, err := st.GetClient(ctx, "imp1")
	if err != nil || row.PinnedTools != `["a","b"]` {
		t.Fatalf("imported pinned_tools = %q, %v; want [\"a\",\"b\"]", row.PinnedTools, err)
	}
	// A created client without pins defaults to an empty array.
	update(ImportPlan{Clients: []ImportClient{{ID: "imp2", Create: true, Name: "plain", ProfileID: "default"}}})
	row, err = st.GetClient(ctx, "imp2")
	if err != nil || row.PinnedTools != `[]` {
		t.Fatalf("imported default pinned_tools = %q, %v; want []", row.PinnedTools, err)
	}
	// An omitted pinned slice on update preserves the stored pins.
	update(ImportPlan{Clients: []ImportClient{{ID: "imp1", Name: "imp", Description: "changed", ProfileID: "default"}}})
	row, err = st.GetClient(ctx, "imp1")
	if err != nil || row.PinnedTools != `["a","b"]` {
		t.Fatalf("pinned_tools after omitted import update = %q, %v; want [\"a\",\"b\"]", row.PinnedTools, err)
	}
	// A non-nil empty slice on import update clears the stored pins.
	update(ImportPlan{Clients: []ImportClient{{ID: "imp1", Name: "imp", Description: "changed", ProfileID: "default", PinnedTools: []string{}}}})
	row, err = st.GetClient(ctx, "imp1")
	if err != nil || row.PinnedTools != `[]` {
		t.Fatalf("pinned_tools after import clear = %q, %v; want []", row.PinnedTools, err)
	}
	// An import update with names stores them canonically.
	update(ImportPlan{Clients: []ImportClient{{ID: "imp2", Name: "plain", ProfileID: "default", PinnedTools: []string{"y", "x", "y"}}}})
	row, err = st.GetClient(ctx, "imp2")
	if err != nil || row.PinnedTools != `["x","y"]` {
		t.Fatalf("pinned_tools after import set = %q, %v; want [\"x\",\"y\"]", row.PinnedTools, err)
	}
}
