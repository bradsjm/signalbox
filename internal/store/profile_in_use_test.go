// Contract: DeleteProfile reports ErrProfileInUse when a client still uses the
// profile, so the API can answer 409.
// Defect: the RESTRICT foreign key error escapes as a raw error and the API
// answers 500 when a client is assigned between its check and the delete.
// No stronger test covers this: the API in-use check runs before the delete
// and cannot reach the race.
package store

import (
	"errors"
	"testing"
)

func TestDeleteProfileUsedByClientIsErrProfileInUse(t *testing.T) {
	st, ctx := openTestStore(t)
	if err := st.CreateProfile(ctx, "team", "Team"); err != nil {
		t.Fatalf("CreateProfile() = %v", err)
	}
	if err := st.CreateClient(ctx, CreateClientParams{
		ID: "c1", Name: "cursor", ProfileID: "team", TokenHash: []byte("h"), TokenPrefix: "sb_t",
	}); err != nil {
		t.Fatalf("CreateClient() = %v", err)
	}
	if err := st.DeleteProfile(ctx, "team"); !errors.Is(err, ErrProfileInUse) {
		t.Fatalf("DeleteProfile(used) = %v, want ErrProfileInUse", err)
	}
}
