// Contract: the /lookup operations need a session, reject an image reference
// that has a tag or digest, return a bare array (also when nothing is found),
// send the stored credential of the image registry to that registry's token
// realm only, never put the password in a response, and map a registry
// failure to 502.
// Defect: a lookup without a session, a tag lookup for "foo:1" sent to a
// registry, a credential that stays unused or leaks into the response, a
// Docker Hub name without the library/ path, or a registry error that
// becomes a 500 or an empty 200.
// No stronger test covers this: the lookup package tests use a client
// without the store, the handler, or the session check.
package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"signalbox/internal/lookup"
)

func TestLookup_SessionAndValidation(t *testing.T) {
	e := newEnvOpts(t, envOpts{lookup: lookup.Client{Registry: func(string) string {
		t.Error("a rejected request reached a registry")
		return "https://invalid.test"
	}}})
	cookie := e.login()
	for _, path := range []string{
		"/api/v1/lookup/npm-packages?query=ab", "/api/v1/lookup/package-versions?ecosystem=npm&name=x",
		"/api/v1/lookup/images?query=ab", "/api/v1/lookup/image-tags?image=ghcr.io/acme/x",
	} {
		if r := e.do(http.MethodGet, path, nil, ""); r.status != http.StatusUnauthorized {
			t.Fatalf("GET %s without a session = %d, want 401", path, r.status)
		}
	}
	for _, path := range []string{
		"/api/v1/lookup/image-tags?image=foo:1", "/api/v1/lookup/image-tags?image=ghcr.io/acme/x@sha256:" + strings.Repeat("a", 64),
		"/api/v1/lookup/image-tags?image=ghcr.io/acme/UPPER", "/api/v1/lookup/image-tags",
		"/api/v1/lookup/npm-packages?query=a", "/api/v1/lookup/package-versions?ecosystem=gem&name=x",
	} {
		if r := e.do(http.MethodGet, path, nil, cookie); r.status != http.StatusUnprocessableEntity {
			t.Fatalf("GET %s = %d, want 422", path, r.status)
		}
	}
}

func TestLookup_ImageTagsCredentialAndErrors(t *testing.T) {
	// password is the value that no response may contain.
	const password = "ghp-LOOKUP-PASSWORD-7731"
	// mu guards the recorded requests.
	var mu sync.Mutex
	var tokenAuth, tagsPath, tagsAuth, registryHost string
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/token":
			tokenAuth = r.Header.Get("Authorization")
			_, _ = io.WriteString(w, `{"token":"tok"}`)
		case strings.HasPrefix(r.URL.Path, "/v2/broken/"):
			w.WriteHeader(http.StatusInternalServerError)
		case r.Header.Get("Authorization") != "Bearer tok":
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token",service="reg"`)
			w.WriteHeader(http.StatusUnauthorized)
		default:
			tagsPath, tagsAuth = r.URL.Path, r.Header.Get("Authorization")
			_, _ = io.WriteString(w, `{"tags":["latest","1.0"]}`)
		}
	}))
	defer srv.Close()
	e := newEnvOpts(t, envOpts{lookup: lookup.Client{HTTP: srv.Client(), Registry: func(host string) string {
		mu.Lock()
		registryHost = host
		mu.Unlock()
		return srv.URL
	}}})
	cookie := e.login()
	var sec struct {
		ID string `json:"id"`
	}
	if r := e.do(http.MethodPost, "/api/v1/secrets", map[string]string{"name": "reg password", "value": password}, cookie); r.status != http.StatusCreated {
		t.Fatalf("create secret status = %d: %s", r.status, r.body)
	} else {
		r.decode(t, &sec)
	}
	if r := e.do(http.MethodPost, "/api/v1/registries", map[string]string{"registry": "reg.test", "username": "octo", "secretId": sec.ID}, cookie); r.status != http.StatusCreated {
		t.Fatalf("create credential status = %d: %s", r.status, r.body)
	}

	r := e.do(http.MethodGet, "/api/v1/lookup/image-tags?image=reg.test/acme/x&prefix=", nil, cookie)
	if r.status != http.StatusOK || strings.TrimSpace(string(r.body)) != `[{"value":"latest","detail":""},{"value":"1.0","detail":""}]` {
		t.Fatalf("status = %d, body = %s", r.status, r.body)
	}
	mu.Lock()
	// want is the Basic header of the stored login, as the token realm must see it.
	const want = "Basic b2N0bzpnaHAtTE9PS1VQLVBBU1NXT1JELTc3MzE="
	if tokenAuth != want || tagsAuth != "Bearer tok" || tagsPath != "/v2/acme/x/tags/list" || registryHost != "reg.test" {
		t.Fatalf("token auth = %q, tags auth = %q, tags path = %q, host = %q", tokenAuth, tagsAuth, tagsPath, registryHost)
	}
	mu.Unlock()
	if strings.Contains(string(r.body), password) {
		t.Fatalf("response contains the password: %s", r.body)
	}

	// A Docker Hub name gets the library/ path, and the docker.io host has no credential.
	mu.Lock()
	tokenAuth = "unset"
	mu.Unlock()
	if r := e.do(http.MethodGet, "/api/v1/lookup/image-tags?image=alpine&prefix=1", nil, cookie); r.status != http.StatusOK || !strings.Contains(string(r.body), `"1.0"`) || strings.Contains(string(r.body), "latest") {
		t.Fatalf("alpine status = %d, body = %s", r.status, r.body)
	}
	mu.Lock()
	if tagsPath != "/v2/library/alpine/tags/list" || registryHost != "docker.io" || tokenAuth != "" {
		t.Fatalf("tags path = %q, host = %q, token auth = %q; want the library path, docker.io, and no credential", tagsPath, registryHost, tokenAuth)
	}
	mu.Unlock()

	// A registry failure is a 502 problem that carries no credential.
	r = e.do(http.MethodGet, "/api/v1/lookup/image-tags?image=reg.test/broken/x", nil, cookie)
	if r.status != http.StatusBadGateway || strings.Contains(string(r.body), password) {
		t.Fatalf("failing registry status = %d, body = %s", r.status, r.body)
	}
}

func TestLookup_NotFoundIsEmptyArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer srv.Close()
	e := newEnvOpts(t, envOpts{lookup: lookup.Client{NPM: srv.URL}})
	cookie := e.login()
	r := e.do(http.MethodGet, "/api/v1/lookup/package-versions?ecosystem=npm&name=nope", nil, cookie)
	var got []json.RawMessage
	r.decode(t, &got)
	if r.status != http.StatusOK || got == nil || len(got) != 0 {
		t.Fatalf("status = %d, body = %s; want 200 and []", r.status, r.body)
	}
}
