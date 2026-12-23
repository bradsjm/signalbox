// Configuration import: one write transaction that creates and updates
// secrets, registry credentials, servers, tool settings, presets, profiles,
// clients, and settings, so a failed item leaves no partial import.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"signalbox/internal/store/db"
)

// ErrImportConflict reports that an item of an import plan changed or
// disappeared between the plan and the transaction, for example a server
// that another request deleted. The transaction rolls back.
var ErrImportConflict = errors.New("store: the configuration changed during the import")

// ImportPlan lists the writes of one configuration import. The admin API
// builds it with the IDs of matched items and new IDs for created items.
// Items without changes are not in the plan.
type ImportPlan struct {
	// Secrets lists the secrets to create; existing secrets keep their values.
	Secrets []ImportSecret
	// Registries lists the registry credentials to create or update.
	Registries []ImportRegistry
	// Servers lists the servers to create or update.
	Servers []ImportServer
	// ToolSettings lists the tool settings to store; each replaces the row of its tool.
	ToolSettings []ToolSettingsParams
	// Presets lists the presets to create or update.
	Presets []ImportPreset
	// Profiles lists the profiles to create or update with their full rule sets.
	Profiles []ImportProfile
	// Clients lists the clients to create without a token or to update.
	Clients []ImportClient
	// Settings holds the setting values to store, keyed by setting key.
	Settings map[string]string
}

// ImportSecret is one secret that the import creates.
type ImportSecret struct {
	// ID is the new secret ID, also the encryption AAD.
	ID string
	// Name is the unique secret name.
	Name string
	// Value is the plaintext that the vault encrypts.
	Value string
}

// ImportRegistry is one registry credential that the import creates or updates.
type ImportRegistry struct {
	// ID is the new or matched credential ID.
	ID string
	// Create selects an insert; false updates the row with ID.
	Create bool
	// RegistryCredentialParams holds the credential fields.
	RegistryCredentialParams
}

// ImportServer is one server that the import creates or updates.
type ImportServer struct {
	// ID is the new or matched server ID.
	ID string
	// Slug is the server slug; an update keeps the stored slug.
	Slug string
	// SecretIDs lists the secrets that the spec references, with empty
	// entries for unset fields; each set ID must exist when the transaction
	// writes the server.
	SecretIDs []string
	// Create selects an insert with revision 1; false updates the row with ID.
	Create bool
	// UpdateServerParams holds the server fields; a changed spec increases the revision.
	UpdateServerParams
}

// ImportPreset is one tool preset that the import creates or updates.
type ImportPreset struct {
	// ID is the new or matched preset ID.
	ID string
	// Create selects an insert; false updates the row with ID.
	Create bool
	// ToolPresetParams holds the preset fields.
	ToolPresetParams
}

// ImportProfile is one profile that the import creates or updates.
type ImportProfile struct {
	// ID is the new or matched profile ID.
	ID string
	// Create selects an insert; false updates the row with ID.
	Create bool
	// Name is the display name.
	Name string
	// Description describes the profile.
	Description string
	// SignalboxTools is the Signalbox tools level.
	SignalboxTools string
	// Rules replaces the rule set of the profile.
	Rules []ProfileRuleInput
}

// ImportClient is one client that the import creates or updates.
type ImportClient struct {
	// ID is the new or matched client ID.
	ID string
	// Create selects an insert without a token; false updates the row with ID.
	Create bool
	// Name is the client name.
	Name string
	// Description describes the client.
	Description string
	// ProfileID is the client's profile.
	ProfileID string
	// Exposure is auto, direct, or deferred; empty uses auto on create and keeps the stored value on update.
	Exposure string
	// PinnedTools holds exact exposed upstream tool names; nil keeps the stored
	// set on update and starts empty on create, and a non-nil empty slice clears.
	PinnedTools []string
}

// ApplyImport writes the plan in one write transaction, in dependency order:
// secrets, registry credentials, servers, tool settings, presets, profiles,
// clients, and settings. Any failed write rolls back every write of the
// plan. An update of a missing row or an insert that collides with a row
// created after the plan returns ErrImportConflict, and so does a new
// profile or client whose name a row created after the plan holds, or a
// spec that references a secret deleted after the plan. The settings cache
// changes only after the commit.
func (s *Store) ApplyImport(ctx context.Context, p ImportPlan) error {
	if len(p.Secrets) > 0 && s.KeyMismatch() {
		return ErrKeyMismatch
	}
	s.settingsWriteMu.Lock()
	defer s.settingsWriteMu.Unlock()
	// tx holds the write transaction for every write of the plan.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin import: %w", err)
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
	// now holds the write time in Unix milliseconds.
	now := nowMillis()
	if err := s.importSecrets(ctx, q, p.Secrets, now); err != nil {
		return err
	}
	if err := importRegistries(ctx, q, p.Registries, now); err != nil {
		return err
	}
	if err := importServers(ctx, q, p.Servers, now); err != nil {
		return err
	}
	// t holds one tool settings row.
	for _, t := range p.ToolSettings {
		// flag holds the SQLite integer flag.
		var flag int64
		if t.Enabled {
			flag = 1
		}
		if err := q.UpsertToolSettings(ctx, db.UpsertToolSettingsParams{
			ServerID: t.ServerID, ToolName: t.ToolName, Enabled: flag,
			Alias: t.Alias, Description: t.Description, DescriptionMode: t.DescriptionMode,
		}); err != nil {
			return importWriteError("tool "+t.ToolName, err)
		}
	}
	if err := importPresets(ctx, q, p.Presets, now); err != nil {
		return err
	}
	if err := importProfiles(ctx, q, p.Profiles, now); err != nil {
		return err
	}
	if err := importClients(ctx, q, p.Clients, now); err != nil {
		return err
	}
	// key holds one setting key, in sorted order for a stable write order.
	for _, key := range slices.Sorted(maps.Keys(p.Settings)) {
		if err := q.UpsertSetting(ctx, db.UpsertSettingParams{Key: key, Value: p.Settings[key]}); err != nil {
			return fmt.Errorf("write setting %q: %w", key, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit import: %w", err)
	}
	done = true
	s.cacheSettings(p.Settings)
	return nil
}

// nameFree returns ErrImportConflict when count finds a row with the name of
// an item that the plan creates.
func nameFree(item string, count func() (int64, error)) error {
	// n holds the rows with the name.
	n, err := count()
	if err != nil {
		return fmt.Errorf("import %s: %w", item, err)
	}
	if n > 0 {
		return fmt.Errorf("%w: %s", ErrImportConflict, item)
	}
	return nil
}

// importWriteError maps a constraint failure of an import write to
// ErrImportConflict, because the plan checked names and references before
// the transaction; other errors keep their cause.
func importWriteError(item string, err error) error {
	// msg holds the lower-case error text for the constraint check.
	msg := strings.ToLower(err.Error())
	if errors.Is(err, sql.ErrNoRows) || strings.Contains(msg, "unique") || strings.Contains(msg, "foreign key") {
		return fmt.Errorf("%w: %s", ErrImportConflict, item)
	}
	return fmt.Errorf("import %s: %w", item, err)
}

// checkRows returns ErrImportConflict when an update changed no row.
func checkRows(item string, rows int64, err error) error {
	if err != nil {
		return importWriteError(item, err)
	}
	if rows == 0 {
		return fmt.Errorf("%w: %s", ErrImportConflict, item)
	}
	return nil
}

// importSecrets encrypts and inserts the new secrets through q.
func (s *Store) importSecrets(ctx context.Context, q *db.Queries, secrets []ImportSecret, now int64) error {
	// sec holds one secret to create.
	for _, sec := range secrets {
		// sealed and nonce hold the encrypted value with the ID as AAD.
		sealed, nonce, err := sealSplit(s.masterKey, sec.ID, sec.Value)
		if err != nil {
			return err
		}
		if err := q.InsertSecret(ctx, db.InsertSecretParams{
			ID: sec.ID, Name: sec.Name, Ciphertext: sealed, Nonce: nonce, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return importWriteError("secret "+sec.Name, err)
		}
	}
	return nil
}

// importRegistries inserts or updates the registry credentials through q.
func importRegistries(ctx context.Context, q *db.Queries, regs []ImportRegistry, now int64) error {
	// r holds one credential to write.
	for _, r := range regs {
		// item names the credential in errors.
		item := "registry credential " + r.Registry
		if r.Create {
			if err := q.InsertRegistryCredential(ctx, db.InsertRegistryCredentialParams{
				ID: r.ID, Registry: r.Registry, Username: r.Username, SecretID: r.SecretID, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return importWriteError(item, err)
			}
			continue
		}
		// rows holds the updated row count.
		rows, err := q.UpdateRegistryCredential(ctx, db.UpdateRegistryCredentialParams{
			Registry: r.Registry, Username: r.Username, SecretID: r.SecretID, UpdatedAt: now, ID: r.ID,
		})
		if err := checkRows(item, rows, err); err != nil {
			return err
		}
	}
	return nil
}

// importServers inserts or updates the servers through q. An update
// compares the stored spec inside the transaction and increases the
// revision only when the spec JSON differs, as UpdateServer does.
func importServers(ctx context.Context, q *db.Queries, servers []ImportServer, now int64) error {
	// sv holds one server to write.
	for _, sv := range servers {
		// item names the server in errors.
		item := "server " + sv.Slug
		// id holds one referenced secret, which a delete after the plan can remove.
		for _, id := range sv.SecretIDs {
			if id == "" {
				continue
			}
			if _, err := q.GetSecretByID(ctx, id); err != nil {
				return importWriteError(item+" secret", err)
			}
		}
		// enabled holds the SQLite integer flag.
		var enabled int64
		if sv.Enabled {
			enabled = 1
		}
		if sv.Create {
			if err := q.CreateServer(ctx, db.CreateServerParams{
				ID: sv.ID, Slug: sv.Slug, DisplayName: sv.DisplayName, Description: sv.Description,
				Icon: sv.Icon, Kind: sv.Kind, Enabled: enabled, Spec: sv.Spec,
				CallTimeoutMs: sv.CallTimeoutMs, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return importWriteError(item, err)
			}
			continue
		}
		// cur holds the stored row for the spec comparison.
		cur, err := q.GetServerByID(ctx, sv.ID)
		if err != nil {
			return importWriteError(item, err)
		}
		// rows holds the updated row count.
		var rows int64
		if cur.Spec != sv.Spec {
			rows, err = q.UpdateServerSpec(ctx, db.UpdateServerSpecParams{
				DisplayName: sv.DisplayName, Description: sv.Description, Icon: sv.Icon, Kind: sv.Kind,
				Enabled: enabled, Spec: sv.Spec, CallTimeoutMs: sv.CallTimeoutMs, UpdatedAt: now, ID: sv.ID,
			})
		} else {
			rows, err = q.UpdateServerFields(ctx, db.UpdateServerFieldsParams{
				DisplayName: sv.DisplayName, Description: sv.Description, Icon: sv.Icon,
				Enabled: enabled, CallTimeoutMs: sv.CallTimeoutMs, UpdatedAt: now, ID: sv.ID,
			})
		}
		if err := checkRows(item, rows, err); err != nil {
			return err
		}
	}
	return nil
}

// importPresets inserts or updates the tool presets through q.
func importPresets(ctx context.Context, q *db.Queries, presets []ImportPreset, now int64) error {
	// p holds one preset to write.
	for _, p := range presets {
		// item names the preset in errors.
		item := "preset " + p.Name
		if p.Create {
			if err := q.InsertToolPreset(ctx, db.InsertToolPresetParams{
				ID: p.ID, ServerID: p.ServerID, ToolName: p.ToolName, Name: p.Name,
				Description: p.Description, Arguments: p.Arguments, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return importWriteError(item, err)
			}
			continue
		}
		// rows holds the updated row count.
		rows, err := q.UpdateToolPreset(ctx, db.UpdateToolPresetParams{
			ToolName: p.ToolName, Name: p.Name, Description: p.Description, Arguments: p.Arguments,
			UpdatedAt: now, ID: p.ID, ServerID: p.ServerID,
		})
		if err := checkRows(item, rows, err); err != nil {
			return err
		}
	}
	return nil
}

// importProfiles inserts or updates the profiles and replaces their rules through q.
func importProfiles(ctx context.Context, q *db.Queries, profiles []ImportProfile, now int64) error {
	// p holds one profile to write.
	for _, p := range profiles {
		// item names the profile in errors.
		item := "profile " + p.Name
		if p.Create {
			// Profile names have no unique index, so a profile created after the plan is found by name.
			if err := nameFree(item, func() (int64, error) { return q.CountProfilesByName(ctx, p.Name) }); err != nil {
				return err
			}
			if err := q.CreateProfile(ctx, db.CreateProfileParams{
				ID: p.ID, Name: p.Name, Description: p.Description, SignalboxTools: p.SignalboxTools, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return importWriteError(item, err)
			}
		} else {
			// rows holds the updated row count.
			rows, err := q.UpdateProfile(ctx, db.UpdateProfileParams{
				Name: p.Name, Description: p.Description, SignalboxTools: p.SignalboxTools, UpdatedAt: now, ID: p.ID,
			})
			if err := checkRows(item, rows, err); err != nil {
				return err
			}
		}
		if err := replaceRules(ctx, q, p.ID, p.Rules); err != nil {
			return importWriteError(item, err)
		}
	}
	return nil
}

// importClients inserts clients without a token or updates them through q.
func importClients(ctx context.Context, q *db.Queries, clients []ImportClient, now int64) error {
	// c holds one client to write.
	for _, c := range clients {
		// item names the client in errors.
		item := "client " + c.Name
		if c.Create {
			// Client names have no unique index, so a client created after the plan is found by name.
			if err := nameFree(item, func() (int64, error) { return q.CountClientsByName(ctx, c.Name) }); err != nil {
				return err
			}
			// exposure holds the new client's exposure mode.
			exposure := c.Exposure
			if exposure == "" {
				exposure = "auto"
			}
			if err := q.CreateClient(ctx, db.CreateClientParams{
				ID: c.ID, Name: c.Name, Description: c.Description, ProfileID: c.ProfileID, Exposure: exposure,
				PinnedTools: encodePinnedTools(c.PinnedTools), CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return importWriteError(item, err)
			}
			continue
		}
		// cur holds the stored client whose exposure the update keeps when exposure is empty.
		cur, err := q.GetClientByID(ctx, c.ID)
		if err != nil {
			return checkRows(item, 0, err)
		}
		// exposure holds the client's exposure mode after the update.
		exposure := c.Exposure
		if exposure == "" {
			exposure = cur.Exposure
		}
		// pinnedTools keeps the stored pinned tools when the import omits them.
		pinnedTools := cur.PinnedTools
		if c.PinnedTools != nil {
			pinnedTools = encodePinnedTools(c.PinnedTools)
		}
		// rows holds the updated row count.
		rows, err := q.UpdateClient(ctx, db.UpdateClientParams{
			Name: c.Name, Description: c.Description, ProfileID: c.ProfileID, Exposure: exposure,
			PinnedTools: pinnedTools, UpdatedAt: now, ID: c.ID,
		})
		if err := checkRows(item, rows, err); err != nil {
			return err
		}
	}
	return nil
}
