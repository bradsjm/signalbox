// Contract: an admin sign-in (BeginSignIn, then CompleteSignIn with the code)
// stores the OAuth token encrypted, records server.signed_in, and takes a
// remote OAuth server from NeedsAuth to Ready. A supervised dial never
// registers a client or starts a sign-in on its own. A pre-registered client
// is used without registration, the client ID metadata document only with an
// HTTPS public URL, a refreshed token is stored again, a sign-out stops a
// later save, and a server test without a token reports the auth class.
// Defect: a plaintext token in the database, a dial that registers a new
// client at the authorization server on every 401, a pre-registered client
// replaced by a metadata document or registration, an http:// client ID URL,
// an expired or unknown state that still completes, a refreshed token that is
// lost on restart, or a token saved again after sign-out.
// No stronger existing test covers this: TestRemoteUnauthorizedNeedsAuth
// covers only the 401 classification of auth type none.
package upstream

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"

	"signalbox/internal/store"
	"signalbox/test/fixtures/oauthserver"
)

// oauthMarker is part of every token that the fixture issues.
const oauthMarker = "TOKENMARKER7f3a"

// oauthFixture is a started manager with one remote OAuth server.
type oauthFixture struct {
	// dir is the data directory of the store.
	dir string
	// st is the real store.
	st *store.Store
	// m is the started manager.
	m *Manager
	// clock is the fake clock of the manager.
	clock *fakeClock
	// provider is the OAuth protected MCP server.
	provider *oauthserver.Server
	// states carries state changes of the server.
	states chan State
	// mu guards activity.
	mu sync.Mutex
	// activity holds the recorded activity event types.
	activity []string
}

// newOAuthFixture starts a manager with one enabled remote OAuth server whose
// auth block is auth. The server dials at once and waits in NeedsAuth.
func newOAuthFixture(t *testing.T, auth RemoteAuth) *oauthFixture {
	t.Helper()
	t.Setenv("SIGNALBOX_MASTER_KEY", testMasterKey())
	// fx holds the fixture under construction.
	fx := &oauthFixture{dir: t.TempDir(), clock: newFakeClock(), provider: oauthserver.New(oauthMarker), states: make(chan State, 64)}
	t.Cleanup(fx.provider.Close)
	// st holds the real store.
	st, err := store.Open(context.Background(), fx.dir)
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	fx.st = st
	t.Cleanup(func() { _ = st.Close() })
	if auth.ClientSecretID != "" {
		// id holds the secret ID; the spec names it below.
		id, err := st.CreateSecret(context.Background(), "client-secret", "CLIENTSECRET-"+oauthMarker)
		if err != nil {
			t.Fatalf("CreateSecret() = %v", err)
		}
		auth.ClientSecretID = id
	}
	// spec holds the remote OAuth server spec.
	spec, _ := json.Marshal(ServerSpec{Kind: KindRemote, Remote: &RemoteSource{
		URL: fx.provider.URL + "/mcp", Transport: TransportAuto, Headers: []HeaderVar{}, Auth: auth,
	}, Env: []EnvVar{}})
	if err := st.CreateServer(context.Background(), store.CreateServerParams{
		ID: "o1", Slug: "oauth", DisplayName: "OAuth", Kind: KindRemote, Enabled: true, Spec: string(spec), CallTimeoutMs: 120000,
	}); err != nil {
		t.Fatalf("CreateServer() = %v", err)
	}
	fx.m = New(st, nil, st.RevealSecret, func(string) {},
		func(_ string, s State, _ bool) { fx.states <- s },
		WithActivity(func(_ context.Context, ev store.ActivityEvent) error {
			fx.mu.Lock()
			defer fx.mu.Unlock()
			fx.activity = append(fx.activity, ev.Type)
			return nil
		}),
	)
	fx.m.now = fx.clock.Now
	fx.m.after = fx.clock.After
	fx.m.refreshFn = func(string, *mcp.ClientSession) {}
	if err := fx.m.Start(context.Background()); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	t.Cleanup(func() {
		// ctx bounds the teardown.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = fx.m.Stop(ctx)
	})
	fx.waitState(t, StateNeedsAuth)
	return fx
}

// waitState waits for one state change to want.
func (fx *oauthFixture) waitState(t *testing.T, want State) {
	t.Helper()
	// deadline bounds the wait.
	deadline := time.After(5 * time.Second)
	for {
		select {
		case s := <-fx.states:
			if s == want {
				return
			}
		case <-deadline:
			t.Fatalf("no %s state within 5 s", want)
		}
	}
}

// begin starts a sign-in and returns the parsed authorization URL.
func (fx *oauthFixture) begin(t *testing.T, publicURL string) *url.URL {
	t.Helper()
	// raw holds the authorization URL.
	raw, err := fx.m.BeginSignIn(context.Background(), "o1", publicURL)
	if err != nil {
		t.Fatalf("BeginSignIn() = %v", err)
	}
	// u holds the parsed URL.
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q = %v", raw, err)
	}
	return u
}

// rawCiphertext reads the stored OAuth ciphertext of o1 from the database file.
func (fx *oauthFixture) rawCiphertext(t *testing.T) []byte {
	t.Helper()
	// conn opens the store file directly.
	conn, err := sql.Open("sqlite", "file:"+filepath.Join(fx.dir, "signalbox.db"))
	if err != nil {
		t.Fatalf("open db = %v", err)
	}
	defer conn.Close()
	// blob holds the stored ciphertext.
	var blob []byte
	if err := conn.QueryRow(`SELECT ciphertext FROM server_oauth WHERE server_id = 'o1'`).Scan(&blob); err != nil {
		t.Fatalf("read server_oauth = %v", err)
	}
	return blob
}

// storedToken decrypts the stored state of o1 and returns its access token.
func (fx *oauthFixture) storedToken(t *testing.T) string {
	t.Helper()
	// raw holds the decrypted state.
	raw, err := fx.st.LoadOAuthState(context.Background(), "o1")
	if err != nil {
		t.Fatalf("LoadOAuthState() = %v", err)
	}
	// st holds the decoded state.
	var st oauthState
	if err := json.Unmarshal(raw, &st); err != nil || st.Token == nil {
		t.Fatalf("decode state %v", err)
	}
	return st.Token.AccessToken
}

// TestOAuthSignInReachesReady signs in through dynamic registration with an
// http public URL and checks the stored state, the activity, and Ready.
func TestOAuthSignInReachesReady(t *testing.T) {
	fx := newOAuthFixture(t, RemoteAuth{Type: AuthTypeOAuth})
	if st, _ := fx.m.Status("o1"); st.State != StateNeedsAuth {
		t.Fatalf("state = %s, want NeedsAuth", st.State)
	}
	if n := fx.provider.Registrations(); n != 0 {
		t.Fatalf("registrations after the supervised dial = %d, want 0", n)
	}
	// u holds the authorization URL.
	u := fx.begin(t, "http://gw.example")
	if got := u.Query().Get("client_id"); got != oauthserver.DCRClientID {
		t.Fatalf("client_id = %q, want %q", got, oauthserver.DCRClientID)
	}
	if got := u.Query().Get("redirect_uri"); got != "http://gw.example/oauth/callback" {
		t.Fatalf("redirect_uri = %q", got)
	}
	// serverID holds the server of the completed flow.
	serverID, err := fx.m.CompleteSignIn("", u.Query().Get("state"), oauthserver.GoodCode, "")
	if err != nil || serverID != "o1" {
		t.Fatalf("CompleteSignIn() = %q, %v; want o1, nil", serverID, err)
	}
	fx.waitState(t, StateReady)
	if got := fx.storedToken(t); got != fx.provider.Access() || !strings.Contains(got, oauthMarker) {
		t.Fatalf("stored access token = %q, want %q", got, fx.provider.Access())
	}
	if bytes.Contains(fx.rawCiphertext(t), []byte(oauthMarker)) {
		t.Fatalf("server_oauth ciphertext contains the token in plaintext")
	}
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if len(fx.activity) != 1 || fx.activity[0] != "server.signed_in" {
		t.Fatalf("activity = %v, want [server.signed_in]", fx.activity)
	}
}

// TestOAuthRegistrationChoice checks which client the sign-in uses when the
// authorization server supports client ID metadata documents.
func TestOAuthRegistrationChoice(t *testing.T) {
	cases := []struct {
		// name identifies the case.
		name string
		// auth is the remote auth block.
		auth RemoteAuth
		// publicURL is the gateway public URL.
		publicURL string
		// wantClient is the client_id of the authorization URL.
		wantClient string
		// wantRegistrations is the number of dynamic registrations.
		wantRegistrations int
	}{
		{name: "https uses metadata document", auth: RemoteAuth{Type: AuthTypeOAuth}, publicURL: "https://gw.example/",
			wantClient: "https://gw.example/oauth/client-metadata.json"},
		{name: "http registers", auth: RemoteAuth{Type: AuthTypeOAuth}, publicURL: "http://gw.example",
			wantClient: oauthserver.DCRClientID, wantRegistrations: 1},
		{name: "pre-registered wins over metadata document", auth: RemoteAuth{Type: AuthTypeOAuth, ClientID: "pre-client"},
			publicURL: "https://gw.example", wantClient: "pre-client"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newOAuthFixture(t, tc.auth)
			fx.provider.SetCIMD(true)
			// u holds the authorization URL.
			u := fx.begin(t, tc.publicURL)
			if got := u.Query().Get("client_id"); got != tc.wantClient {
				t.Fatalf("client_id = %q, want %q", got, tc.wantClient)
			}
			if got := fx.provider.Registrations(); got != tc.wantRegistrations {
				t.Fatalf("registrations = %d, want %d", got, tc.wantRegistrations)
			}
		})
	}
}

// TestOAuthPreregisteredClientSecret completes a sign-in with a
// pre-registered client and checks that the token request carries its secret.
func TestOAuthPreregisteredClientSecret(t *testing.T) {
	fx := newOAuthFixture(t, RemoteAuth{Type: AuthTypeOAuth, ClientID: "pre-client", ClientSecretID: "set-by-fixture"})
	// u holds the authorization URL.
	u := fx.begin(t, "http://gw.example")
	if _, err := fx.m.CompleteSignIn("o1", u.Query().Get("state"), oauthserver.GoodCode, ""); err != nil {
		t.Fatalf("CompleteSignIn() = %v", err)
	}
	// reqs holds the token requests.
	reqs := fx.provider.TokenRequests()
	if len(reqs) != 1 || reqs[0].ClientID != "pre-client" || reqs[0].ClientSecret != "CLIENTSECRET-"+oauthMarker {
		t.Fatalf("token requests = %+v, want one with the pre-registered client and secret", reqs)
	}
	if n := fx.provider.Registrations(); n != 0 {
		t.Fatalf("registrations = %d, want 0", n)
	}
}

// TestOAuthCompleteSignInRefusals checks that an unknown state, another
// server, and an expired flow do not complete, and that a refused attempt
// for another server leaves the flow usable.
func TestOAuthCompleteSignInRefusals(t *testing.T) {
	fx := newOAuthFixture(t, RemoteAuth{Type: AuthTypeOAuth})
	// state holds the state of the started flow.
	state := fx.begin(t, "http://gw.example").Query().Get("state")
	if _, err := fx.m.CompleteSignIn("", "unknown-state", oauthserver.GoodCode, ""); !errors.Is(err, ErrUnknownSignIn) {
		t.Fatalf("unknown state = %v, want ErrUnknownSignIn", err)
	}
	if _, err := fx.m.CompleteSignIn("other", state, oauthserver.GoodCode, ""); !errors.Is(err, ErrUnknownSignIn) {
		t.Fatalf("other server = %v, want ErrUnknownSignIn", err)
	}
	fx.clock.Advance(10*time.Minute + time.Second)
	if _, err := fx.m.CompleteSignIn("o1", state, oauthserver.GoodCode, ""); !errors.Is(err, ErrUnknownSignIn) {
		t.Fatalf("expired flow = %v, want ErrUnknownSignIn", err)
	}
	if len(fx.provider.TokenRequests()) != 0 {
		t.Fatalf("a refused completion reached the token endpoint")
	}
	// fresh holds the state of a second flow, completed by its own server.
	fresh := fx.begin(t, "http://gw.example").Query().Get("state")
	if _, err := fx.m.CompleteSignIn("other", fresh, oauthserver.GoodCode, ""); !errors.Is(err, ErrUnknownSignIn) {
		t.Fatalf("other server = %v, want ErrUnknownSignIn", err)
	}
	if _, err := fx.m.CompleteSignIn("o1", fresh, oauthserver.GoodCode, ""); err != nil {
		t.Fatalf("CompleteSignIn() after a refused attempt = %v", err)
	}
}

// TestOAuthBeginSignInRefusals checks the errors of a server without OAuth
// and of a server that does not return HTTP 401.
func TestOAuthBeginSignInRefusals(t *testing.T) {
	fx := newOAuthFixture(t, RemoteAuth{Type: AuthTypeOAuth})
	// none holds a server with auth type none.
	none, _ := json.Marshal(ServerSpec{Kind: KindRemote, Env: []EnvVar{}, Remote: &RemoteSource{
		URL: fx.provider.URL + "/mcp", Transport: TransportAuto, Headers: []HeaderVar{}, Auth: RemoteAuth{Type: AuthTypeNone},
	}})
	// open holds an OAuth server whose endpoint accepts requests without a token.
	open, _ := json.Marshal(ServerSpec{Kind: KindRemote, Env: []EnvVar{}, Remote: &RemoteSource{
		URL: fx.provider.URL + "/.well-known/oauth-protected-resource/mcp", Transport: TransportAuto, Headers: []HeaderVar{},
		Auth: RemoteAuth{Type: AuthTypeOAuth},
	}})
	for id, spec := range map[string][]byte{"n1": none, "p1": open} {
		if err := fx.st.CreateServer(context.Background(), store.CreateServerParams{
			ID: id, Slug: id, DisplayName: id, Kind: KindRemote, Spec: string(spec), CallTimeoutMs: 1000,
		}); err != nil {
			t.Fatalf("CreateServer(%s) = %v", id, err)
		}
	}
	if _, err := fx.m.BeginSignIn(context.Background(), "n1", "http://gw.example"); !errors.Is(err, ErrNotOAuth) {
		t.Fatalf("auth none = %v, want ErrNotOAuth", err)
	}
	if _, err := fx.m.BeginSignIn(context.Background(), "p1", "http://gw.example"); !errors.Is(err, ErrNoChallenge) {
		t.Fatalf("no 401 = %v, want ErrNoChallenge", err)
	}
}

// TestOAuthRefreshPersistsAndSignOutStopsSaves refreshes an expired token
// through the stored token source, then refreshes again after a sign-out.
func TestOAuthRefreshPersistsAndSignOutStopsSaves(t *testing.T) {
	fx := newOAuthFixture(t, RemoteAuth{Type: AuthTypeOAuth})
	// expired holds a stored state whose access token is expired.
	expired := oauthState{
		ClientID: oauthserver.DCRClientID, TokenURL: fx.provider.URL + "/token", AuthURL: fx.provider.URL + "/authorize",
		AuthStyle: int(oauth2.AuthStyleInParams),
		Token:     &oauth2.Token{AccessToken: "old-access", RefreshToken: "rt-" + oauthMarker, Expiry: time.Now().Add(-time.Hour)},
	}
	if err := fx.m.saveOAuthState("o1", 0, expired); err != nil {
		t.Fatalf("saveOAuthState() = %v", err)
	}
	fx.provider.SetExpiresIn(1)
	// ts holds the token source of a supervised dial.
	ts, err := fx.m.storedTokenSource(context.Background(), "o1", oauthClient(nil, &url.URL{Scheme: "http", Host: "unused.example"}))
	if err != nil || ts == nil {
		t.Fatalf("storedTokenSource() = %v, %v", ts, err)
	}
	// tok holds the refreshed token.
	tok, err := ts.Token()
	if err != nil {
		t.Fatalf("Token() = %v", err)
	}
	if tok.AccessToken == "old-access" || fx.storedToken(t) != tok.AccessToken {
		t.Fatalf("stored token = %q, want the refreshed %q", fx.storedToken(t), tok.AccessToken)
	}
	if err := fx.m.SignOut(context.Background(), "o1"); err != nil {
		t.Fatalf("SignOut() = %v", err)
	}
	// The 1 s token is inside the oauth2 expiry margin, so this call refreshes again.
	if _, err := ts.Token(); err != nil {
		t.Fatalf("Token() after sign-out = %v", err)
	}
	if n := len(fx.provider.TokenRequests()); n != 2 {
		t.Fatalf("token requests = %d, want 2 refreshes", n)
	}
	if _, err := fx.st.LoadOAuthState(context.Background(), "o1"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("LoadOAuthState() after sign-out = %v, want sql.ErrNoRows", err)
	}
}

// TestOAuthProbeReportsAuth runs a server test of an OAuth spec, which has
// no stored token, and checks the auth failure class.
func TestOAuthProbeReportsAuth(t *testing.T) {
	fx := newOAuthFixture(t, RemoteAuth{Type: AuthTypeOAuth})
	// spec holds the OAuth spec under test.
	spec := ServerSpec{Kind: KindRemote, Remote: &RemoteSource{URL: fx.provider.URL + "/mcp", Transport: TransportAuto, Auth: RemoteAuth{Type: AuthTypeOAuth}}}
	// err holds the test outcome.
	_, err := fx.m.Probe(context.Background(), "oauth-test", spec, 5*time.Second, ProbeHooks{})
	// pe holds the structured failure.
	var pe *ProbeError
	if !errors.As(err, &pe) || pe.Kind != FailAuth {
		t.Fatalf("Probe() = %v, want a ProbeError of kind %q", err, FailAuth)
	}
}
