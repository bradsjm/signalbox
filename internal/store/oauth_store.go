package store

import (
	"context"
	"fmt"

	"signalbox/internal/store/db"
)

// oauthAAD returns the additional authenticated data that binds an OAuth
// state ciphertext to its server, so a row copied to another server does not
// decrypt.
func oauthAAD(serverID string) string {
	return "oauth:" + serverID
}

// SaveOAuthState encrypts the upstream OAuth state of one server (client
// registration and token, TDS 5.3.6) with the master key and stores it,
// replacing an earlier state. The caller must never log state.
func (s *Store) SaveOAuthState(ctx context.Context, serverID string, state []byte) error {
	if s.KeyMismatch() {
		return ErrKeyMismatch
	}
	// sealed and nonce hold the encrypted state.
	sealed, nonce, err := sealSplit(s.masterKey, oauthAAD(serverID), string(state))
	if err != nil {
		return err
	}
	if err := s.writes.UpsertServerOAuth(ctx, db.UpsertServerOAuthParams{
		ServerID: serverID, Ciphertext: sealed, Nonce: nonce, UpdatedAt: nowMillis(),
	}); err != nil {
		return fmt.Errorf("save oauth state: %w", err)
	}
	return nil
}

// LoadOAuthState decrypts the stored upstream OAuth state of one server. It
// returns an error that wraps sql.ErrNoRows when the server has no state.
func (s *Store) LoadOAuthState(ctx context.Context, serverID string) ([]byte, error) {
	if s.KeyMismatch() {
		return nil, ErrKeyMismatch
	}
	// row holds the stored ciphertext and nonce.
	row, err := s.reads.GetServerOAuth(ctx, serverID)
	if err != nil {
		return nil, fmt.Errorf("load oauth state: %w", err)
	}
	// GCM panics on another nonce length, so a damaged row fails as an error.
	if len(row.Nonce) != 12 {
		return nil, fmt.Errorf("load oauth state: invalid nonce")
	}
	// plain holds the decrypted state JSON.
	plain, err := openSplit(s.masterKey, oauthAAD(serverID), row.Ciphertext, row.Nonce)
	if err != nil {
		return nil, err
	}
	return []byte(plain), nil
}

// DeleteOAuthState removes the stored upstream OAuth state of one server; a
// server without state is not an error.
func (s *Store) DeleteOAuthState(ctx context.Context, serverID string) error {
	if err := s.writes.DeleteServerOAuth(ctx, serverID); err != nil {
		return fmt.Errorf("delete oauth state: %w", err)
	}
	return nil
}

// OAuthUpdatedTimes maps each server ID with a stored OAuth state to the time
// of its last save in Unix milliseconds. It reads no ciphertext.
func (s *Store) OAuthUpdatedTimes(ctx context.Context) (map[string]int64, error) {
	// rows holds the server IDs and save times.
	rows, err := s.reads.ListServerOAuthTimes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list oauth states: %w", err)
	}
	// out holds the save time per server.
	out := make(map[string]int64, len(rows))
	// r holds one row.
	for _, r := range rows {
		out[r.ServerID] = r.UpdatedAt
	}
	return out, nil
}
