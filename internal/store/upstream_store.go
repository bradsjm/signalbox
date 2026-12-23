// Server, capability, tool setting, profile, and client rows for the
// upstream manager and the policy package. sqlc generates the query layer
// in db; this file adds revision handling, the built-in profile guard, and
// the rule replacement transaction.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"signalbox/internal/store/db"
)

// ErrBuiltInProfile reports an attempt to delete the built-in default profile.
var ErrBuiltInProfile = errors.New("store: built-in profile cannot be deleted")

// ErrProfileInUse reports an attempt to delete a profile that a client uses.
var ErrProfileInUse = errors.New("store: profile is used by a client")

// nowMillis is defined in vault.go.

// CreateServerParams holds one server row for insertion.
type CreateServerParams struct {
	// ID is the server ULID.
	ID string
	// Slug is the unique URL-safe server slug.
	Slug string
	// DisplayName is the human-readable server name.
	DisplayName string
	// Description describes the server.
	Description string
	// Icon is the icon name.
	Icon string
	// Kind is the server kind.
	Kind string
	// Enabled selects whether the supervisor runs the server.
	Enabled bool
	// Spec is the validated ServerSpec JSON.
	Spec string
	// CallTimeoutMs bounds one upstream call.
	CallTimeoutMs int64
	// ProfileIDs lists the profiles that get a server rule for the new server.
	ProfileIDs []string
}

// CreateServer inserts one server row with revision 1 and, in the same
// transaction, a server rule in each listed profile that no rule already
// covers. Either the server and all its rules are stored, or nothing.
func (s *Store) CreateServer(ctx context.Context, p CreateServerParams) error {
	// now holds the creation time in Unix milliseconds.
	now := nowMillis()
	// enabled holds the SQLite integer flag.
	var enabled int64
	if p.Enabled {
		enabled = 1
	}
	// tx holds the write transaction for the server and its rules.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin create server: %w", err)
	}
	// q runs the generated queries inside the transaction.
	q := s.writes.WithTx(tx)
	// done rolls the transaction back unless the commit clears it.
	done := false
	defer func() {
		if !done {
			_ = tx.Rollback()
		}
	}()
	if err := q.CreateServer(ctx, db.CreateServerParams{
		ID: p.ID, Slug: p.Slug, DisplayName: p.DisplayName, Description: p.Description,
		Icon: p.Icon, Kind: p.Kind, Enabled: enabled, Spec: p.Spec,
		CallTimeoutMs: p.CallTimeoutMs, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return err
	}
	// profileID holds one profile that gets a server rule.
	for _, profileID := range p.ProfileIDs {
		// rules holds the current rules of the profile.
		rules, err := q.ListProfileRules(ctx, profileID)
		if err != nil {
			return fmt.Errorf("list profile rules: %w", err)
		}
		// covered reports an all-servers rule, or a server rule of this
		// transaction when the list repeats a profile.
		covered := false
		// r holds one stored rule.
		for _, r := range rules {
			if r.Kind == "all" || (r.Kind == "server" && r.ServerID.String == p.ID) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		if err := q.CreateProfileRule(ctx, db.CreateProfileRuleParams{
			ID: ulid.Make().String(), ProfileID: profileID, Kind: "server",
			ServerID: sql.NullString{String: p.ID, Valid: true},
		}); err != nil {
			return fmt.Errorf("create profile rule: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create server: %w", err)
	}
	done = true
	return nil
}

// GetServer returns one server row by ID.
func (s *Store) GetServer(ctx context.Context, id string) (db.Server, error) {
	return s.reads.GetServerByID(ctx, id)
}

// GetServerBySlug returns one server row by slug.
func (s *Store) GetServerBySlug(ctx context.Context, slug string) (db.Server, error) {
	return s.reads.GetServerBySlug(ctx, slug)
}

// ListServers returns all server rows ordered by slug.
func (s *Store) ListServers(ctx context.Context) ([]db.Server, error) {
	return s.reads.ListServers(ctx)
}

// ServerSlugs returns the set of slugs of all stored servers. The Docker sweep
// uses it to keep the cache volumes of servers that still exist.
func (s *Store) ServerSlugs(ctx context.Context) (map[string]bool, error) {
	// rows holds every server row.
	rows, err := s.reads.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	// slugs holds one entry per stored server.
	slugs := make(map[string]bool, len(rows))
	// row holds one server row for the slug set.
	for _, row := range rows {
		slugs[row.Slug] = true
	}
	return slugs, nil
}

// UpdateServerParams holds editable server fields.
type UpdateServerParams struct {
	// DisplayName is the human-readable server name.
	DisplayName string
	// Description describes the server.
	Description string
	// Icon is the icon name.
	Icon string
	// Kind is the server kind.
	Kind string
	// Enabled selects whether the supervisor runs the server.
	Enabled bool
	// Spec is the validated ServerSpec JSON.
	Spec string
	// CallTimeoutMs bounds one upstream call.
	CallTimeoutMs int64
}

// UpdateServer writes editable fields and bumps revision only when the spec
// JSON changed, so metadata edits do not restart the container. The spec
// read, the comparison, and the write share one write transaction, so a
// concurrent spec change cannot make the comparison stale.
func (s *Store) UpdateServer(ctx context.Context, id string, p UpdateServerParams) error {
	// tx holds the write transaction for the read and the update.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin update server: %w", err)
	}
	// done rolls the transaction back unless the commit clears it.
	done := false
	defer func() {
		if !done {
			_ = tx.Rollback()
		}
	}()
	// q runs the generated queries inside the transaction.
	q := s.writes.WithTx(tx)
	// cur holds the current row for the spec comparison.
	cur, err := q.GetServerByID(ctx, id)
	if err != nil {
		return err
	}
	// now holds the update time in Unix milliseconds.
	now := time.Now().UnixMilli()
	// enabled holds the SQLite integer flag.
	var enabled int64
	if p.Enabled {
		enabled = 1
	}
	// rows holds the affected row count; zero means the row vanished.
	var rows int64
	if cur.Spec != p.Spec {
		rows, err = q.UpdateServerSpec(ctx, db.UpdateServerSpecParams{
			DisplayName: p.DisplayName, Description: p.Description, Icon: p.Icon,
			Kind: p.Kind, Enabled: enabled, Spec: p.Spec,
			CallTimeoutMs: p.CallTimeoutMs, UpdatedAt: now, ID: id,
		})
	} else {
		rows, err = q.UpdateServerFields(ctx, db.UpdateServerFieldsParams{
			DisplayName: p.DisplayName, Description: p.Description, Icon: p.Icon,
			Enabled: enabled, CallTimeoutMs: p.CallTimeoutMs, UpdatedAt: now, ID: id,
		})
	}
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit update server: %w", err)
	}
	done = true
	return nil
}

// SetServerEnabled flips the enabled flag without touching the revision.
func (s *Store) SetServerEnabled(ctx context.Context, id string, enabled bool) error {
	// flag holds the SQLite integer flag.
	var flag int64
	if enabled {
		flag = 1
	}
	// rows holds the affected row count; zero means the row is missing.
	rows, err := s.writes.SetServerEnabled(ctx, db.SetServerEnabledParams{
		Enabled: flag, UpdatedAt: time.Now().UnixMilli(), ID: id,
	})
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteServer removes one server row; capabilities, settings, and rules
// follow through ON DELETE CASCADE.
func (s *Store) DeleteServer(ctx context.Context, id string) error {
	// rows holds the affected row count; zero means the row is missing.
	rows, err := s.writes.DeleteServer(ctx, id)
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// UpsertServerCapabilities stores one fetched capability list with its hash,
// era, protocol version, and server info.
func (s *Store) UpsertServerCapabilities(ctx context.Context, p db.UpsertServerCapabilitiesParams) error {
	return s.writes.UpsertServerCapabilities(ctx, p)
}

// GetServerCapabilities returns the cached capability row for one server.
func (s *Store) GetServerCapabilities(ctx context.Context, serverID string) (db.ServerCapability, error) {
	return s.reads.GetServerCapabilities(ctx, serverID)
}

// ListServerCapabilities returns all cached capability rows.
func (s *Store) ListServerCapabilities(ctx context.Context) ([]db.ServerCapability, error) {
	return s.reads.ListServerCapabilities(ctx)
}

// ToolSettingsParams holds the per-tool settings of one upstream tool.
type ToolSettingsParams struct {
	// ServerID is the owning server row ID.
	ServerID string
	// ToolName is the upstream tool name.
	ToolName string
	// Enabled turns the tool on or off for all profiles.
	Enabled bool
	// Alias replaces the upstream name in the exposed name; empty keeps it.
	Alias string
	// Description holds the override text; ignored when DescriptionMode is none.
	Description string
	// DescriptionMode is none, append, or replace.
	DescriptionMode string
}

// SetToolSettings stores all settings of one upstream tool.
func (s *Store) SetToolSettings(ctx context.Context, p ToolSettingsParams) error {
	// flag holds the SQLite integer flag.
	var flag int64
	if p.Enabled {
		flag = 1
	}
	return s.writes.UpsertToolSettings(ctx, db.UpsertToolSettingsParams{
		ServerID: p.ServerID, ToolName: p.ToolName, Enabled: flag,
		Alias: p.Alias, Description: p.Description, DescriptionMode: p.DescriptionMode,
	})
}

// ListToolSettings returns the tool settings for one server ordered by tool name.
func (s *Store) ListToolSettings(ctx context.Context, serverID string) ([]db.ToolSetting, error) {
	return s.reads.ListToolSettings(ctx, serverID)
}

// ListAllToolSettings returns every tool setting ordered by server and tool.
func (s *Store) ListAllToolSettings(ctx context.Context) ([]db.ToolSetting, error) {
	return s.reads.ListAllToolSettings(ctx)
}

// ListProfiles returns all profiles ordered by name.
func (s *Store) ListProfiles(ctx context.Context) ([]db.Profile, error) {
	return s.reads.ListProfiles(ctx)
}

// GetProfile returns one profile row by ID.
func (s *Store) GetProfile(ctx context.Context, id string) (db.Profile, error) {
	return s.reads.GetProfileByID(ctx, id)
}

// CreateProfile inserts one user profile with the given ID and the Signalbox
// tools level off.
func (s *Store) CreateProfile(ctx context.Context, id, name string) error {
	// now holds the creation time in Unix milliseconds.
	now := nowMillis()
	return s.writes.CreateProfile(ctx, db.CreateProfileParams{
		ID: id, Name: name, SignalboxTools: "off", CreatedAt: now, UpdatedAt: now,
	})
}

// DeleteProfile removes one user profile; the built-in default profile
// cannot be deleted and reports ErrBuiltInProfile.
func (s *Store) DeleteProfile(ctx context.Context, id string) error {
	// cur holds the current row for the built-in guard.
	cur, err := s.reads.GetProfileByID(ctx, id)
	if err != nil {
		return err
	}
	if cur.BuiltIn != 0 || cur.ID == "default" {
		return fmt.Errorf("%w: %q", ErrBuiltInProfile, id)
	}
	// rows holds the affected row count; zero means the row vanished.
	rows, err := s.writes.DeleteProfile(ctx, id)
	if err != nil {
		// A client assigned after the caller's check trips the RESTRICT foreign key.
		if strings.Contains(strings.ToLower(err.Error()), "foreign key") {
			return fmt.Errorf("%w: %q", ErrProfileInUse, id)
		}
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ProfileRuleInput holds one rule for ReplaceProfileRules.
type ProfileRuleInput struct {
	// Kind is all, server, or tool.
	Kind string
	// ServerID scopes server and tool rules; empty for all-servers rules.
	ServerID string
	// ToolName scopes tool rules; empty otherwise.
	ToolName string
}

// ReplaceProfileRules swaps the rule set of one profile in one transaction.
func (s *Store) ReplaceProfileRules(ctx context.Context, profileID string, rules []ProfileRuleInput) error {
	// tx holds the write transaction for the delete and inserts.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace rules: %w", err)
	}
	// q runs the generated queries inside the transaction.
	q := s.writes.WithTx(tx)
	// done rolls the transaction back unless the commit clears it.
	done := false
	defer func() {
		if !done {
			_ = tx.Rollback()
		}
	}()
	if err := replaceRules(ctx, q, profileID, rules); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace rules: %w", err)
	}
	done = true
	return nil
}

// replaceRules deletes the rules of one profile and inserts the new set
// through q, which the caller runs inside a write transaction.
func replaceRules(ctx context.Context, q *db.Queries, profileID string, rules []ProfileRuleInput) error {
	if err := q.DeleteProfileRules(ctx, profileID); err != nil {
		return fmt.Errorf("delete profile rules: %w", err)
	}
	// in holds one rule input for insertion.
	for _, in := range rules {
		// serverID holds the nullable server scope.
		serverID := sql.NullString{}
		if in.ServerID != "" {
			serverID = sql.NullString{String: in.ServerID, Valid: true}
		}
		// toolName holds the nullable tool scope.
		toolName := sql.NullString{}
		if in.ToolName != "" {
			toolName = sql.NullString{String: in.ToolName, Valid: true}
		}
		if err := q.CreateProfileRule(ctx, db.CreateProfileRuleParams{
			ID: ulid.Make().String(), ProfileID: profileID, Kind: in.Kind,
			ServerID: serverID, ToolName: toolName,
		}); err != nil {
			return fmt.Errorf("create profile rule: %w", err)
		}
	}
	return nil
}

// ListProfileRules returns the rules of one profile.
func (s *Store) ListProfileRules(ctx context.Context, profileID string) ([]db.ProfileRule, error) {
	return s.reads.ListProfileRules(ctx, profileID)
}

// CreateClientParams holds one client row for insertion.
type CreateClientParams struct {
	// ID is the client ULID.
	ID string
	// Name is the human-readable client name.
	Name string
	// Description describes the client.
	Description string
	// ProfileID selects the client's profile.
	ProfileID string
	// Exposure is auto, direct, or deferred; empty uses auto.
	Exposure string
	// PinnedTools lists exact exposed upstream tool names for deferred mode;
	// it is sorted and deduplicated before storage.
	PinnedTools []string
	// TokenHash is the SHA-256 hash of the bearer token.
	TokenHash []byte
	// TokenPrefix is the token prefix shown in the UI.
	TokenPrefix string
}

// CreateClient inserts one client row. An empty exposure stores auto.
func (s *Store) CreateClient(ctx context.Context, p CreateClientParams) error {
	// now holds the creation time in Unix milliseconds.
	now := nowMillis()
	// exposure holds the stored exposure mode.
	exposure := p.Exposure
	if exposure == "" {
		exposure = "auto"
	}
	return s.writes.CreateClient(ctx, db.CreateClientParams{
		ID: p.ID, Name: p.Name, Description: p.Description, ProfileID: p.ProfileID, Exposure: exposure,
		PinnedTools: encodePinnedTools(p.PinnedTools), TokenHash: p.TokenHash, TokenPrefix: p.TokenPrefix, CreatedAt: now, UpdatedAt: now,
	})
}

// CreateClientWithoutToken inserts one client row without a token: the token
// hash is NULL and the prefix is empty, so the client cannot authenticate
// until the admin creates a token with rotate-client-token. The Signalbox
// tools create clients this way, so no token reaches a model.
func (s *Store) CreateClientWithoutToken(ctx context.Context, id, name, description, profileID string) error {
	return s.CreateClient(ctx, CreateClientParams{ID: id, Name: name, Description: description, ProfileID: profileID})
}

// ListClients returns all clients ordered by name.
func (s *Store) ListClients(ctx context.Context) ([]db.Client, error) {
	return s.reads.ListClients(ctx)
}

// GetClientByTokenHash returns the client that owns one token hash.
func (s *Store) GetClientByTokenHash(ctx context.Context, hash []byte) (db.Client, error) {
	return s.reads.GetClientByTokenHash(ctx, hash)
}
