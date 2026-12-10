// Contract: the Signalbox tools level of a profile defaults to off for
// profiles that existed before migration 00010, accepts only off, read,
// operate, and manage, and round-trips through SaveProfile; a client created
// without a token stores a NULL token hash and an empty prefix.
// Defect: a default other than off gives existing profiles gateway tools
// without an admin decision; a missing CHECK stores a level that no code
// handles; an empty blob instead of NULL makes the "No token" state of the UI
// and the token cache disagree with the row.
// No stronger test covers this: the API tests see the level only through the
// handlers, which never write an invalid value or read the raw token column.
package store

import (
	"testing"
)

func TestProfileSignalboxToolsLevel(t *testing.T) {
	st, ctx := openTestStore(t)
	// def holds the built-in profile, created by migration 00001 before 00010 added the column.
	def, err := st.GetProfile(ctx, "default")
	if err != nil || def.SignalboxTools != "off" {
		t.Fatalf("GetProfile(default) = %q, %v; want off", def.SignalboxTools, err)
	}
	if err := st.SaveProfile(ctx, "p1", "P1", "", "manage", true, nil); err != nil {
		t.Fatalf("SaveProfile(manage) = %v", err)
	}
	if got, _ := st.GetProfile(ctx, "p1"); got.SignalboxTools != "manage" {
		t.Fatalf("level after create = %q, want manage", got.SignalboxTools)
	}
	if err := st.SaveProfile(ctx, "p1", "P1", "", "read", false, nil); err != nil {
		t.Fatalf("SaveProfile(read) = %v", err)
	}
	if got, _ := st.GetProfile(ctx, "p1"); got.SignalboxTools != "read" {
		t.Fatalf("level after update = %q, want read", got.SignalboxTools)
	}
	// level holds one value outside the CHECK set.
	for _, level := range []string{"admin", "", "Read"} {
		if err := st.SaveProfile(ctx, "p1", "P1", "", level, false, nil); err == nil {
			t.Fatalf("SaveProfile(%q) = nil, want a CHECK error", level)
		}
	}
	if got, _ := st.GetProfile(ctx, "p1"); got.SignalboxTools != "read" {
		t.Fatalf("level after rejected writes = %q, want read", got.SignalboxTools)
	}
}

func TestCreateClientWithoutToken(t *testing.T) {
	st, ctx := openTestStore(t)
	if err := st.CreateClientWithoutToken(ctx, "c1", "ci-agent", "CI", "default"); err != nil {
		t.Fatalf("CreateClientWithoutToken() = %v", err)
	}
	// isNull reports a NULL token hash; prefix holds the stored prefix.
	var isNull bool
	var prefix string
	if err := st.writeDB.QueryRowContext(ctx,
		`SELECT token_hash IS NULL, token_prefix FROM clients WHERE id = 'c1'`).Scan(&isNull, &prefix); err != nil {
		t.Fatalf("select client = %v", err)
	}
	if !isNull || prefix != "" {
		t.Fatalf("token_hash IS NULL = %v, prefix = %q; want true and empty", isNull, prefix)
	}
	if row, err := st.GetClient(ctx, "c1"); err != nil || row.Name != "ci-agent" || row.ProfileID != "default" {
		t.Fatalf("GetClient() = %+v, %v", row, err)
	}
}
