// Contract: ApplyImport writes a whole import plan in one transaction: when
// one item fails, no secret, server, tool setting, profile, client, or
// setting of the plan stays, and the settings cache keeps its old values. A
// server update increases the revision only when the spec changes. A profile
// or client name or a referenced secret that changed after the plan gives
// ErrImportConflict with no write.
// Defect: writes outside the transaction, or a cache update before the
// commit, leave a half-imported configuration or settings that the database
// does not hold; a revision that does not grow keeps a container on its old
// spec; a missing conflict check creates duplicate profiles or clients (their
// names have no unique index) or stores a spec whose secret is gone.
// No stronger test covers this: the API import tests cannot make a single
// write fail after the plan passed validation.
package store

import (
	"context"
	"errors"
	"testing"
)

// importFixture returns a plan that touches every item kind; clientProfile
// selects the profile of its one client.
func importFixture(clientProfile string) ImportPlan {
	return ImportPlan{
		Secrets:    []ImportSecret{{ID: "sec1", Name: "token", Value: "s3cret"}},
		Registries: []ImportRegistry{{ID: "reg1", Create: true, RegistryCredentialParams: RegistryCredentialParams{Registry: "ghcr.io", Username: "u", SecretID: "sec1"}}},
		Servers: []ImportServer{{ID: "srv1", Slug: "one", Create: true, UpdateServerParams: UpdateServerParams{
			DisplayName: "One", Kind: "remote", Enabled: false, Spec: `{"kind":"remote"}`,
		}}},
		ToolSettings: []ToolSettingsParams{{ServerID: "srv1", ToolName: "echo", Enabled: false, DescriptionMode: "none"}},
		Presets:      []ImportPreset{{ID: "pre1", Create: true, ToolPresetParams: ToolPresetParams{ServerID: "srv1", ToolName: "echo", Name: "hi", Arguments: "{}"}}},
		Profiles:     []ImportProfile{{ID: "pro1", Create: true, Name: "Team", SignalboxTools: "read", Rules: []ProfileRuleInput{{Kind: "server", ServerID: "srv1"}}}},
		Clients:      []ImportClient{{ID: "cli1", Create: true, Name: "laptop", ProfileID: clientProfile}},
		Settings:     map[string]string{SettingToolSeparator: "-"},
	}
}

func TestApplyImportRollsBackOnFailedItem(t *testing.T) {
	st, ctx := openTestStore(t)
	// The last item names a profile that does not exist, so its insert fails.
	err := st.ApplyImport(ctx, importFixture("no-such-profile"))
	if !errors.Is(err, ErrImportConflict) {
		t.Fatalf("ApplyImport(bad client) = %v, want ErrImportConflict", err)
	}
	if secrets, _ := st.ListSecrets(ctx); len(secrets) != 0 {
		t.Fatalf("secrets after rollback = %+v, want none", secrets)
	}
	if creds, _ := st.ListRegistryCredentials(ctx); len(creds) != 0 {
		t.Fatalf("registries after rollback = %+v, want none", creds)
	}
	if servers, _ := st.ListServers(ctx); len(servers) != 0 {
		t.Fatalf("servers after rollback = %+v, want none", servers)
	}
	if tools, _ := st.ListAllToolSettings(ctx); len(tools) != 0 {
		t.Fatalf("tool settings after rollback = %+v, want none", tools)
	}
	if presets, _ := st.ListAllToolPresets(ctx); len(presets) != 0 {
		t.Fatalf("presets after rollback = %+v, want none", presets)
	}
	if profiles, _ := st.ListProfiles(ctx); len(profiles) != 1 {
		t.Fatalf("profiles after rollback = %+v, want only the default profile", profiles)
	}
	if clients, _ := st.ListClients(ctx); len(clients) != 1 {
		t.Fatalf("clients after rollback = %+v, want only the anonymous client", clients)
	}
	if _, err := st.GetSetting(ctx, SettingToolSeparator); err == nil {
		t.Fatalf("tool separator is cached after a rolled back import")
	}
	// rows holds the settings table, read past the cache.
	rows, err := st.writes.ListSettings(ctx)
	if err != nil {
		t.Fatalf("ListSettings() = %v", err)
	}
	// row holds one stored setting.
	for _, row := range rows {
		if row.Key == SettingToolSeparator {
			t.Fatalf("tool separator stored after a rolled back import")
		}
	}
}

func TestApplyImportWritesPlanAndBumpsRevisionOnSpecChange(t *testing.T) {
	st, ctx := openTestStore(t)
	if err := st.ApplyImport(ctx, importFixture("pro1")); err != nil {
		t.Fatalf("ApplyImport() = %v", err)
	}
	if v, err := st.RevealSecret(ctx, "sec1"); err != nil || v != "s3cret" {
		t.Fatalf("RevealSecret(sec1) = %q, %v; want s3cret", v, err)
	}
	if v, _ := st.GetSetting(ctx, SettingToolSeparator); v != "-" {
		t.Fatalf("tool separator = %q, want -", v)
	}
	// c holds the imported client, which has no token.
	c, err := st.GetClient(ctx, "cli1")
	if err != nil || c.TokenHash != nil || c.TokenPrefix != "" || c.ProfileID != "pro1" {
		t.Fatalf("client = %+v, %v; want profile pro1 without token", c, err)
	}
	// update applies one server update with the given spec.
	update := func(spec string) int64 {
		t.Helper()
		if err := st.ApplyImport(ctx, ImportPlan{Servers: []ImportServer{{ID: "srv1", Slug: "one", UpdateServerParams: UpdateServerParams{
			DisplayName: "Renamed", Kind: "remote", Spec: spec,
		}}}}); err != nil {
			t.Fatalf("ApplyImport(update) = %v", err)
		}
		// row holds the updated server.
		row, err := st.GetServer(ctx, "srv1")
		if err != nil || row.DisplayName != "Renamed" {
			t.Fatalf("GetServer() = %+v, %v", row, err)
		}
		return row.Revision
	}
	if rev := update(`{"kind":"remote"}`); rev != 1 {
		t.Fatalf("revision after a metadata update = %d, want 1", rev)
	}
	if rev := update(`{"kind":"remote","env":[]}`); rev != 2 {
		t.Fatalf("revision after a spec update = %d, want 2", rev)
	}
	// A plan that updates a missing row is a conflict.
	if err := st.ApplyImport(ctx, ImportPlan{Clients: []ImportClient{{ID: "gone", Name: "x", ProfileID: "default"}}}); !errors.Is(err, ErrImportConflict) {
		t.Fatalf("ApplyImport(missing client) = %v, want ErrImportConflict", err)
	}
}

func TestApplyImportDetectsChangesAfterThePlan(t *testing.T) {
	// cases holds one change that another request makes between the plan and
	// the commit, and the plan edit that makes the change matter.
	cases := map[string]struct {
		change func(t *testing.T, st *Store, ctx context.Context) string
		plan   func(p *ImportPlan, changed string)
	}{
		"profile created with the same name": {
			change: func(t *testing.T, st *Store, ctx context.Context) string {
				if err := st.CreateProfile(ctx, "other", "Team"); err != nil {
					t.Fatal(err)
				}
				return ""
			},
			plan: func(*ImportPlan, string) {},
		},
		"client created with the same name": {
			change: func(t *testing.T, st *Store, ctx context.Context) string {
				if err := st.CreateClientWithoutToken(ctx, "other", "laptop", "", "default"); err != nil {
					t.Fatal(err)
				}
				return ""
			},
			plan: func(*ImportPlan, string) {},
		},
		"referenced secret deleted": {
			change: func(t *testing.T, st *Store, ctx context.Context) string {
				// id holds a secret that the plan found and then lost.
				id, err := st.CreateSecret(ctx, "old", "v")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := st.writes.DeleteSecret(ctx, id); err != nil {
					t.Fatal(err)
				}
				return id
			},
			plan: func(p *ImportPlan, gone string) { p.Servers[0].SecretIDs = []string{"sec1", gone} },
		},
	}
	// name and c hold one case.
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st, ctx := openTestStore(t)
			// p holds a plan that is valid without the change.
			p := importFixture("pro1")
			c.plan(&p, c.change(t, st, ctx))
			if err := st.ApplyImport(ctx, p); !errors.Is(err, ErrImportConflict) {
				t.Fatalf("ApplyImport() = %v, want ErrImportConflict", err)
			}
			if servers, _ := st.ListServers(ctx); len(servers) != 0 {
				t.Fatalf("servers after conflict = %+v, want none", servers)
			}
		})
	}
}
