// Contract: Open runs migration 1 (default profile with one all rule,
// anonymous client), keeps a stable install ID, applies the M1 pragmas,
// and serializes concurrent secret writes without SQLITE_BUSY.
// Defect: a missing seed, a regenerated install ID, wrong pragmas, or a
// busy write pool would break first boot, install identity, or concurrency.
// No stronger test covers this: vault tests never check seeds or pragmas.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
)

func TestStoreMigrationSeeds(t *testing.T) {
	ctx := context.Background()
	t.Setenv("SIGNALBOX_MASTER_KEY", freshKey(t))
	st, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var name string
	var builtIn int
	err = st.readDB.QueryRowContext(ctx, "SELECT name, built_in FROM profiles WHERE id = 'default'").Scan(&name, &builtIn)
	if err != nil {
		t.Fatalf("default profile: %v", err)
	}
	if name != "Default" || builtIn != 1 {
		t.Fatalf("default profile = (%q, %d), want (Default, 1)", name, builtIn)
	}
	var kind string
	var count int
	err = st.readDB.QueryRowContext(ctx, "SELECT kind, COUNT(*) FROM profile_rules WHERE profile_id = 'default'").Scan(&kind, &count)
	if err != nil {
		t.Fatalf("default rules: %v", err)
	}
	if count != 1 || kind != "all" {
		t.Fatalf("default rules = (%d of %q), want 1 of all", count, kind)
	}
	var clientName, profileID string
	var tokenHash []byte
	err = st.readDB.QueryRowContext(ctx, "SELECT name, profile_id, token_hash FROM clients WHERE id = 'anonymous'").Scan(&clientName, &profileID, &tokenHash)
	if err != nil {
		t.Fatalf("anonymous client: %v", err)
	}
	if clientName != "Anonymous" || profileID != "default" || tokenHash != nil {
		t.Fatalf("anonymous client = (%q, %q, %x), want (Anonymous, default, nil)", clientName, profileID, tokenHash)
	}
	var journalMode, synchronous string
	var busyTimeout, foreignKeys int
	_ = st.readDB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode)
	_ = st.readDB.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous)
	_ = st.readDB.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout)
	_ = st.readDB.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys)
	if journalMode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}
	if synchronous != "1" && synchronous != "NORMAL" {
		t.Fatalf("synchronous = %q, want NORMAL", synchronous)
	}
	if busyTimeout != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", busyTimeout)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
	}
	// writeJournalMode holds the write pool journal mode.
	var writeJournalMode, writeSynchronous string
	// writeBusyTimeout holds the write pool busy timeout.
	var writeBusyTimeout, writeForeignKeys int
	_ = st.writeDB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&writeJournalMode)
	_ = st.writeDB.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&writeSynchronous)
	_ = st.writeDB.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&writeBusyTimeout)
	_ = st.writeDB.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&writeForeignKeys)
	if writeJournalMode != "wal" {
		t.Fatalf("write journal_mode = %q, want wal", writeJournalMode)
	}
	if writeSynchronous != "1" && writeSynchronous != "NORMAL" {
		t.Fatalf("write synchronous = %q, want NORMAL", writeSynchronous)
	}
	if writeBusyTimeout != 5000 {
		t.Fatalf("write busy_timeout = %d, want 5000", writeBusyTimeout)
	}
	if writeForeignKeys != 1 {
		t.Fatalf("write foreign_keys = %d, want 1", writeForeignKeys)
	}
	hasAdmin, err := st.HasAdmin(ctx)
	if err != nil {
		t.Fatalf("HasAdmin: %v", err)
	}
	if hasAdmin {
		t.Fatal("HasAdmin = true on a fresh store, want false")
	}
}

func TestStoreInstallIDStable(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("SIGNALBOX_MASTER_KEY", freshKey(t))
	first, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	id := first.InstallID()
	if id == "" {
		t.Fatal("InstallID is empty")
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	second, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	if second.InstallID() != id {
		t.Fatalf("InstallID changed across reopen: %q vs %q", id, second.InstallID())
	}
	stored, err := second.GetSetting(ctx, "install_id")
	if err != nil {
		t.Fatalf("GetSetting: %v", err)
	}
	if stored != id {
		t.Fatalf("stored install_id = %q, want %q", stored, id)
	}
	if _, err := second.GetSetting(ctx, "no-such-key"); err != sql.ErrNoRows {
		t.Fatalf("GetSetting unknown key = %v, want sql.ErrNoRows", err)
	}
}

func TestStoreConcurrentSecrets(t *testing.T) {
	ctx := context.Background()
	t.Setenv("SIGNALBOX_MASTER_KEY", freshKey(t))
	st, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	const writers = 50
	var wg sync.WaitGroup
	errs := make([]error, writers)
	for i := range writers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = st.CreateSecret(ctx, fmt.Sprintf("secret-%02d", i), "value")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("CreateSecret %d: %v", i, err)
		}
	}
	metas, err := st.ListSecrets(ctx)
	if err != nil {
		t.Fatalf("ListSecrets: %v", err)
	}
	if len(metas) != writers {
		t.Fatalf("ListSecrets count = %d, want %d", len(metas), writers)
	}
}
