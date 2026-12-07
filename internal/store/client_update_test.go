// Contract: UpdateClient returns the profile ID that its own write replaced,
// read in the same transaction, and sql.ErrNoRows for a missing client.
// Defect: a previous profile read outside the write, or no previous profile at
// all, lets the API skip ending sessions after a profile change when another
// cache reload runs between the write and the API's own check.
// No stronger test covers this: the API tests observe the reload result, not
// the value that decides the disconnect.
package store

import (
	"database/sql"
	"errors"
	"testing"
)

func TestUpdateClientReturnsReplacedProfile(t *testing.T) {
	st, ctx := openTestStore(t)
	if err := st.CreateProfile(ctx, "other", "Other"); err != nil {
		t.Fatalf("CreateProfile() = %v", err)
	}
	if err := st.CreateClient(ctx, CreateClientParams{
		ID: "c1", Name: "c1", ProfileID: "default", TokenHash: []byte("hash"), TokenPrefix: "sb_t",
	}); err != nil {
		t.Fatalf("CreateClient() = %v", err)
	}
	// previous holds the profile that the move replaced.
	previous, err := st.UpdateClient(ctx, "c1", "c1", "", "other")
	if err != nil || previous != "default" {
		t.Fatalf("UpdateClient(move) = %q, %v; want default", previous, err)
	}
	// previous holds the profile that the rename kept.
	previous, err = st.UpdateClient(ctx, "c1", "renamed", "", "other")
	if err != nil || previous != "other" {
		t.Fatalf("UpdateClient(rename) = %q, %v; want other", previous, err)
	}
	if _, err := st.UpdateClient(ctx, "missing", "x", "", "other"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("UpdateClient(missing) = %v, want sql.ErrNoRows", err)
	}
}
