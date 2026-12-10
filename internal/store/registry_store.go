// Registry credential reads and writes for the admin API and the image pull.
// A credential names a registry host, a username, and the secret that holds
// the password, so the password stays in the vault.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/oklog/ulid/v2"

	"signalbox/internal/store/db"
)

// Registry credential errors.
var (
	// ErrRegistryTaken reports a second credential for the same registry.
	ErrRegistryTaken = errors.New("registry credential already exists")
	// ErrSecretInRegistry reports a delete of a secret that a registry credential references.
	ErrSecretInRegistry = errors.New("secret is used by a registry credential")
	// ErrRegistrySecretMissing reports a credential that names an unknown secret.
	ErrRegistrySecretMissing = errors.New("registry credential secret not found")
)

// RegistryCredentialParams is the writable part of a registry credential.
type RegistryCredentialParams struct {
	// Registry is the registry host, with an optional port.
	Registry string
	// Username is the registry user name.
	Username string
	// SecretID is the secret that holds the password.
	SecretID string
}

// registryWriteError maps a constraint failure of a credential write to a store error.
func registryWriteError(err error) error {
	switch {
	case isUniqueViolation(err):
		return ErrRegistryTaken
	case strings.Contains(strings.ToLower(err.Error()), "foreign key"):
		return ErrRegistrySecretMissing
	}
	return fmt.Errorf("write registry credential: %w", err)
}

// ListRegistryCredentials returns all credentials ordered by registry.
func (s *Store) ListRegistryCredentials(ctx context.Context) ([]db.RegistryCredential, error) {
	return s.reads.ListRegistryCredentials(ctx)
}

// GetRegistryCredential returns one credential by ID, or sql.ErrNoRows.
func (s *Store) GetRegistryCredential(ctx context.Context, id string) (db.RegistryCredential, error) {
	return s.reads.GetRegistryCredential(ctx, id)
}

// GetRegistryCredentialByRegistry returns the credential of one registry
// host, or sql.ErrNoRows when the host has none.
func (s *Store) GetRegistryCredentialByRegistry(ctx context.Context, registry string) (db.RegistryCredential, error) {
	return s.reads.GetRegistryCredentialByRegistry(ctx, registry)
}

// CreateRegistryCredential stores a credential and returns its new ID.
func (s *Store) CreateRegistryCredential(ctx context.Context, p RegistryCredentialParams) (string, error) {
	// id holds the new credential ULID.
	id := ulid.Make().String()
	// now holds the creation time in Unix milliseconds.
	now := nowMillis()
	if err := s.writes.InsertRegistryCredential(ctx, db.InsertRegistryCredentialParams{
		ID: id, Registry: p.Registry, Username: p.Username, SecretID: p.SecretID, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return "", registryWriteError(err)
	}
	return id, nil
}

// UpdateRegistryCredential replaces the fields of one credential; an unknown ID returns sql.ErrNoRows.
func (s *Store) UpdateRegistryCredential(ctx context.Context, id string, p RegistryCredentialParams) error {
	// rows holds the number of updated credential rows.
	rows, err := s.writes.UpdateRegistryCredential(ctx, db.UpdateRegistryCredentialParams{
		Registry: p.Registry, Username: p.Username, SecretID: p.SecretID, UpdatedAt: nowMillis(), ID: id,
	})
	if err != nil {
		return registryWriteError(err)
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteRegistryCredential removes one credential; an unknown ID returns sql.ErrNoRows.
func (s *Store) DeleteRegistryCredential(ctx context.Context, id string) error {
	// rows holds the number of deleted credential rows.
	rows, err := s.writes.DeleteRegistryCredential(ctx, id)
	if err != nil {
		return fmt.Errorf("delete registry credential: %w", err)
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}
