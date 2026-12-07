// Contract: after a client update the token cache holds the profile that
// SQLite holds, and a settings PATCH that switches the auth mode to token
// cancels the anonymous calls based on the committed previous mode.
// Defect: skipping the cache reload when the profile read before the write
// equals the new one leaves the cache on a stale profile after a concurrent
// or direct change; a transition decided from a read outside the write can
// miss the switch from none to token.
// No stronger test covers this: the lifecycle tests always move the profile
// through the API, so the cache and the store never diverge before the PUT.
package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestClients_UpdateReloadsStaleCache(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	id, _ := newClient(t, e, cookie, "stale", "default")
	if err := e.st.CreateProfile(e.ctx, "other", "Other"); err != nil {
		t.Fatalf("CreateProfile() = %v", err)
	}
	// The store moves to "other" without a cache reload, so the cache holds "default".
	if _, err := e.st.UpdateClient(e.ctx, id, "stale", "", "other"); err != nil {
		t.Fatalf("UpdateClient() = %v", err)
	}
	if got, _ := e.cache.ProfileOf(id); got != "default" {
		t.Fatalf("cache profile = %q before the PUT, want default", got)
	}
	// The PUT repeats the stored profile, so a profile comparison against the store sees no change.
	r := e.do(http.MethodPut, "/api/v1/clients/"+id, map[string]string{"name": "stale", "profileId": "other"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", r.status, r.body)
	}
	if got, _ := e.cache.ProfileOf(id); got != "other" {
		t.Fatalf("cache profile = %q after the PUT, want other", got)
	}
}

func TestSettings_SwitchToTokenCancelsAnonymousCall(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	if err := e.st.SetSetting(e.ctx, "client_auth_mode", "none"); err != nil {
		t.Fatalf("SetSetting() = %v", err)
	}
	// firstProgress proves the call reached the upstream before the PATCH.
	firstProgress := make(chan struct{}, 1)
	cs, err := e.dialWith("", false, &mcp.ClientOptions{
		ProgressNotificationHandler: func(context.Context, *mcp.ProgressNotificationClientRequest) {
			select {
			case firstProgress <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("anonymous dial = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	// callErr carries the outcome of the long call.
	callErr := make(chan error, 1)
	go func() {
		// params asks for 500 paced notifications, about 5 s if not cancelled.
		params := &mcp.CallToolParams{Name: "aaa__progress", Arguments: map[string]any{"n": 500}}
		params.SetProgressToken(int64(7))
		_, err := cs.CallTool(context.Background(), params)
		callErr <- err
	}()
	select {
	case <-firstProgress:
	case <-time.After(20 * time.Second):
		t.Fatalf("no progress notification from the in-flight call")
	}
	r := e.do(http.MethodPatch, "/api/v1/settings", map[string]any{"clientAuthMode": "token"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("PATCH status = %d: %s", r.status, r.body)
	}
	select {
	case err := <-callErr:
		if err == nil {
			t.Fatalf("anonymous call succeeded after the switch to token, want cancellation")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("anonymous call still running 3 s after the switch to token")
	}
}
