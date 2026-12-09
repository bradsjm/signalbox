// Contract: GetSetting answers from memory, never from SQLite. A committed
// write is visible at once, a rolled-back write leaves the old value, and a
// reopened store loads every stored row.
// Defect: a cache that skips a write path or updates before a failed commit
// serves a stale setting to the gateway; a GetSetting that queries SQLite
// puts a database read on every /mcp request.
// No stronger test covers this: the existing settings tests read back through
// the same GetSetting, so a SQL read and a cache read look the same to them.
package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// TestGetSettingServedFromMemory closes the read pool, so any SQL read in
// GetSetting fails, then checks every write path and a reopen.
func TestGetSettingServedFromMemory(t *testing.T) {
	ctx := context.Background()
	t.Setenv("SIGNALBOX_MASTER_KEY", freshKey(t))
	dir := t.TempDir()
	st, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := st.readDB.Close(); err != nil {
		t.Fatalf("close read pool: %v", err)
	}
	if err := st.SetSetting(ctx, "k1", "v1"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if _, err := st.UpdateSettings(ctx, map[string]string{"k2": "v2"}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if err := st.CreateFirstAdmin(ctx, []byte("hash"), "http://example.test"); err != nil {
		t.Fatalf("CreateFirstAdmin: %v", err)
	}
	// A trigger makes the write of k3 fail after k2 was written in the same transaction.
	if _, err := st.writeDB.ExecContext(ctx, `CREATE TRIGGER k3_fails BEFORE INSERT ON settings WHEN NEW.key = 'k3' BEGIN SELECT RAISE(ABORT, 'forced'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if _, err := st.UpdateSettings(ctx, map[string]string{"k2": "changed", "k3": "x"}); err == nil {
		t.Fatal("UpdateSettings() = nil, want the forced failure")
	}
	for key, want := range map[string]string{"k1": "v1", "k2": "v2", SettingPublicURL: "http://example.test"} {
		if got, err := st.GetSetting(ctx, key); err != nil || got != want {
			t.Fatalf("GetSetting(%q) = %q, %v, want %q", key, got, err, want)
		}
	}
	if _, err := st.GetSetting(ctx, "k3"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("GetSetting(k3) = %v, want ErrNoRows", err)
	}
	_ = st.writeDB.Close()
	// reopened must load the rows that earlier opens wrote.
	reopened, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if got, err := reopened.GetSetting(ctx, "k2"); err != nil || got != "v2" {
		t.Fatalf("reopened GetSetting(k2) = %q, %v, want v2", got, err)
	}
}
