// Contract: the vault encrypts each secret value with AES-256-GCM under the
// master key, bound to the secret id as AAD, and never stores plaintext.
// Defect: a seal/decrypt mismatch (wrong AAD, wrong key handling, or a
// plaintext leak) would let round trips fail open or leak values.
// No stronger test covers this: no other test reads raw ciphertext bytes.
package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// openVaultTest opens a store in a temp dir with an isolated master key.
func openVaultTest(t *testing.T, ctx context.Context, key string) *Store {
	t.Helper()
	t.Setenv("SIGNALBOX_MASTER_KEY", key)
	st, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// freshKey returns a base64 std encoding of 32 random bytes.
func freshKey(t *testing.T) string {
	t.Helper()
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return base64.StdEncoding.EncodeToString(raw[:])
}

func TestVaultRoundTrip(t *testing.T) {
	ctx := context.Background()
	st := openVaultTest(t, ctx, freshKey(t))
	id, err := st.CreateSecret(ctx, "api-token", "s3cr3t-value")
	if err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}
	if id == "" {
		t.Fatal("CreateSecret returned an empty id")
	}
	got, err := st.RevealSecret(ctx, id)
	if err != nil {
		t.Fatalf("RevealSecret: %v", err)
	}
	if got != "s3cr3t-value" {
		t.Fatalf("RevealSecret = %q, want %q", got, "s3cr3t-value")
	}
	if err := st.UpdateSecretValue(ctx, id, "new-value"); err != nil {
		t.Fatalf("UpdateSecretValue: %v", err)
	}
	got, err = st.RevealSecret(ctx, id)
	if err != nil {
		t.Fatalf("RevealSecret after update: %v", err)
	}
	if got != "new-value" {
		t.Fatalf("RevealSecret after update = %q, want %q", got, "new-value")
	}
	if err := st.RenameSecret(ctx, id, "renamed"); err != nil {
		t.Fatalf("RenameSecret: %v", err)
	}
	metas, err := st.ListSecrets(ctx)
	if err != nil {
		t.Fatalf("ListSecrets: %v", err)
	}
	if len(metas) != 1 || metas[0].Name != "renamed" || metas[0].ID != id {
		t.Fatalf("ListSecrets = %+v, want one renamed entry", metas)
	}
	if metas[0].CreatedAt == 0 || metas[0].UpdatedAt == 0 {
		t.Fatalf("ListSecrets timestamps unset: %+v", metas[0])
	}
	if err := st.DeleteSecretUnused(ctx, id, func(string) bool { return false }); err != nil {
		t.Fatalf("DeleteSecretUnused: %v", err)
	}
	if _, err := st.RevealSecret(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RevealSecret after delete = %v, want ErrNotFound", err)
	}
}

func TestVaultDuplicateAndUnknown(t *testing.T) {
	ctx := context.Background()
	st := openVaultTest(t, ctx, freshKey(t))
	if _, err := st.CreateSecret(ctx, "dup", "v1"); err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}
	if _, err := st.CreateSecret(ctx, "dup", "v2"); !errors.Is(err, ErrSecretNameTaken) {
		t.Fatalf("second CreateSecret = %v, want ErrSecretNameTaken", err)
	}
	id, err := st.CreateSecret(ctx, "other", "v")
	if err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}
	if err := st.RenameSecret(ctx, id, "dup"); !errors.Is(err, ErrSecretNameTaken) {
		t.Fatalf("RenameSecret to taken name = %v, want ErrSecretNameTaken", err)
	}
	for name, err := range map[string]error{
		"update": st.UpdateSecretValue(ctx, "no-such-id", "v"),
		"rename": st.RenameSecret(ctx, "no-such-id", "n"),
		"delete": st.DeleteSecretUnused(ctx, "no-such-id", func(string) bool { return false }),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s unknown id = %v, want ErrNotFound", name, err)
		}
	}
	if _, err := st.RevealSecret(ctx, "no-such-id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RevealSecret unknown id = %v, want ErrNotFound", err)
	}
}

func TestVaultAADBinding(t *testing.T) {
	ctx := context.Background()
	st := openVaultTest(t, ctx, freshKey(t))
	id, err := st.CreateSecret(ctx, "bound", "bound-value")
	if err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}
	var ciphertext, nonce []byte
	row := st.writeDB.QueryRowContext(ctx, "SELECT ciphertext, nonce FROM secrets WHERE id = ?", id)
	if err := row.Scan(&ciphertext, &nonce); err != nil {
		t.Fatalf("read raw secret: %v", err)
	}
	other := "copied-id"
	if _, err := st.writeDB.ExecContext(ctx,
		"INSERT INTO secrets (id, name, ciphertext, nonce, created_at, updated_at) VALUES (?, ?, ?, ?, 1, 1)",
		other, "copied", ciphertext, nonce); err != nil {
		t.Fatalf("copy ciphertext: %v", err)
	}
	got, err := st.RevealSecret(ctx, other)
	if err == nil || got == "bound-value" {
		t.Fatalf("RevealSecret with copied bytes = (%q, %v), want an error", got, err)
	}
}

func TestVaultWrongMasterKey(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	origKey := freshKey(t)
	t.Setenv("SIGNALBOX_MASTER_KEY", origKey)
	first, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	id, err := first.CreateSecret(ctx, "k", "v")
	if err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	t.Setenv("SIGNALBOX_MASTER_KEY", freshKey(t))
	second, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("reopen with a different key: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	if !second.KeyMismatch() {
		t.Fatal("KeyMismatch = false, want true after reopening with a different key")
	}
	if _, err := second.RevealSecret(ctx, id); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("RevealSecret = %v, want ErrKeyMismatch", err)
	}
	if _, err := second.CreateSecret(ctx, "nope", "v"); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("CreateSecret = %v, want ErrKeyMismatch", err)
	}
	if err := second.UpdateSecretValue(ctx, id, "v2"); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("UpdateSecretValue = %v, want ErrKeyMismatch", err)
	}
	// A wrong-key boot must not overwrite the key check or the secrets.
	if err := second.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	t.Setenv("SIGNALBOX_MASTER_KEY", origKey)
	third, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("reopen with the original key: %v", err)
	}
	t.Cleanup(func() { _ = third.Close() })
	if third.KeyMismatch() {
		t.Fatal("KeyMismatch = true after reopening with the original key")
	}
	if got, err := third.RevealSecret(ctx, id); err != nil || got != "v" {
		t.Fatalf("RevealSecret = %q, %v; want %q", got, err, "v")
	}
}

func TestVaultKeyFileCreatedAndReused(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// An empty variable (as Compose sets it with ${VAR:-}) must fall back to the key file.
	t.Setenv("SIGNALBOX_MASTER_KEY", "")
	first, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	id, err := first.CreateSecret(ctx, "filekey", "file-value")
	if err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatalf("stat master key file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("master key mode = %o, want 600", info.Mode().Perm())
	}
	second, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	if second.KeyMismatch() {
		t.Fatal("KeyMismatch = true after reopen with the same key file")
	}
	got, err := second.RevealSecret(ctx, id)
	if err != nil {
		t.Fatalf("RevealSecret after reopen: %v", err)
	}
	if got != "file-value" {
		t.Fatalf("RevealSecret after reopen = %q, want %q", got, "file-value")
	}
}

func TestVaultInvalidEnvKey(t *testing.T) {
	ctx := context.Background()
	for _, key := range []string{"short", base64.StdEncoding.EncodeToString([]byte("only-16-bytes!!")), base64.StdEncoding.EncodeToString(make([]byte, 48))} {
		t.Setenv("SIGNALBOX_MASTER_KEY", key)
		st, err := Open(ctx, t.TempDir())
		if err == nil {
			_ = st.Close()
			t.Fatalf("Open with key %q succeeded, want an error", key)
		}
	}
}

func TestVaultNoPlaintextInTable(t *testing.T) {
	ctx := context.Background()
	st := openVaultTest(t, ctx, freshKey(t))
	const value = "plaintext-must-not-appear-9f8e7d"
	if _, err := st.CreateSecret(ctx, "s", value); err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}
	rows, err := st.writeDB.QueryContext(ctx, "SELECT ciphertext, nonce FROM secrets")
	if err != nil {
		t.Fatalf("scan secrets: %v", err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var ciphertext, nonce []byte
		if err := rows.Scan(&ciphertext, &nonce); err != nil {
			t.Fatalf("scan row: %v", err)
		}
		combined := append(ciphertext, nonce...)
		if bytes.Contains(combined, []byte(value)) {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if found {
		t.Fatal("secrets table contains the plaintext value")
	}
}
