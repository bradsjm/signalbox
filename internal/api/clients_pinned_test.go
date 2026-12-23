// Contract: client pinnedTools is always a sorted unique non-null array,
// create defaults it to empty, update preserves it when omitted, clears it on
// an explicit empty array, rejects empty names at their index, and ends open
// sessions when a pin change or a stale cached pin set leaves the old route.
// Defect: storing unsorted or duplicate names, treating omitted and empty as
// the same update, returning null for empty pins, or skipping the disconnect
// leaves a client on a stale tool set.
// No stronger test covers this: exposure tests cover only the exposure mode,
// and config tests do not exercise the client update endpoint or sessions.
package api

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type pinnedClientResp struct {
	ID          string   `json:"id"`
	Token       string   `json:"token"`
	Name        string   `json:"name"`
	PinnedTools []string `json:"pinnedTools"`
}

func TestClients_PinnedToolsCanonicalPresenceAndValidation(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// A create without pinnedTools returns a non-null empty array.
	r := e.do(http.MethodPost, "/api/v1/clients", map[string]string{"name": "plain", "profileId": "default"}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create plain status = %d: %s", r.status, r.body)
	}
	var plain pinnedClientResp
	r.decode(t, &plain)
	if plain.PinnedTools == nil || len(plain.PinnedTools) != 0 || !strings.Contains(string(r.body), `"pinnedTools":[]`) {
		t.Fatalf("created plain pinnedTools = %#v, body %s; want explicit []", plain.PinnedTools, r.body)
	}
	// Unsorted duplicates are stored and returned sorted and unique.
	r = e.do(http.MethodPost, "/api/v1/clients", map[string]any{
		"name": "pinned", "profileId": "default", "pinnedTools": []string{"b", "a", "b"},
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create pinned status = %d: %s", r.status, r.body)
	}
	var pinned pinnedClientResp
	r.decode(t, &pinned)
	if !slices.Equal(pinned.PinnedTools, []string{"a", "b"}) {
		t.Fatalf("created pinnedTools = %#v, want [a b]", pinned.PinnedTools)
	}
	// An update without pinnedTools preserves the stored array.
	r = e.do(http.MethodPut, "/api/v1/clients/"+pinned.ID, map[string]string{"name": "renamed", "profileId": "default"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("rename status = %d: %s", r.status, r.body)
	}
	var got pinnedClientResp
	r.decode(t, &got)
	if !slices.Equal(got.PinnedTools, []string{"a", "b"}) {
		t.Fatalf("pinnedTools after omitted update = %#v, want [a b]", got.PinnedTools)
	}
	// An explicit empty array clears the stored pins.
	r = e.do(http.MethodPut, "/api/v1/clients/"+pinned.ID, map[string]any{
		"name": "renamed", "profileId": "default", "pinnedTools": []string{},
	}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("clear status = %d: %s", r.status, r.body)
	}
	got = pinnedClientResp{}
	r.decode(t, &got)
	if got.PinnedTools == nil || len(got.PinnedTools) != 0 {
		t.Fatalf("pinnedTools after clear = %#v, want []", got.PinnedTools)
	}
	// A set array replaces it.
	r = e.do(http.MethodPut, "/api/v1/clients/"+pinned.ID, map[string]any{
		"name": "renamed", "profileId": "default", "pinnedTools": []string{"c"},
	}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("set status = %d: %s", r.status, r.body)
	}
	// An empty name in the array is rejected at its index and changes nothing.
	r = e.do(http.MethodPut, "/api/v1/clients/"+pinned.ID, map[string]any{
		"name": "renamed", "profileId": "default", "pinnedTools": []string{"c", ""},
	}, cookie)
	if r.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(r.locations(t), []string{"body.pinnedTools[1]"}) {
		t.Fatalf("invalid pinnedTools update = %d %v, want 422 at body.pinnedTools[1]", r.status, r.locations(t))
	}
	r = e.do(http.MethodGet, "/api/v1/clients/"+pinned.ID, nil, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("get client status = %d: %s", r.status, r.body)
	}
	got = pinnedClientResp{}
	r.decode(t, &got)
	if !slices.Equal(got.PinnedTools, []string{"c"}) {
		t.Fatalf("pinnedTools after rejected update = %#v, want [c]", got.PinnedTools)
	}
	// Create rejects an empty pinned name too.
	r = e.do(http.MethodPost, "/api/v1/clients", map[string]any{
		"name": "bad", "profileId": "default", "pinnedTools": []string{""},
	}, cookie)
	if r.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(r.locations(t), []string{"body.pinnedTools[0]"}) {
		t.Fatalf("invalid pinnedTools create = %d %v, want 422 at body.pinnedTools[0]", r.status, r.locations(t))
	}
}

func TestClients_PinnedToolsChangeDisconnects(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	r := e.do(http.MethodPost, "/api/v1/clients", map[string]any{
		"name": "pinned", "profileId": "default", "pinnedTools": []string{"aaa__echo"},
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create pinned status = %d: %s", r.status, r.body)
	}
	var created pinnedClientResp
	r.decode(t, &created)
	session, err := e.dial(created.Token, true)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if _, err := session.ListTools(e.ctx, nil); err != nil {
		t.Fatalf("initial ListTools = %v", err)
	}
	// A rename without pinnedTools keeps the session and the stored pins.
	r = e.do(http.MethodPut, "/api/v1/clients/"+created.ID, map[string]string{"name": "renamed", "profileId": "default"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("rename status = %d: %s", r.status, r.body)
	}
	var got pinnedClientResp
	r.decode(t, &got)
	if !slices.Equal(got.PinnedTools, []string{"aaa__echo"}) {
		t.Fatalf("pinnedTools after rename = %#v, want [aaa__echo]", got.PinnedTools)
	}
	if _, err := session.ListTools(e.ctx, nil); err != nil {
		t.Fatalf("session ended after rename: %v", err)
	}
	// A pin-only change ends the session and updates the cache route.
	r = e.do(http.MethodPut, "/api/v1/clients/"+created.ID, map[string]any{
		"name": "renamed", "profileId": "default", "pinnedTools": []string{"aaa__echo", "aaa__ask_name"},
	}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("change pins status = %d: %s", r.status, r.body)
	}
	got = pinnedClientResp{}
	r.decode(t, &got)
	if !slices.Equal(got.PinnedTools, []string{"aaa__ask_name", "aaa__echo"}) {
		t.Fatalf("pinnedTools after change = %#v, want [aaa__ask_name aaa__echo]", got.PinnedTools)
	}
	if _, err := session.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session survived a pin-only change")
	}
	profileID, exposure, pins, ok := e.cache.ClientRoute(created.ID)
	if !ok || profileID != "default" || exposure != "auto" || !slices.Equal(pins, []string{"aaa__ask_name", "aaa__echo"}) {
		t.Fatalf("cache route after pin change = (%q, %q, %v, %v), want (default, auto, [aaa__ask_name aaa__echo], true)", profileID, exposure, pins, ok)
	}
}

func TestClients_PinnedToolsStaleCacheDisconnects(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	r := e.do(http.MethodPost, "/api/v1/clients", map[string]any{
		"name": "stale", "profileId": "default", "pinnedTools": []string{"aaa__echo"},
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create stale status = %d: %s", r.status, r.body)
	}
	var created pinnedClientResp
	r.decode(t, &created)
	session, err := e.dial(created.Token, true)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	// A direct store write changes pins without reloading the cache.
	if _, _, _, err := e.st.UpdateClientWithExposureAndPins(e.ctx, created.ID, "stale", "", "default", "", []string{"aaa__ask_name"}); err != nil {
		t.Fatalf("UpdateClientWithExposureAndPins() = %v", err)
	}
	if _, _, pins, ok := e.cache.ClientRoute(created.ID); !ok || !slices.Equal(pins, []string{"aaa__echo"}) {
		t.Fatalf("cache pins before PUT = %v, %v; want [aaa__echo], true", pins, ok)
	}
	// The PUT omits pinnedTools, so the write keeps the stored new pins while the cache is stale.
	r = e.do(http.MethodPut, "/api/v1/clients/"+created.ID, map[string]string{"name": "stale", "profileId": "default"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", r.status, r.body)
	}
	var got pinnedClientResp
	r.decode(t, &got)
	if !slices.Equal(got.PinnedTools, []string{"aaa__ask_name"}) {
		t.Fatalf("pinnedTools after PUT = %#v, want [aaa__ask_name]", got.PinnedTools)
	}
	if _, _, pins, ok := e.cache.ClientRoute(created.ID); !ok || !slices.Equal(pins, []string{"aaa__ask_name"}) {
		t.Fatalf("cache pins after PUT = %v, %v; want [aaa__ask_name], true", pins, ok)
	}
	if _, err := session.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session survived a stale pinned route")
	}
}
