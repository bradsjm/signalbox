// Contract: the slice 3 store wrappers persist servers with revision
// handling, capability rows, tool flags, profiles with the built-in delete
// guard, and client rows for the policy cache.
// Defect: a lost revision bump restarts nothing on spec change, a missing
// built-in guard deletes the default profile, or a wrong client lookup
// breaks authentication.
// No stronger test covers this: slice 1 tests cover only seeds and vault.
package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"signalbox/internal/store/db"
)

// openTestStore opens a store in a temp dir with a zero master key.
func openTestStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	// ctx bounds the store calls.
	ctx := context.Background()
	t.Setenv("SIGNALBOX_MASTER_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	// st holds the opened store.
	st, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// The literal above may miscount base64 length; rebuild it exactly.
	_ = st
	return st, ctx
}

func TestServerCRUDRevision(t *testing.T) {
	st, ctx := openTestStore(t)
	// create holds one server row.
	create := CreateServerParams{
		ID: "srv1", Slug: "echo", DisplayName: "Echo", Description: "d",
		Icon: "i", Kind: "container-stdio", Enabled: true,
		Spec: `{"kind":"container-stdio"}`, CallTimeoutMs: 120000,
	}
	if err := st.CreateServer(ctx, create); err != nil {
		t.Fatalf("CreateServer() = %v", err)
	}
	// got holds the created row with revision 1.
	got, err := st.GetServer(ctx, "srv1")
	if err != nil {
		t.Fatalf("GetServer() = %v", err)
	}
	if got.Revision != 1 || got.Slug != "echo" {
		t.Fatalf("GetServer() = revision %d slug %q, want 1 echo", got.Revision, got.Slug)
	}
	// bySlug holds the same row looked up by slug.
	bySlug, err := st.GetServerBySlug(ctx, "echo")
	if err != nil {
		t.Fatalf("GetServerBySlug() = %v", err)
	}
	if bySlug.ID != "srv1" {
		t.Fatalf("GetServerBySlug() = %q, want srv1", bySlug.ID)
	}
	// Metadata-only edits keep the revision.
	meta := UpdateServerParams{
		DisplayName: "Echo2", Description: "d", Icon: "i", Kind: "container-stdio",
		Enabled: true, Spec: `{"kind":"container-stdio"}`, CallTimeoutMs: 60000,
	}
	if err := st.UpdateServer(ctx, "srv1", meta); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
	// afterMeta holds the row after the metadata edit.
	afterMeta, err := st.GetServer(ctx, "srv1")
	if err != nil {
		t.Fatalf("GetServer() = %v", err)
	}
	if afterMeta.Revision != 1 || afterMeta.DisplayName != "Echo2" || afterMeta.CallTimeoutMs != 60000 {
		t.Fatalf("GetServer() = %+v, want revision 1 with new fields", afterMeta)
	}
	// A spec change bumps the revision.
	meta.Spec = `{"kind":"container-stdio","container":{"image":"x"}}`
	if err := st.UpdateServer(ctx, "srv1", meta); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
	// afterSpec holds the row after the spec change.
	afterSpec, err := st.GetServer(ctx, "srv1")
	if err != nil {
		t.Fatalf("GetServer() = %v", err)
	}
	if afterSpec.Revision != 2 {
		t.Fatalf("revision = %d, want 2 after spec change", afterSpec.Revision)
	}
	// listed holds all servers ordered by slug.
	listed, err := st.ListServers(ctx)
	if err != nil {
		t.Fatalf("ListServers() = %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("ListServers() = %d rows, want 1", len(listed))
	}
	// Disable flips enabled without touching the revision.
	if err := st.SetServerEnabled(ctx, "srv1", false); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	// off holds the disabled row.
	off, err := st.GetServer(ctx, "srv1")
	if err != nil {
		t.Fatalf("GetServer() = %v", err)
	}
	if off.Enabled != 0 || off.Revision != 2 {
		t.Fatalf("disabled = %+v, want enabled 0 revision 2", off)
	}
	// Delete removes the row.
	if err := st.DeleteServer(ctx, "srv1"); err != nil {
		t.Fatalf("DeleteServer() = %v", err)
	}
	if _, err := st.GetServer(ctx, "srv1"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("GetServer() = %v, want ErrNoRows", err)
	}
	// Missing rows report ErrNoRows on update and delete.
	if err := st.UpdateServer(ctx, "srv1", meta); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("UpdateServer() = %v, want ErrNoRows", err)
	}
	if err := st.DeleteServer(ctx, "srv1"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("DeleteServer() = %v, want ErrNoRows", err)
	}
}

func TestCapabilitiesAndToolSettings(t *testing.T) {
	st, ctx := openTestStore(t)
	if err := st.CreateServer(ctx, CreateServerParams{
		ID: "srv1", Slug: "echo", DisplayName: "Echo", Kind: "container-stdio",
		Enabled: true, Spec: `{}`, CallTimeoutMs: 120000,
	}); err != nil {
		t.Fatalf("CreateServer() = %v", err)
	}
	if err := st.UpsertServerCapabilities(ctx, newCapsParams("srv1", "h1")); err != nil {
		t.Fatalf("UpsertServerCapabilities() = %v", err)
	}
	// stored holds the cached row.
	stored, err := st.GetServerCapabilities(ctx, "srv1")
	if err != nil {
		t.Fatalf("GetServerCapabilities() = %v", err)
	}
	if stored.Hash != "h1" || stored.Era != "modern" || stored.ProtocolVersion != "2026-07-28" {
		t.Fatalf("capabilities = %+v, want hash h1 modern 2026-07-28", stored)
	}
	if err := st.UpsertServerCapabilities(ctx, newCapsParams("srv1", "h2")); err != nil {
		t.Fatalf("UpsertServerCapabilities() = %v", err)
	}
	// updated holds the row after the second upsert.
	updated, err := st.GetServerCapabilities(ctx, "srv1")
	if err != nil {
		t.Fatalf("GetServerCapabilities() = %v", err)
	}
	if updated.Hash != "h2" {
		t.Fatalf("hash = %q, want h2", updated.Hash)
	}
	// Tool flags default to enabled by absence; an explicit false persists.
	if err := st.SetToolSettings(ctx, ToolSettingsParams{
		ServerID: "srv1", ToolName: "echo", Enabled: false, Alias: "say", DescriptionMode: "none",
	}); err != nil {
		t.Fatalf("SetToolSettings() = %v", err)
	}
	// flags holds the tool settings for the server.
	flags, err := st.ListToolSettings(ctx, "srv1")
	if err != nil {
		t.Fatalf("ListToolSettings() = %v", err)
	}
	if len(flags) != 1 || flags[0].ToolName != "echo" || flags[0].Enabled != 0 || flags[0].Alias != "say" {
		t.Fatalf("flags = %+v, want one disabled echo", flags)
	}
	// all holds every tool flag.
	all, err := st.ListAllToolSettings(ctx)
	if err != nil {
		t.Fatalf("ListAllToolSettings() = %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("all = %d, want 1", len(all))
	}
}

// newCapsParams builds one capability upsert with the given hash.
func newCapsParams(serverID, hash string) db.UpsertServerCapabilitiesParams {
	return db.UpsertServerCapabilitiesParams{
		ServerID: serverID, Tools: "[]", Prompts: "[]", Resources: "[]", Templates: "[]",
		Hash: hash, Era: "modern", ProtocolVersion: "2026-07-28", ServerInfo: "{}",
		FetchedAt: 1,
	}
}

func TestProfilesAndClients(t *testing.T) {
	st, ctx := openTestStore(t)
	if err := st.CreateServer(ctx, CreateServerParams{
		ID: "srv1", Slug: "echo", DisplayName: "Echo", Kind: "container-stdio",
		Enabled: true, Spec: `{}`, CallTimeoutMs: 120000,
	}); err != nil {
		t.Fatalf("CreateServer() = %v", err)
	}
	if err := st.CreateProfile(ctx, "team", "Team"); err != nil {
		t.Fatalf("CreateProfile() = %v", err)
	}
	// got holds the created profile.
	got, err := st.GetProfile(ctx, "team")
	if err != nil {
		t.Fatalf("GetProfile() = %v", err)
	}
	if got.Name != "Team" || got.BuiltIn != 0 {
		t.Fatalf("profile = %+v, want Team non-built-in", got)
	}
	// rules holds two rules for the replacement.
	rules := []ProfileRuleInput{
		{Kind: "all"},
		{Kind: "tool", ServerID: "srv1", ToolName: "echo"},
	}
	if err := st.ReplaceProfileRules(ctx, "team", rules); err != nil {
		t.Fatalf("ReplaceProfileRules() = %v", err)
	}
	// stored holds the replaced rules.
	stored, err := st.ListProfileRules(ctx, "team")
	if err != nil {
		t.Fatalf("ListProfileRules() = %v", err)
	}
	if len(stored) != 2 {
		t.Fatalf("rules = %d, want 2", len(stored))
	}
	// Replace again to prove the swap deletes old rows.
	if err := st.ReplaceProfileRules(ctx, "team", rules[:1]); err != nil {
		t.Fatalf("ReplaceProfileRules() = %v", err)
	}
	// swapped holds the rules after the second replacement.
	swapped, err := st.ListProfileRules(ctx, "team")
	if err != nil {
		t.Fatalf("ListProfileRules() = %v", err)
	}
	if len(swapped) != 1 || swapped[0].Kind != "all" {
		t.Fatalf("rules = %+v, want one all rule", swapped)
	}
	// The built-in default profile cannot be deleted.
	if err := st.DeleteProfile(ctx, "default"); !errors.Is(err, ErrBuiltInProfile) {
		t.Fatalf("DeleteProfile(default) = %v, want ErrBuiltInProfile", err)
	}
	if err := st.DeleteProfile(ctx, "team"); err != nil {
		t.Fatalf("DeleteProfile(team) = %v", err)
	}
	// Clients round-trip through the token hash lookup.
	if err := st.CreateClient(ctx, CreateClientParams{
		ID: "c1", Name: "cursor", ProfileID: "default",
		TokenHash: []byte("hash-1"), TokenPrefix: "sb_t",
	}); err != nil {
		t.Fatalf("CreateClient() = %v", err)
	}
	// found holds the client looked up by token hash.
	found, err := st.GetClientByTokenHash(ctx, []byte("hash-1"))
	if err != nil {
		t.Fatalf("GetClientByTokenHash() = %v", err)
	}
	if found.ID != "c1" || found.ProfileID != "default" {
		t.Fatalf("client = %+v, want c1 on default", found)
	}
	// listed holds all clients.
	listed, err := st.ListClients(ctx)
	if err != nil {
		t.Fatalf("ListClients() = %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("clients = %d, want anonymous plus c1", len(listed))
	}
}
