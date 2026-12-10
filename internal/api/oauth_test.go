// Contract: the upstream OAuth admin API signs a remote server in with the
// pasted redirect URL and signs it out; no API response ever contains the
// access token, the refresh token, or the client secret; status.oauth reports
// only whether a token exists; the callback route redirects to the server
// page with the outcome; the client metadata document names the public URL;
// a referenced client secret cannot be deleted; and a server whose URL
// changes is signed out, so its token never reaches the new endpoint.
// Defect: a response type that echoes the stored state or the secret, a
// callback that completes an unknown state, a client ID that does not match
// the document URL, a client secret deleted while in use, or a token sent to
// a new URL after an edit.
// No stronger existing test covers this: the upstream OAuth tests stop below
// the HTTP layer, and the secret tests cover env, header, and bearer
// references only.
package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"signalbox/test/fixtures/oauthserver"
)

// apiTokenMarker is part of every token that the fixture issues.
const apiTokenMarker = "APITOKEN9c1e"

// apiSecretMarker is the client secret value.
const apiSecretMarker = "APICLIENTSECRET4b2d"

// oauthServer is the OAuth status part of a server response.
type oauthServer struct {
	// Status holds the OAuth status.
	Status struct {
		// State is the supervisor state.
		State string `json:"state"`
		// OAuth is the OAuth status, nil when absent.
		OAuth *struct {
			// SignedIn reports a stored token.
			SignedIn bool `json:"signedIn"`
			// UpdatedAt is the last save time.
			UpdatedAt *time.Time `json:"updatedAt"`
		} `json:"oauth"`
	} `json:"status"`
}

// lockedBuffer is a log sink that concurrent goroutines write to.
type lockedBuffer struct {
	// mu guards buf.
	mu sync.Mutex
	// buf holds the log output.
	buf bytes.Buffer
}

// Write appends one log record.
func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns the log output.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureLogs sends the default slog output at debug level to a buffer
// until the test ends.
func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	// prev is the logger to restore.
	prev := slog.Default()
	// buf receives the log records.
	buf := &lockedBuffer{}
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

// noRedirect sends one GET request without following redirects.
func (e *env) noRedirect(path string) *http.Response {
	e.t.Helper()
	// client stops at the first redirect.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// res holds the response.
	res, err := client.Get(e.srv.URL + path)
	if err != nil {
		e.t.Fatalf("GET %s = %v", path, err)
	}
	_ = res.Body.Close()
	return res
}

// oauthStatus returns the OAuth status of one server.
func (e *env) oauthStatus(cookie, id string) oauthServer {
	e.t.Helper()
	// sv holds the decoded server.
	var sv oauthServer
	e.do(http.MethodGet, "/api/v1/servers/"+id, nil, cookie).decode(e.t, &sv)
	return sv
}

// startSignIn starts a sign-in through the API and returns the state.
func (e *env) startSignIn(cookie, id string) string {
	e.t.Helper()
	// r holds the start response.
	r := e.do(http.MethodPost, "/api/v1/servers/"+id+"/oauth/start", nil, cookie)
	if r.status != http.StatusOK {
		e.t.Fatalf("start sign-in status = %d: %s", r.status, r.body)
	}
	// out holds the authorization URL.
	var out struct {
		AuthorizationURL string `json:"authorizationUrl"`
	}
	r.decode(e.t, &out)
	// u holds the parsed URL.
	u, err := url.Parse(out.AuthorizationURL)
	if err != nil || u.Query().Get("state") == "" {
		e.t.Fatalf("authorization URL %q has no state", out.AuthorizationURL)
	}
	return u.Query().Get("state")
}

func TestOAuth_SignInSignOutNeverLeaks(t *testing.T) {
	// logs holds every log record of the test.
	logs := captureLogs(t)
	e := newEnv(t)
	cookie := e.login()
	// provider is the OAuth protected MCP server.
	provider := oauthserver.New(apiTokenMarker)
	defer provider.Close()
	// sec holds the client secret.
	var sec struct {
		ID string `json:"id"`
	}
	e.do(http.MethodPost, "/api/v1/secrets", map[string]string{"name": "client secret", "value": apiSecretMarker}, cookie).decode(t, &sec)
	// spec holds a remote OAuth spec with a pre-registered client.
	spec := echoSpec(provider.URL + "/mcp")
	spec["remote"].(map[string]any)["auth"] = map[string]any{"type": "oauth", "clientId": "pre-client", "clientSecretId": sec.ID}
	// r holds the create response.
	r := e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "oauth", "displayName": "OAuth", "enabled": true, "profileIds": []string{}, "spec": spec,
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create server status = %d: %s", r.status, r.body)
	}
	// created holds the server ID.
	var created struct {
		ID string `json:"id"`
	}
	r.decode(t, &created)
	if sv := e.oauthStatus(cookie, created.ID); sv.Status.OAuth == nil || sv.Status.OAuth.SignedIn {
		t.Fatalf("oauth status before sign-in = %+v, want signedIn false", sv.Status.OAuth)
	}
	// rejected holds the state of a sign-in whose code the token endpoint refuses; its failure is logged.
	rejected := e.startSignIn(cookie, created.ID)
	if r := e.do(http.MethodPost, "/api/v1/servers/"+created.ID+"/oauth/complete", map[string]string{
		"redirectUrl": "http://127.0.0.1:8080/oauth/callback?code=bad-code&state=" + rejected,
	}, cookie); r.status != http.StatusBadGateway {
		t.Fatalf("complete with a refused code status = %d, want 502: %s", r.status, r.body)
	}
	// state holds the state of the started sign-in.
	state := e.startSignIn(cookie, created.ID)
	if r := e.do(http.MethodPost, "/api/v1/servers/"+created.ID+"/oauth/complete", map[string]string{
		"redirectUrl": "http://127.0.0.1:8080/oauth/callback?code=" + oauthserver.GoodCode + "&state=" + state,
	}, cookie); r.status != http.StatusNoContent {
		t.Fatalf("complete sign-in status = %d: %s", r.status, r.body)
	}
	e.waitCaps(created.ID)
	if reqs := provider.TokenRequests(); len(reqs) != 2 || reqs[1].ClientSecret != apiSecretMarker {
		t.Fatalf("token requests = %d, want 2 with the client secret", len(reqs))
	}
	// sv holds the signed-in server.
	sv := e.oauthStatus(cookie, created.ID)
	if sv.Status.State != "Ready" || sv.Status.OAuth == nil || !sv.Status.OAuth.SignedIn || sv.Status.OAuth.UpdatedAt == nil {
		t.Fatalf("status after sign-in = %+v, want Ready and signed in", sv.Status)
	}
	if r := e.do(http.MethodDelete, "/api/v1/secrets/"+sec.ID, nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("delete client secret status = %d, want 409", r.status)
	}
	for _, path := range []string{"/api/v1/servers", "/api/v1/secrets", "/api/v1/activity", "/api/v1/servers/" + created.ID + "/capabilities"} {
		e.do(http.MethodGet, path, nil, cookie)
	}
	if r := e.do(http.MethodDelete, "/api/v1/servers/"+created.ID+"/oauth", nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("sign out status = %d: %s", r.status, r.body)
	}
	if sv := e.oauthStatus(cookie, created.ID); sv.Status.OAuth == nil || sv.Status.OAuth.SignedIn {
		t.Fatalf("oauth status after sign-out = %+v, want signedIn false", sv.Status.OAuth)
	}
	e.noneOf(apiTokenMarker, apiSecretMarker)
	// The refused sign-in logs a warning with the server ID attribute, so the scan below covers a failure record.
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "server="+created.ID) {
		t.Fatalf("the refused sign-in wrote no warning record for the server")
	}
	// marker holds one forbidden text.
	for _, marker := range []string{apiTokenMarker, apiSecretMarker} {
		if strings.Contains(logs.String(), marker) {
			t.Fatalf("log output leaked %q", marker)
		}
	}
}

func TestOAuth_URLChangeSignsOut(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// provider is the OAuth protected MCP server.
	provider := oauthserver.New(apiTokenMarker)
	defer provider.Close()
	// spec holds a remote OAuth spec that registers dynamically.
	spec := echoSpec(provider.URL + "/mcp")
	spec["remote"].(map[string]any)["auth"] = map[string]any{"type": "oauth"}
	// created holds the server ID.
	var created struct {
		ID string `json:"id"`
	}
	e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "oauth", "displayName": "OAuth", "enabled": true, "profileIds": []string{}, "spec": spec,
	}, cookie).decode(t, &created)
	// state holds the state of the started sign-in.
	state := e.startSignIn(cookie, created.ID)
	// res holds the callback response.
	res := e.noRedirect("/oauth/callback?code=" + oauthserver.GoodCode + "&state=" + state)
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/servers/"+created.ID+"?signin=ok" {
		t.Fatalf("callback = %d %q, want 302 to the server page with signin=ok", res.StatusCode, res.Header.Get("Location"))
	}
	if !e.oauthStatus(cookie, created.ID).Status.OAuth.SignedIn {
		t.Fatalf("not signed in after the callback")
	}
	spec["remote"].(map[string]any)["url"] = provider.URL + "/other"
	if r := e.do(http.MethodPut, "/api/v1/servers/"+created.ID, map[string]any{
		"displayName": "OAuth", "enabled": true, "spec": spec,
	}, cookie); r.status != http.StatusOK {
		t.Fatalf("update server status = %d: %s", r.status, r.body)
	}
	if sv := e.oauthStatus(cookie, created.ID); sv.Status.OAuth == nil || sv.Status.OAuth.SignedIn {
		t.Fatalf("oauth status after a URL change = %+v, want signedIn false", sv.Status.OAuth)
	}
}

func TestOAuth_RefusalsAndClientMetadata(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// provider is the OAuth protected MCP server.
	provider := oauthserver.New(apiTokenMarker)
	defer provider.Close()
	// spec holds a remote OAuth spec that registers dynamically.
	spec := echoSpec(provider.URL + "/mcp")
	spec["remote"].(map[string]any)["auth"] = map[string]any{"type": "oauth"}
	// oauthID and noneID hold an OAuth server and a server without auth.
	var oauthID, noneID struct {
		ID string `json:"id"`
	}
	e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "oauth", "displayName": "OAuth", "enabled": true, "profileIds": []string{}, "spec": spec,
	}, cookie).decode(t, &oauthID)
	e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "plain", "displayName": "Plain", "enabled": false, "profileIds": []string{}, "spec": echoSpec("http://127.0.0.1:1/mcp"),
	}, cookie).decode(t, &noneID)
	if r := e.do(http.MethodPost, "/api/v1/servers/"+noneID.ID+"/oauth/start", nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("start on a server without oauth = %d, want 409", r.status)
	}
	// state holds the state of the started sign-in.
	state := e.startSignIn(cookie, oauthID.ID)
	// complete posts one pasted redirect URL.
	complete := func(id, redirect string) resp {
		return e.do(http.MethodPost, "/api/v1/servers/"+id+"/oauth/complete", map[string]string{"redirectUrl": redirect}, cookie)
	}
	if r := complete(oauthID.ID, "http://127.0.0.1:8080/oauth/callback?state="+state); r.status != http.StatusUnprocessableEntity ||
		strings.Join(r.locations(t), ",") != "body.redirectUrl" {
		t.Fatalf("redirect without code = %d %v, want 422 at body.redirectUrl", r.status, r.locations(t))
	}
	if r := complete(noneID.ID, "http://x/cb?code="+oauthserver.GoodCode+"&state="+state); r.status != http.StatusNotFound {
		t.Fatalf("state of another server = %d, want 404", r.status)
	}
	if r := complete(oauthID.ID, "http://x/cb?code="+oauthserver.GoodCode+"&state=unknown"); r.status != http.StatusNotFound {
		t.Fatalf("unknown state = %d, want 404", r.status)
	}
	if res := e.noRedirect("/oauth/callback?code=x&state=unknown"); res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/servers?signin=error" {
		t.Fatalf("callback with unknown state = %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	// denied holds the callback response of a denied approval.
	denied := e.noRedirect("/oauth/callback?error=access_denied&state=" + state)
	// loc holds the parsed redirect target.
	loc, _ := url.Parse(denied.Header.Get("Location"))
	if denied.StatusCode != http.StatusFound || loc.Path != "/servers/"+oauthID.ID || loc.Query().Get("signin") != "error" {
		t.Fatalf("callback with error = %d %q, want 302 to the server page with signin=error", denied.StatusCode, loc)
	}
	if len(provider.TokenRequests()) != 0 {
		t.Fatalf("a refused completion reached the token endpoint")
	}
	// meta holds the client metadata document.
	var meta struct {
		ClientID     string   `json:"client_id"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	e.do(http.MethodGet, "/oauth/client-metadata.json", nil, "").decode(t, &meta)
	if meta.ClientID != "http://127.0.0.1:8080/oauth/client-metadata.json" || len(meta.RedirectURIs) != 1 ||
		meta.RedirectURIs[0] != "http://127.0.0.1:8080/oauth/callback" {
		t.Fatalf("client metadata = %+v", meta)
	}
}
