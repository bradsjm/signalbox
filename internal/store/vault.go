package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"signalbox/internal/store/db"
)

// Vault errors.
var (
	// ErrKeyMismatch reports that the master key does not decrypt stored secrets.
	ErrKeyMismatch = errors.New("master key does not match stored secrets")
	// ErrSecretNameTaken reports a duplicate secret name.
	ErrSecretNameTaken = errors.New("secret name already taken")
	// ErrNotFound reports an unknown secret id.
	ErrNotFound = errors.New("secret not found")
	// ErrSecretInUse reports a delete of a secret that a server spec references.
	ErrSecretInUse = errors.New("secret is used by a server")
)

// masterKeyEnv is the environment variable that overrides the key file.
const masterKeyEnv = "SIGNALBOX_MASTER_KEY"

// vaultCheckAAD binds the vault check value to the vault, not to a secret.
const vaultCheckAAD = "signalbox-vault-check"

// vaultCheckPlaintext is the fixed constant stored encrypted as vault_check.
const vaultCheckPlaintext = "signalbox-vault-ok"

// keyFileName is the master key file inside the data directory.
const keyFileName = "master.key"

// SecretMeta describes a secret without its value.
type SecretMeta struct {
	// ID is the secret ULID.
	ID string
	// Name is the unique secret name.
	Name string
	// CreatedAt is the creation time in Unix milliseconds.
	CreatedAt int64
	// UpdatedAt is the last value or rename time in Unix milliseconds.
	UpdatedAt int64
}

// loadMasterKey returns the 32-byte master key from the environment or the
// key file, creating the file with mode 0600 on first boot.
func loadMasterKey(dataDir string) ([32]byte, error) {
	// key holds the returned master key bytes.
	var key [32]byte
	// raw holds the environment value; an empty value counts as unset (TDS 9.4).
	if raw := strings.TrimSpace(os.Getenv(masterKeyEnv)); raw != "" {
		// decoded holds the base64-decoded environment key.
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
		if err != nil {
			return key, fmt.Errorf("decode %s: %w", masterKeyEnv, err)
		}
		if len(decoded) != 32 {
			return key, fmt.Errorf("decode %s: need exactly 32 bytes, got %d", masterKeyEnv, len(decoded))
		}
		copy(key[:], decoded)
		return key, nil
	}
	// path holds the master key file location inside the data directory.
	path := filepath.Join(dataDir, keyFileName)
	// raw holds the raw file content when the file exists.
	raw, err := os.ReadFile(path)
	if err == nil {
		// decoded holds the base64-decoded file key.
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil {
			return key, fmt.Errorf("decode %s: %w", path, err)
		}
		if len(decoded) != 32 {
			return key, fmt.Errorf("decode %s: need exactly 32 bytes, got %d", path, len(decoded))
		}
		copy(key[:], decoded)
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return key, fmt.Errorf("read %s: %w", path, err)
	}
	// fresh holds the randomly generated first-boot key.
	var fresh [32]byte
	if _, err := rand.Read(fresh[:]); err != nil {
		return key, fmt.Errorf("generate master key: %w", err)
	}
	// encoded holds the base64 first-boot key for the file.
	encoded := base64.StdEncoding.EncodeToString(fresh[:])
	// Write the fresh key with owner-only permissions.
	if err := os.WriteFile(path, []byte(encoded), 0o600); err != nil {
		return key, fmt.Errorf("write %s: %w", path, err)
	}
	return fresh, nil
}

// KeyMismatch reports whether the master key fails to decrypt stored secrets.
// The store still opens in that state; secret values stay unreadable.
func (s *Store) KeyMismatch() bool {
	return s.keyMismatch.Load()
}

// DeriveKey returns a 32-byte key derived from the master key with
// HKDF-SHA256 over info. The gateway uses it for the MRTR requestState HMAC
// so the state key never equals the vault encryption key. The HMAC state is
// ephemeral, so derivation works from the current master key even when
// KeyMismatch is true and stored secrets do not decrypt.
func (s *Store) DeriveKey(info string) ([]byte, error) {
	// key holds the derived 32-byte state key.
	key, err := hkdf.Key(sha256.New, s.masterKey[:], []byte("signalbox-state"), info, 32)
	if err != nil {
		return nil, err
	}
	return key, nil
}

// initVaultCheck writes the encrypted vault check on first boot and verifies
// it on later boots, recording a key mismatch instead of failing to open.
func (s *Store) initVaultCheck(ctx context.Context, masterKey [32]byte) error {
	// The active master key is kept for later secret calls.
	s.masterKey = masterKey
	// stored holds the persisted vault check value when present.
	stored, err := s.writes.GetSetting(ctx, SettingVaultCheck)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read vault check: %w", err)
		}
		// sealed holds the encrypted first-boot check value.
		sealed, err := seal(s.masterKey, vaultCheckAAD, []byte(vaultCheckPlaintext))
		if err != nil {
			return err
		}
		if err := s.setSetting(ctx, SettingVaultCheck, sealed); err != nil {
			return fmt.Errorf("write vault check: %w", err)
		}
		s.keyMismatch.Store(false)
		return nil
	}
	// opened holds the decrypted check value for the constant comparison.
	opened, err := open(s.masterKey, vaultCheckAAD, stored)
	if err != nil {
		s.keyMismatch.Store(true)
		return nil
	}
	s.keyMismatch.Store(string(opened) != vaultCheckPlaintext)
	return nil
}

// seal encrypts plaintext with AES-256-GCM, a fresh random nonce, and the
// given additional authenticated data, and returns base64 of nonce and bytes.
func seal(key [32]byte, aad string, plaintext []byte) (string, error) {
	// sealed holds the ciphertext and nonce from the split encryption.
	sealed, nonce, err := sealSplit(key, aad, string(plaintext))
	if err != nil {
		return "", err
	}
	// combined holds nonce followed by ciphertext for storage.
	combined := append(nonce, sealed...)
	return base64.StdEncoding.EncodeToString(combined), nil
}

// open decrypts a value produced by seal.
func open(key [32]byte, aad string, encoded string) ([]byte, error) {
	// raw holds the decoded nonce and ciphertext bytes.
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode secret: %w", err)
	}
	if len(raw) < 12 {
		return nil, fmt.Errorf("decode secret: value too short")
	}
	// plaintext holds the decrypted check value.
	plaintext, err := openSplit(key, aad, raw[12:], raw[:12])
	if err != nil {
		return nil, err
	}
	return []byte(plaintext), nil
}

// nowMillis returns the current time in Unix milliseconds.
func nowMillis() int64 {
	return time.Now().UnixMilli()
}

// CreateSecret encrypts value under a new id and stores it under name.
func (s *Store) CreateSecret(ctx context.Context, name, value string) (string, error) {
	// mismatch guards writes under a wrong master key.
	if s.KeyMismatch() {
		return "", ErrKeyMismatch
	}
	// id holds the fresh secret ULID used as encryption AAD.
	id := ulid.Make().String()
	// sealed holds the ciphertext and nonce for the new row.
	sealed, nonce, err := sealSplit(s.masterKey, id, value)
	if err != nil {
		return "", err
	}
	// now holds the creation time in Unix milliseconds.
	now := nowMillis()
	err = s.writes.InsertSecret(ctx, db.InsertSecretParams{
		ID:         id,
		Name:       name,
		Ciphertext: sealed,
		Nonce:      nonce,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return "", ErrSecretNameTaken
		}
		return "", fmt.Errorf("insert secret: %w", err)
	}
	return id, nil
}

// sealSplit encrypts value with the secret id as AAD and returns the
// ciphertext and nonce as separate blobs for the secrets table.
func sealSplit(key [32]byte, id, value string) ([]byte, []byte, error) {
	// block holds the AES-256 cipher for the master key.
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, nil, fmt.Errorf("create cipher: %w", err)
	}
	// gcm holds the GCM mode for authenticated encryption.
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, fmt.Errorf("create gcm: %w", err)
	}
	// nonce holds the fresh 96-bit value for this encryption.
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("generate nonce: %w", err)
	}
	// sealed holds the authenticated ciphertext.
	sealed := gcm.Seal(nil, nonce, []byte(value), []byte(id))
	return sealed, nonce, nil
}

// openSplit decrypts a ciphertext and nonce pair with the secret id as AAD.
func openSplit(key [32]byte, id string, ciphertext, nonce []byte) (string, error) {
	// block holds the AES-256 cipher for the master key.
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	// gcm holds the GCM mode for authenticated decryption.
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create gcm: %w", err)
	}
	// plaintext holds the decrypted secret value.
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(id))
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plaintext), nil
}

// UpdateSecretValue re-encrypts the secret with a fresh nonce.
func (s *Store) UpdateSecretValue(ctx context.Context, id, value string) error {
	// mismatch guards writes under a wrong master key.
	if s.KeyMismatch() {
		return ErrKeyMismatch
	}
	// sealed holds the re-encrypted value with a fresh nonce.
	sealed, nonce, err := sealSplit(s.masterKey, id, value)
	if err != nil {
		return err
	}
	// rows holds the number of updated secret rows.
	rows, err := s.writes.UpdateSecretValue(ctx, db.UpdateSecretValueParams{
		Ciphertext: sealed,
		Nonce:      nonce,
		UpdatedAt:  nowMillis(),
		ID:         id,
	})
	if err != nil {
		return fmt.Errorf("update secret: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// RenameSecret changes the secret name without touching its value.
func (s *Store) RenameSecret(ctx context.Context, id, name string) error {
	// rows holds the number of renamed secret rows.
	rows, err := s.writes.RenameSecret(ctx, db.RenameSecretParams{
		Name:      name,
		UpdatedAt: nowMillis(),
		ID:        id,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return ErrSecretNameTaken
		}
		return fmt.Errorf("rename secret: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSecret removes the secret record.
func (s *Store) DeleteSecret(ctx context.Context, id string) error {
	// rows holds the number of deleted secret rows.
	rows, err := s.writes.DeleteSecret(ctx, id)
	if err != nil {
		return fmt.Errorf("delete secret: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSecretUnused removes the secret unless a server spec references it.
// The reference scan and the delete run in one write transaction, so a
// concurrent server write cannot slip a reference in between. referenced
// reports whether one server spec JSON references the secret ID.
func (s *Store) DeleteSecretUnused(ctx context.Context, id string, referenced func(spec string) bool) error {
	// tx holds the write transaction for the scan and the delete.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete secret: %w", err)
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
	// servers holds every server row for the reference scan.
	servers, err := q.ListServers(ctx)
	if err != nil {
		return fmt.Errorf("list servers: %w", err)
	}
	// server holds one server row.
	for _, server := range servers {
		if referenced(server.Spec) {
			return ErrSecretInUse
		}
	}
	// rows holds the number of deleted secret rows.
	rows, err := q.DeleteSecret(ctx, id)
	if err != nil {
		return fmt.Errorf("delete secret: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete secret: %w", err)
	}
	done = true
	return nil
}

// ListSecrets returns metadata for all secrets, never their values.
func (s *Store) ListSecrets(ctx context.Context) ([]SecretMeta, error) {
	// rows holds the secret metadata rows without values.
	rows, err := s.reads.ListSecrets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}
	// metas holds the collected secret metadata.
	metas := make([]SecretMeta, 0, len(rows))
	// row holds one secret metadata row for conversion.
	for _, row := range rows {
		metas = append(metas, SecretMeta{
			ID:        row.ID,
			Name:      row.Name,
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
		})
	}
	return metas, nil
}

// RevealSecret decrypts the secret value for internal use only.
func (s *Store) RevealSecret(ctx context.Context, id string) (string, error) {
	// mismatch guards reads under a wrong master key.
	if s.KeyMismatch() {
		return "", ErrKeyMismatch
	}
	// row holds the stored ciphertext and nonce for the id.
	row, err := s.reads.GetSecretByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("read secret: %w", err)
	}
	// value holds the decrypted secret for the caller.
	value, err := openSplit(s.masterKey, id, row.Ciphertext, row.Nonce)
	if err != nil {
		return "", err
	}
	return value, nil
}

// isUniqueViolation reports whether err is a SQLite unique constraint failure.
func isUniqueViolation(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "unique")
}
