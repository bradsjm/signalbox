// Contract: UpdateClient returns the profile ID that its own write replaced,
// read in the same transaction, keeps the stored exposure, and returns
// sql.ErrNoRows for a missing client; UpdateClientWithExposure also returns
// the replaced exposure and updates it when non-empty. Existing rows carry
// direct exposure, and new clients default to auto.
// Defect: a previous profile read outside the write, or no previous profile at
// all, lets the API skip ending sessions after a profile change when another
// cache reload runs between the write and the API's own check; a missing
// exposure default or preservation drops the stored mode.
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

func TestClientExposureDefaultsAndPreservation(t *testing.T) {
	st, ctx := openTestStore(t)
	// The seeded client remains in the store through the migration as direct.
	anon, err := st.GetClient(ctx, "anonymous")
	if err != nil || anon.Exposure != "direct" {
		t.Fatalf("anonymous exposure = %q, %v; want direct", anon.Exposure, err)
	}
	if err := st.CreateClient(ctx, CreateClientParams{
		ID: "c1", Name: "c1", ProfileID: "default", TokenHash: []byte("hash"), TokenPrefix: "sb_t",
	}); err != nil {
		t.Fatalf("CreateClient() = %v", err)
	}
	// An omitted exposure stores auto.
	row, err := st.GetClient(ctx, "c1")
	if err != nil || row.Exposure != "auto" {
		t.Fatalf("created exposure = %q, %v; want auto", row.Exposure, err)
	}
	if err := st.CreateClient(ctx, CreateClientParams{
		ID: "c2", Name: "c2", ProfileID: "default", Exposure: "deferred", TokenHash: []byte("hash2"), TokenPrefix: "sb_d",
	}); err != nil {
		t.Fatalf("CreateClient(deferred) = %v", err)
	}
	// UpdateClient keeps the stored exposure.
	previous, err := st.UpdateClient(ctx, "c2", "renamed", "", "default")
	if err != nil || previous != "default" {
		t.Fatalf("UpdateClient() = %q, %v; want default", previous, err)
	}
	row, err = st.GetClient(ctx, "c2")
	if err != nil || row.Exposure != "deferred" {
		t.Fatalf("exposure after UpdateClient = %q, %v; want deferred", row.Exposure, err)
	}
	// UpdateClientWithExposure returns the replaced exposure and stores the new one.
	previousProfile, previousExposure, err := st.UpdateClientWithExposure(ctx, "c2", "renamed", "", "default", "direct")
	if err != nil || previousProfile != "default" || previousExposure != "deferred" {
		t.Fatalf("UpdateClientWithExposure() = (%q, %q, %v); want (default, deferred, nil)", previousProfile, previousExposure, err)
	}
	row, err = st.GetClient(ctx, "c2")
	if err != nil || row.Exposure != "direct" {
		t.Fatalf("exposure after UpdateClientWithExposure = %q, %v; want direct", row.Exposure, err)
	}
	// An empty exposure keeps the stored value through UpdateClientWithExposure.
	previousProfile, previousExposure, err = st.UpdateClientWithExposure(ctx, "c2", "renamed", "", "default", "")
	if err != nil || previousProfile != "default" || previousExposure != "direct" {
		t.Fatalf("UpdateClientWithExposure(empty) = (%q, %q, %v); want (default, direct, nil)", previousProfile, previousExposure, err)
	}
	row, err = st.GetClient(ctx, "c2")
	if err != nil || row.Exposure != "direct" {
		t.Fatalf("exposure after empty UpdateClientWithExposure = %q, %v; want direct", row.Exposure, err)
	}
	if _, _, err := st.UpdateClientWithExposure(ctx, "missing", "x", "", "default", "auto"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("UpdateClientWithExposure(missing) = %v, want sql.ErrNoRows", err)
	}
}
