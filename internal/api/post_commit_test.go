// Contract: the cache reload and the session disconnect that follow a
// committed client or profile write run to completion even when the admin
// request context is already cancelled, so a deleted or rotated token stops
// authenticating, a new token authenticates, and the sessions of a client on
// an edited profile end.
// Defect: running the reload or the client listing on the request context
// fails with context.Canceled after the commit, so the revoked token stays
// valid in the in-memory cache until the next client mutation or a restart.
// No stronger existing test covers this: the lifecycle tests use requests that
// are never cancelled after the commit.
package api

import (
	"context"
	"net/http"
	"testing"

	"signalbox/internal/store"
)

// cancelledCtx returns a context that is already cancelled.
func cancelledCtx() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestPostCommit_ReloadSurvivesCancelledRequest(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	// svc runs the handler helpers that follow a committed write.
	svc := &service{Deps: Deps{Store: e.st, Policy: e.cache, Gateway: e.gw}}
	id, oldToken := newClient(t, e, cookie, "rotated", "default")
	// old is an open session of the token that is about to be rotated.
	old, err := e.dial(oldToken, true)
	if err != nil {
		t.Fatalf("dial with the created token = %v", err)
	}
	t.Cleanup(func() { _ = old.Close() })

	// Rotation commits to the store, then the request context is cancelled.
	newTok, hash, prefix, err := newToken()
	if err != nil {
		t.Fatalf("newToken() = %v", err)
	}
	if err := e.st.SetClientToken(e.ctx, id, hash, prefix); err != nil {
		t.Fatalf("SetClientToken() = %v", err)
	}
	if err := svc.reloadAndDisconnect(cancelledCtx(), id); err != nil {
		t.Fatalf("reloadAndDisconnect(cancelled) = %v", err)
	}
	if r := e.do(http.MethodPost, "/mcp", nil, "", "Authorization", "Bearer "+oldToken); r.status != http.StatusUnauthorized {
		t.Fatalf("/mcp with the rotated-out token = %d, want 401", r.status)
	}
	if _, err := old.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session of the rotated-out token still works")
	}
	// rotated is a session with the new token.
	rotated, err := e.dial(newTok, true)
	if err != nil {
		t.Fatalf("dial with the rotated token = %v", err)
	}
	t.Cleanup(func() { _ = rotated.Close() })

	// Deletion commits, then the request context is cancelled.
	if err := e.st.DeleteClient(e.ctx, id); err != nil {
		t.Fatalf("DeleteClient() = %v", err)
	}
	if err := svc.reloadAndDisconnect(cancelledCtx(), id); err != nil {
		t.Fatalf("reloadAndDisconnect(cancelled) after delete = %v", err)
	}
	if r := e.do(http.MethodPost, "/mcp", nil, "", "Authorization", "Bearer "+newTok); r.status != http.StatusUnauthorized {
		t.Fatalf("/mcp with a deleted client's token = %d, want 401", r.status)
	}

	// Creation commits, then the request context is cancelled.
	createdTok, createdHash, createdPrefix, err := newToken()
	if err != nil {
		t.Fatalf("newToken() = %v", err)
	}
	if err := e.st.CreateClient(e.ctx, store.CreateClientParams{
		ID: "created", Name: "created", ProfileID: "default", TokenHash: createdHash, TokenPrefix: createdPrefix,
	}); err != nil {
		t.Fatalf("CreateClient() = %v", err)
	}
	if err := svc.reloadAndDisconnect(cancelledCtx(), "created"); err != nil {
		t.Fatalf("reloadAndDisconnect(cancelled) after create = %v", err)
	}
	// created is a session with the new client's token.
	created, err := e.dial(createdTok, true)
	if err != nil {
		t.Fatalf("dial with the created token = %v", err)
	}
	t.Cleanup(func() { _ = created.Close() })
}

func TestPostCommit_ProfileDisconnectSurvivesCancelledRequest(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	svc := &service{Deps: Deps{Store: e.st, Policy: e.cache, Gateway: e.gw}}
	_, token := newClient(t, e, cookie, "on-default", "default")
	// sess is an open session of a client on the profile.
	sess, err := e.dial(token, true)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	if err := svc.disconnectProfileClients(cancelledCtx(), "default"); err != nil {
		t.Fatalf("disconnectProfileClients(cancelled) = %v", err)
	}
	if _, err := sess.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session of a client on the edited profile still works")
	}
}
