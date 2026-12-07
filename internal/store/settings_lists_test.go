// Contract: UpdateSettings writes all keys in one transaction and returns the
// values it replaced; UnmarshalLists never returns nil list entries.
// Defect: a partial settings write leaves a half-applied PATCH, a previous
// value read outside the transaction drives the wrong transition, and a nil
// capability entry panics the admin API and the gateway.
// No stronger test covers this: the API tests only patch settings that all
// succeed, and no test stores null list entries.
package store

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

// TestUpdateSettingsAtomic forces the second write to fail and asserts that
// the first write rolls back, then checks the returned previous values.
func TestUpdateSettingsAtomic(t *testing.T) {
	st, ctx := openTestStore(t)
	if err := st.SetSetting(ctx, "a_key", "old"); err != nil {
		t.Fatalf("SetSetting() = %v", err)
	}
	// A trigger makes any write of z_bad fail, after a_key sorted first was written.
	if _, err := st.writeDB.ExecContext(ctx, `CREATE TRIGGER z_bad_fails BEFORE INSERT ON settings WHEN NEW.key = 'z_bad' BEGIN SELECT RAISE(ABORT, 'forced'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if _, err := st.UpdateSettings(ctx, map[string]string{"a_key": "new", "z_bad": "x"}); err == nil {
		t.Fatal("UpdateSettings() = nil, want the forced failure")
	}
	if got, err := st.GetSetting(ctx, "a_key"); err != nil || got != "old" {
		t.Fatalf("a_key = %q, %v after a failed update, want old (rolled back)", got, err)
	}
	if _, err := st.GetSetting(ctx, "z_bad"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("z_bad = %v, want ErrNoRows", err)
	}
	// A successful write returns the replaced value and omits absent keys.
	previous, err := st.UpdateSettings(ctx, map[string]string{"a_key": "new", "b_key": "fresh"})
	if err != nil {
		t.Fatalf("UpdateSettings() = %v", err)
	}
	if want := map[string]string{"a_key": "old"}; !reflect.DeepEqual(previous, want) {
		t.Fatalf("previous = %v, want %v", previous, want)
	}
	if got, _ := st.GetSetting(ctx, "b_key"); got != "fresh" {
		t.Fatalf("b_key = %q, want fresh", got)
	}
}

// TestUnmarshalListsDropsNilEntries decodes lists with null entries and
// asserts that only the real entries remain, including prompt arguments.
func TestUnmarshalListsDropsNilEntries(t *testing.T) {
	lists, err := UnmarshalLists(
		`[null,{"name":"t1"},null]`,
		`[null,{"name":"p1","arguments":[null,{"name":"arg1"},null]}]`,
		`[null,{"uri":"file:///r"}]`,
		`[{"uriTemplate":"file:///{x}"},null]`,
	)
	if err != nil {
		t.Fatalf("UnmarshalLists() = %v", err)
	}
	if len(lists.Tools) != 1 || lists.Tools[0].Name != "t1" {
		t.Fatalf("Tools = %v, want only t1", lists.Tools)
	}
	if len(lists.Prompts) != 1 || lists.Prompts[0].Name != "p1" {
		t.Fatalf("Prompts = %v, want only p1", lists.Prompts)
	}
	if args := lists.Prompts[0].Arguments; len(args) != 1 || args[0].Name != "arg1" {
		t.Fatalf("Arguments = %v, want only arg1", args)
	}
	if len(lists.Resources) != 1 || lists.Resources[0].URI != "file:///r" {
		t.Fatalf("Resources = %v, want only file:///r", lists.Resources)
	}
	if len(lists.Templates) != 1 || lists.Templates[0].URITemplate != "file:///{x}" {
		t.Fatalf("Templates = %v, want only the one template", lists.Templates)
	}
}
