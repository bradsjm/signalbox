// Contract: clients expose the required exposure mode auto, direct, or
// deferred, create with auto when exposure is omitted, keep the stored mode
// when an update omits it, close sessions when the mode changes or the cache
// serves a stale route, and system save_client keeps the stored mode.
// Defect: a missing default or preservation overwrites the mode, and a mode
// comparison that skips the stale cache or database value leaves an old
// session open after the route changed.
// No stronger existing test covers this: profile tests cover only profile
// moves, and the store tests never reach the admin update or token cache route.
package api

import (
	"net/http"
	"reflect"
	"testing"
)

func TestClients_ExposureDefaultsPreservationAndValidation(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	// The seeded anonymous client is an existing row, so it migrates as direct.
	var anon struct {
		Exposure string `json:"exposure"`
	}
	e.do(http.MethodGet, "/api/v1/clients/anonymous", nil, cookie).decode(t, &anon)
	if anon.Exposure != "direct" {
		t.Fatalf("anonymous exposure = %q, want direct", anon.Exposure)
	}
	// A created client without exposure defaults to auto.
	var created struct {
		ID       string `json:"id"`
		Exposure string `json:"exposure"`
	}
	r := e.do(http.MethodPost, "/api/v1/clients", map[string]string{"name": "auto", "profileId": "default"}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create client status = %d: %s", r.status, r.body)
	}
	r.decode(t, &created)
	if created.Exposure != "auto" {
		t.Fatalf("created exposure = %q, want auto", created.Exposure)
	}
	// A created client can choose deferred.
	var deferred struct {
		ID       string `json:"id"`
		Exposure string `json:"exposure"`
	}
	r = e.do(http.MethodPost, "/api/v1/clients", map[string]string{"name": "deferred", "profileId": "default", "exposure": "deferred"}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create deferred client status = %d: %s", r.status, r.body)
	}
	r.decode(t, &deferred)
	if deferred.Exposure != "deferred" {
		t.Fatalf("created deferred exposure = %q, want deferred", deferred.Exposure)
	}
	// An update without exposure keeps the stored value.
	var updated struct {
		Name     string `json:"name"`
		Exposure string `json:"exposure"`
	}
	r = e.do(http.MethodPut, "/api/v1/clients/"+deferred.ID, map[string]string{"name": "renamed", "profileId": "default"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("rename client status = %d: %s", r.status, r.body)
	}
	r.decode(t, &updated)
	if updated.Name != "renamed" || updated.Exposure != "deferred" {
		t.Fatalf("renamed client = %+v, want renamed with deferred exposure", updated)
	}
	// An update with exposure changes it.
	r = e.do(http.MethodPut, "/api/v1/clients/"+deferred.ID, map[string]string{"name": "renamed", "profileId": "default", "exposure": "direct"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("change exposure status = %d: %s", r.status, r.body)
	}
	r.decode(t, &updated)
	if updated.Exposure != "direct" {
		t.Fatalf("updated exposure = %q, want direct", updated.Exposure)
	}
	// A value outside the enum fails at body.exposure on create and update.
	r = e.do(http.MethodPost, "/api/v1/clients", map[string]string{"name": "bad", "profileId": "default", "exposure": "bogus"}, cookie)
	if r.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(r.locations(t), []string{"body.exposure"}) {
		t.Fatalf("invalid exposure create = %d %s, want 422 at body.exposure", r.status, r.body)
	}
	r = e.do(http.MethodPut, "/api/v1/clients/"+deferred.ID, map[string]string{"name": "renamed", "profileId": "default", "exposure": "bogus"}, cookie)
	if r.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(r.locations(t), []string{"body.exposure"}) {
		t.Fatalf("invalid exposure update = %d %s, want 422 at body.exposure", r.status, r.body)
	}
}

func TestClients_ExposureModeChangeDisconnects(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	id, token := newClient(t, e, cookie, "agent", "default")
	cs, err := e.dial(token, true)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	// A rename without exposure keeps the session.
	r := e.do(http.MethodPut, "/api/v1/clients/"+id, map[string]string{"name": "renamed", "profileId": "default"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("rename client status = %d: %s", r.status, r.body)
	}
	if _, err := cs.ListTools(e.ctx, nil); err != nil {
		t.Fatalf("session ended after rename: %v", err)
	}
	if profileID, exposure, pins, ok := e.cache.ClientRoute(id); !ok || profileID != "default" || exposure != "auto" || len(pins) != 0 {
		t.Fatalf("cache route after rename = (%q, %q, %v, %v), want (default, auto, [], true)", profileID, exposure, pins, ok)
	}
	// An exposure change ends the session and updates the cache route.
	r = e.do(http.MethodPut, "/api/v1/clients/"+id, map[string]string{"name": "renamed", "profileId": "default", "exposure": "deferred"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("change exposure status = %d: %s", r.status, r.body)
	}
	if _, err := cs.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session survived an exposure change")
	}
	if profileID, exposure, pins, ok := e.cache.ClientRoute(id); !ok || profileID != "default" || exposure != "deferred" || len(pins) != 0 {
		t.Fatalf("cache route after exposure change = (%q, %q, %v, %v), want (default, deferred, [], true)", profileID, exposure, pins, ok)
	}
}

func TestClients_ExposureStaleCacheDisconnects(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	e.addRemote(cookie, "aaa")
	id, token := newClient(t, e, cookie, "stale", "default")
	cs, err := e.dial(token, true)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	// A direct store update changes exposure without a cache reload.
	if _, _, err := e.st.UpdateClientWithExposure(e.ctx, id, "stale", "", "default", "deferred"); err != nil {
		t.Fatalf("UpdateClientWithExposure() = %v", err)
	}
	if _, exposure, _, ok := e.cache.ClientRoute(id); !ok || exposure != "auto" {
		t.Fatalf("cache exposure before PUT = %q, %v; want auto, true", exposure, ok)
	}
	// The PUT omits exposure, so the write keeps deferred while the cache is stale.
	r := e.do(http.MethodPut, "/api/v1/clients/"+id, map[string]string{"name": "stale", "profileId": "default"}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", r.status, r.body)
	}
	var got struct {
		Exposure string `json:"exposure"`
	}
	r.decode(t, &got)
	if got.Exposure != "deferred" {
		t.Fatalf("exposure after PUT = %q, want deferred", got.Exposure)
	}
	if _, exposure, _, ok := e.cache.ClientRoute(id); !ok || exposure != "deferred" {
		t.Fatalf("cache exposure after PUT = %q, %v; want deferred, true", exposure, ok)
	}
	if _, err := cs.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session survived a stale exposure route")
	}
}

func TestSystemTools_SaveClientPreservesExposure(t *testing.T) {
	s := newSysEnv(t, "manage")
	r := s.e.do(http.MethodPost, "/api/v1/clients", map[string]string{"name": "ci", "profileId": "default", "exposure": "deferred"}, s.cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create client status = %d: %s", r.status, r.body)
	}
	var created struct {
		ID string `json:"id"`
	}
	r.decode(t, &created)
	var out saveClientOut
	s.ok(t, "save_client", map[string]any{"action": "update", "client": "ci", "description": "changed"}, &out)
	row, err := s.e.st.GetClient(s.e.ctx, created.ID)
	if err != nil || row.Description != "changed" || row.Exposure != "deferred" {
		t.Fatalf("client after save_client = %+v, %v; want changed description with deferred exposure", row, err)
	}
}
