// Admin user, session, activity event, client, and profile writes for the
// admin API. sqlc generates the query layer in db; this file adds the
// first-admin guard, the built-in client guard, and the profile plus rules
// transactions.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/oklog/ulid/v2"

	"signalbox/internal/store/db"
)

// Setting keys written by the admin API.
const (
	// SettingPublicURL holds the public base URL chosen at setup.
	SettingPublicURL = "public_url"
	// SettingPayloadCapture holds "true" when call payload capture is on.
	SettingPayloadCapture = "payload_capture"
	// SettingMetricsEnabled holds "true" when the /metrics endpoint is on.
	SettingMetricsEnabled = "metrics_enabled"
)

// ErrAdminExists reports that first-run setup already created an admin user.
var ErrAdminExists = errors.New("store: admin user already exists")

// ErrBuiltInClient reports an attempt to delete the built-in anonymous client.
var ErrBuiltInClient = errors.New("store: built-in client cannot be deleted")

// CreateFirstAdmin inserts the admin user only while no admin exists, in one
// write transaction, so two concurrent setups cannot both succeed. A
// non-empty publicURL is stored in the same transaction, so a failed write
// leaves no admin without its URL. It reports ErrAdminExists when an admin
// is already present.
func (s *Store) CreateFirstAdmin(ctx context.Context, passwordHash []byte, publicURL string) error {
	s.settingsWriteMu.Lock()
	defer s.settingsWriteMu.Unlock()
	// tx holds the write transaction for the count and the insert.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin create admin: %w", err)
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
	// count holds the number of existing admin users.
	count, err := q.CountAdminUsers(ctx)
	if err != nil {
		return fmt.Errorf("count admin users: %w", err)
	}
	if count > 0 {
		return ErrAdminExists
	}
	// now holds the creation time in Unix milliseconds.
	now := nowMillis()
	if err := q.InsertAdminUser(ctx, db.InsertAdminUserParams{
		ID: ulid.Make().String(), PasswordHash: passwordHash, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return fmt.Errorf("insert admin user: %w", err)
	}
	if publicURL != "" {
		if err := q.UpsertSetting(ctx, db.UpsertSettingParams{Key: SettingPublicURL, Value: publicURL}); err != nil {
			return fmt.Errorf("store public url: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create admin: %w", err)
	}
	done = true
	if publicURL != "" {
		s.cacheSettings(map[string]string{SettingPublicURL: publicURL})
	}
	return nil
}

// GetAdminUser returns the admin user, or sql.ErrNoRows before setup.
func (s *Store) GetAdminUser(ctx context.Context) (db.AdminUser, error) {
	return s.reads.GetAdminUser(ctx)
}

// CreateAdminSession stores one session under the SHA-256 hex of its cookie
// value, so the database never holds a usable session ID.
func (s *Store) CreateAdminSession(ctx context.Context, idHash, adminUserID string, expires time.Time) error {
	return s.writes.InsertAdminSession(ctx, db.InsertAdminSessionParams{
		ID: idHash, AdminUserID: adminUserID, CreatedAt: nowMillis(), ExpiresAt: expires.UnixMilli(),
	})
}

// GetAdminSession returns one session that is neither revoked nor expired,
// or sql.ErrNoRows.
func (s *Store) GetAdminSession(ctx context.Context, idHash string) (db.AdminSession, error) {
	return s.reads.GetValidAdminSession(ctx, db.GetValidAdminSessionParams{ID: idHash, ExpiresAt: nowMillis()})
}

// RevokeAdminSession marks one session revoked.
func (s *Store) RevokeAdminSession(ctx context.Context, idHash string) error {
	return s.writes.RevokeAdminSession(ctx, db.RevokeAdminSessionParams{
		RevokedAt: sql.NullInt64{Int64: nowMillis(), Valid: true}, ID: idHash,
	})
}

// ChangeAdminPassword stores the new password hash and revokes every other
// live session of the admin in one transaction, so a failed write leaves
// the old password and every session in place. The session keepHash stays.
func (s *Store) ChangeAdminPassword(ctx context.Context, adminID string, passwordHash []byte, keepHash string) error {
	// tx holds the write transaction for the hash update and the revocation.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin change password: %w", err)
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
	// now holds the change time in Unix milliseconds.
	now := nowMillis()
	if err := q.UpdateAdminPassword(ctx, db.UpdateAdminPasswordParams{PasswordHash: passwordHash, UpdatedAt: now, ID: adminID}); err != nil {
		return fmt.Errorf("update admin password: %w", err)
	}
	if err := q.RevokeOtherAdminSessions(ctx, db.RevokeOtherAdminSessionsParams{
		RevokedAt: sql.NullInt64{Int64: now, Valid: true}, AdminUserID: adminID, ID: keepHash,
	}); err != nil {
		return fmt.Errorf("revoke other sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit change password: %w", err)
	}
	done = true
	return nil
}

// ActivityEvent is one admin or system event for the activity log.
type ActivityEvent struct {
	// Actor is admin, system, or client.
	Actor string
	// Type is the dotted event type, for example server.created.
	Type string
	// SubjectType names the kind of the subject, for example server.
	SubjectType string
	// SubjectID is the ID of the subject row.
	SubjectID string
	// Summary is a short sentence without secret values.
	Summary string
}

// InsertActivityEvent stores one activity event with the current time and
// returns its ID and the stored time, which has millisecond precision.
func (s *Store) InsertActivityEvent(ctx context.Context, ev ActivityEvent) (id string, at time.Time, err error) {
	// ts holds the event time in Unix milliseconds.
	ts := nowMillis()
	id = ulid.Make().String()
	if err = s.writes.InsertActivityEvent(ctx, db.InsertActivityEventParams{
		ID: id, Ts: ts, Actor: ev.Actor, Type: ev.Type,
		SubjectType: ev.SubjectType, SubjectID: ev.SubjectID, Summary: ev.Summary,
	}); err != nil {
		return "", time.Time{}, err
	}
	return id, time.UnixMilli(ts), nil
}

// UpdateClientSeen stores the last seen time, agent label, source IP, and
// protocol version of one client.
func (s *Store) UpdateClientSeen(ctx context.Context, id string, lastSeen time.Time, agentName, agentVersion, era, sourceIP, protocolVersion string) error {
	return s.writes.UpdateClientSeen(ctx, db.UpdateClientSeenParams{
		LastSeenAt: sql.NullInt64{Int64: lastSeen.UnixMilli(), Valid: true},
		AgentName:  agentName, AgentVersion: agentVersion, Era: era,
		SourceIp: sourceIP, ProtocolVersion: protocolVersion, ID: id,
	})
}

// ListSeenClients returns the clients that have a stored last seen time.
func (s *Store) ListSeenClients(ctx context.Context) ([]db.Client, error) {
	return s.reads.ListSeenClients(ctx)
}

// GetClient returns one client row by ID.
func (s *Store) GetClient(ctx context.Context, id string) (db.Client, error) {
	return s.reads.GetClientByID(ctx, id)
}

// UpdateClient writes the editable client fields, keeps the stored exposure
// and pinned tools, and returns the profile ID that the write replaced. The
// read and the write share one transaction, so the returned profile is the one
// this write changed, even when other client writes run at the same time. A
// missing client returns sql.ErrNoRows.
func (s *Store) UpdateClient(ctx context.Context, id, name, description, profileID string) (string, error) {
	// previousProfile identifies the profile replaced by this update.
	previousProfile, _, err := s.UpdateClientWithExposure(ctx, id, name, description, profileID, "")
	return previousProfile, err
}

// UpdateClientWithExposure writes the editable client fields, keeps the stored
// pinned tools, and returns the profile ID and exposure that the write
// replaced. An empty exposure keeps the stored value. The read and the write
// share one transaction, so the returned values are the ones this write
// changed, even when other client writes run at the same time. A missing
// client returns sql.ErrNoRows.
func (s *Store) UpdateClientWithExposure(ctx context.Context, id, name, description, profileID, exposure string) (string, string, error) {
	previousProfile, previousExposure, _, err := s.UpdateClientWithExposureAndPins(ctx, id, name, description, profileID, exposure, nil)
	return previousProfile, previousExposure, err
}

// UpdateClientWithExposureAndPins writes the editable client fields and returns
// the profile ID, exposure, and pinned tools that the write replaced. An empty
// exposure keeps the stored value; nil pinnedTools keeps the stored set, and a
// non-nil slice replaces it, with an empty slice clearing it. The read and the
// write share one transaction, so the returned values are the ones this write
// changed, even when other client writes run at the same time. A missing
// client returns sql.ErrNoRows.
func (s *Store) UpdateClientWithExposureAndPins(ctx context.Context, id, name, description, profileID, exposure string, pinnedTools []string) (string, string, []string, error) {
	// tx holds the write transaction for the read and the update.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return "", "", nil, fmt.Errorf("begin update client: %w", err)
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
	// cur holds the client row before the update.
	cur, err := q.GetClientByID(ctx, id)
	if err != nil {
		return "", "", nil, err
	}
	// nextExposure keeps the stored exposure when exposure is empty.
	nextExposure := exposure
	if nextExposure == "" {
		nextExposure = cur.Exposure
	}
	// nextPins keeps the stored pinned tools when pinnedTools is nil.
	nextPins := cur.PinnedTools
	if pinnedTools != nil {
		nextPins = encodePinnedTools(pinnedTools)
	}
	if _, err := q.UpdateClient(ctx, db.UpdateClientParams{
		Name: name, Description: description, ProfileID: profileID, Exposure: nextExposure,
		PinnedTools: nextPins, UpdatedAt: nowMillis(), ID: id,
	}); err != nil {
		return "", "", nil, err
	}
	if err := tx.Commit(); err != nil {
		return "", "", nil, fmt.Errorf("commit update client: %w", err)
	}
	done = true
	return cur.ProfileID, cur.Exposure, ParsePinnedTools(cur.PinnedTools), nil
}

// SetClientToken replaces the token hash and prefix of one client, which
// revokes the previous token.
func (s *Store) SetClientToken(ctx context.Context, id string, tokenHash []byte, tokenPrefix string) error {
	// rows holds the affected row count; zero means the client is missing.
	rows, err := s.writes.UpdateClientToken(ctx, db.UpdateClientTokenParams{
		TokenHash: tokenHash, TokenPrefix: tokenPrefix, UpdatedAt: nowMillis(), ID: id,
	})
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteClient removes one client. The built-in anonymous client cannot be
// deleted and reports ErrBuiltInClient.
func (s *Store) DeleteClient(ctx context.Context, id string) error {
	if id == "anonymous" {
		return fmt.Errorf("%w: %q", ErrBuiltInClient, id)
	}

	// rows holds the affected row count; zero means the client is missing.
	rows, err := s.writes.DeleteClient(ctx, id)
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SaveProfile creates or updates one profile with its Signalbox tools level
// and replaces its rules in one transaction, so a failed rule insert leaves no
// half-written profile. An update of an unknown ID reports sql.ErrNoRows.
func (s *Store) SaveProfile(ctx context.Context, id, name, description, signalboxTools string, create bool, rules []ProfileRuleInput) error {
	// tx holds the write transaction for the profile row and its rules.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save profile: %w", err)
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
	if create {
		if err := q.CreateProfile(ctx, db.CreateProfileParams{
			ID: id, Name: name, Description: description, SignalboxTools: signalboxTools, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("create profile: %w", err)
		}
	} else {
		// affected holds the updated row count; zero means the profile is missing.
		affected, err := q.UpdateProfile(ctx, db.UpdateProfileParams{
			Name: name, Description: description, SignalboxTools: signalboxTools, UpdatedAt: now, ID: id,
		})
		if err != nil {
			return fmt.Errorf("update profile: %w", err)
		}
		if affected == 0 {
			return sql.ErrNoRows
		}
	}
	if err := replaceRules(ctx, q, id, rules); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save profile: %w", err)
	}
	done = true
	return nil
}
