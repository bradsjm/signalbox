// Contract: CreateServer stores the server and its server rules in the listed
// profiles in one transaction: a failed rule insert leaves no server row, a
// repeated profile gets one rule, and a profile with an all-servers rule gets
// no extra rule.
// Defect: a server committed before its profile rules stays in the store
// without rules and without a supervisor when the rule step fails or the
// request is cancelled, and a retry then fails with "slug already in use".
// No stronger test covers this: the API tests create servers only with valid
// profiles and check the response, not partial writes.
package store

import (
	"testing"
)

func TestCreateServerWithProfileRules(t *testing.T) {
	st, ctx := openTestStore(t)
	if err := st.CreateProfile(ctx, "team", "Team"); err != nil {
		t.Fatalf("CreateProfile(team) = %v", err)
	}
	if err := st.CreateProfile(ctx, "wide", "Wide"); err != nil {
		t.Fatalf("CreateProfile(wide) = %v", err)
	}
	if err := st.ReplaceProfileRules(ctx, "wide", []ProfileRuleInput{{Kind: "all"}}); err != nil {
		t.Fatalf("ReplaceProfileRules(wide) = %v", err)
	}
	// params builds one server with the given profiles.
	params := func(id, slug string, profiles ...string) CreateServerParams {
		return CreateServerParams{
			ID: id, Slug: slug, DisplayName: slug, Kind: "remote-http",
			Enabled: true, Spec: `{}`, CallTimeoutMs: 120000, ProfileIDs: profiles,
		}
	}

	t.Run("a missing profile stores nothing", func(t *testing.T) {
		if err := st.CreateServer(ctx, params("srv-bad", "bad", "team", "gone")); err == nil {
			t.Fatal("CreateServer with an unknown profile = nil, want an error")
		}
		if _, err := st.GetServer(ctx, "srv-bad"); err == nil {
			t.Fatal("server row exists after a failed create")
		}
		// rules holds the team rules after the rollback.
		rules, err := st.ListProfileRules(ctx, "team")
		if err != nil {
			t.Fatalf("ListProfileRules(team) = %v", err)
		}
		if len(rules) != 0 {
			t.Fatalf("team rules = %+v, want none after the rollback", rules)
		}
		// The slug stays free for a retry.
		if err := st.CreateServer(ctx, params("srv-bad2", "bad")); err != nil {
			t.Fatalf("retry CreateServer(bad) = %v", err)
		}
	})

	t.Run("one rule per profile, none under an all rule", func(t *testing.T) {
		if err := st.CreateServer(ctx, params("srv-ok", "ok", "team", "team", "wide")); err != nil {
			t.Fatalf("CreateServer(ok) = %v", err)
		}
		// team holds the rules of the profile listed twice.
		team, err := st.ListProfileRules(ctx, "team")
		if err != nil {
			t.Fatalf("ListProfileRules(team) = %v", err)
		}
		if len(team) != 1 || team[0].Kind != "server" || team[0].ServerID.String != "srv-ok" {
			t.Fatalf("team rules = %+v, want one server rule for srv-ok", team)
		}
		// wide holds the rules of the all-servers profile.
		wide, err := st.ListProfileRules(ctx, "wide")
		if err != nil {
			t.Fatalf("ListProfileRules(wide) = %v", err)
		}
		if len(wide) != 1 || wide[0].Kind != "all" {
			t.Fatalf("wide rules = %+v, want only the all rule", wide)
		}
	})
}
