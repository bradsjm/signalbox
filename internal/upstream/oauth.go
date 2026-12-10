// Upstream OAuth (TDS 5.3.6): admin sign-in with the authorization code flow,
// encrypted token storage, and the token source of supervised connections.
// Tokens and client secrets never reach a log line or an error text.
package upstream

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"signalbox/internal/store"
)

// Sign-in errors, matched with errors.Is.
var (
	// ErrNotOAuth reports a sign-in for a server that is not remote with auth type oauth.
	ErrNotOAuth = errors.New("upstream: server does not use oauth")
	// ErrNoChallenge reports a server that accepted an unauthenticated request instead of returning HTTP 401.
	ErrNoChallenge = errors.New("upstream: server did not ask for authorization")
	// ErrUnknownSignIn reports a sign-in state that is unknown, expired, or belongs to another server.
	ErrUnknownSignIn = errors.New("upstream: unknown or expired sign-in")
	// errSignInRequired ends the OAuth step of a supervised dial: only an admin sign-in gets a token.
	errSignInRequired = errors.New("upstream: sign in required")
	// errSignedOut stops a token save that started before a sign-out.
	errSignedOut = errors.New("upstream: signed out")
)

// Sign-in time limits.
const (
	// signInTimeout bounds one sign-in flow from start to token exchange.
	signInTimeout = 10 * time.Minute
	// signInURLWait bounds the discovery and registration before the authorization URL is known.
	signInURLWait = 30 * time.Second
	// signInExchangeWait bounds the wait for the token exchange after the code arrived.
	signInExchangeWait = 30 * time.Second
	// oauthHTTPTimeout bounds one metadata, registration, or token request.
	oauthHTTPTimeout = 30 * time.Second
)

// oauthState is the plaintext of one stored OAuth state: the client
// registration, the token endpoint, and the token. It is encrypted at rest
// and is never logged or returned by the API.
type oauthState struct {
	// ClientID is the registered or pre-registered client ID.
	ClientID string `json:"clientId"`
	// ClientSecret is the client secret, empty for a public client.
	ClientSecret string `json:"clientSecret,omitempty"`
	// AuthURL is the authorization endpoint.
	AuthURL string `json:"authURL"`
	// TokenURL is the token endpoint that refreshes the token.
	TokenURL string `json:"tokenURL"`
	// AuthStyle is the oauth2.AuthStyle of the token endpoint.
	AuthStyle int `json:"authStyle"`
	// Scopes holds the requested scopes.
	Scopes []string `json:"scopes,omitempty"`
	// Token is the access token with its refresh token and expiry.
	Token *oauth2.Token `json:"token"`
}

// config returns the oauth2 configuration that refreshes the token.
func (s oauthState) config() *oauth2.Config {
	return &oauth2.Config{
		ClientID: s.ClientID, ClientSecret: s.ClientSecret, Scopes: s.Scopes,
		Endpoint: oauth2.Endpoint{AuthURL: s.AuthURL, TokenURL: s.TokenURL, AuthStyle: oauth2.AuthStyle(s.AuthStyle)},
	}
}

// persistingSource returns the tokens of a wrapped source and stores each new
// access token, so a refreshed token survives a gateway restart.
type persistingSource struct {
	// base issues and refreshes the tokens.
	base oauth2.TokenSource
	// save stores the state with a new token.
	save func(*oauth2.Token) error
	// mu serializes Token calls and guards last.
	mu sync.Mutex
	// last is the access token that was stored last.
	last string
}

// Token returns a valid token and stores it when its access token changed.
// A failed save is logged without token data; the token stays usable. A
// refresh that the token endpoint rejects with an OAuth error code (such as
// invalid_grant or invalid_client) returns no token and no error: the request
// goes out without a token, the server answers HTTP 401, and the server waits
// in NeedsAuth for a new sign-in. A failure without an OAuth error code, such
// as a 503 during an outage, returns the error, so the dial fails and the
// supervisor retries with backoff.
func (p *persistingSource) Token() (*oauth2.Token, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// tok holds the current token from the wrapped source.
	tok, err := p.base.Token()
	// rerr holds the error response of a failed refresh.
	var rerr *oauth2.RetrieveError
	if errors.As(err, &rerr) && rerr.ErrorCode != "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if tok.AccessToken != p.last {
		if err := p.save(tok); err != nil {
			if !errors.Is(err, errSignedOut) {
				slog.Warn("upstream oauth token save", "error", err)
			}
		} else {
			p.last = tok.AccessToken
		}
	}
	return tok, nil
}

// storedTokenHandler is the auth.OAuthHandler of a supervised connection. It
// sends the stored token and never starts a sign-in, so a missing or rejected
// token ends the dial with HTTP 401 and the server waits in NeedsAuth.
type storedTokenHandler struct {
	// ts issues the stored token; nil sends no Authorization header.
	ts oauth2.TokenSource
}

// TokenSource returns the stored token source, nil without a stored token.
func (h *storedTokenHandler) TokenSource(context.Context) (oauth2.TokenSource, error) {
	return h.ts, nil
}

// Authorize closes the rejected response and refuses. An HTTP 401 returns
// errSignInRequired: only an admin sign-in gets a new token. The SDK calls it
// for HTTP 403 too; a 403 returns the status text with the JSON-RPC error of
// the body, if any, so the caller sees the upstream refusal. Returning nil
// would make the SDK send the request again.
func (h *storedTokenHandler) Authorize(_ context.Context, _ *http.Request, resp *http.Response) error {
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		_, _ = io.Copy(io.Discard, resp.Body)
		return errSignInRequired
	}
	// body holds the start of the refusal, enough for a JSON-RPC error.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	// status holds the upstream status text, such as Forbidden.
	status := http.StatusText(resp.StatusCode)
	if msg, err := jsonrpc.DecodeMessage(body); err == nil {
		if r, ok := msg.(*jsonrpc.Response); ok && r.Error != nil {
			return fmt.Errorf("%s: %w", status, r.Error)
		}
	}
	return errors.New(status)
}

// signInFlow is one started sign-in that waits for its authorization code.
type signInFlow struct {
	// serverID is the server that the sign-in is for.
	serverID string
	// result receives the authorization code once; buffered 1.
	result chan auth.AuthorizationResult
	// done receives the outcome of the token exchange once; buffered 1.
	done chan error
	// expires ends the flow; CompleteSignIn refuses it after this time.
	expires time.Time
}

// oauthClient returns the HTTP client for metadata, registration, and token
// requests. It sends the fixed server headers to the server origin only and
// never a bearer token. It follows a redirect only within the origin of the
// redirected request and with the original method, so a token endpoint
// cannot send a refresh token or client secret to another origin.
func oauthClient(header http.Header, remoteURL *url.URL) *http.Client {
	return &http.Client{
		Transport: &headerTransport{header: header, origin: originKey(remoteURL)},
		Timeout:   oauthHTTPTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("upstream: oauth: stopped after 10 redirects")
			}
			if originKey(req.URL) != originKey(via[len(via)-1].URL) || req.Method != via[0].Method {
				return errors.New("upstream: oauth: redirect to another origin or method not followed")
			}
			return nil
		},
	}
}

// oauthGeneration returns the OAuth generation of one server, which each
// sign-out and sign-in increments. A token source saves only while the
// generation it started with is current.
func (m *Manager) oauthGeneration(serverID string) uint64 {
	m.oauthMu.Lock()
	defer m.oauthMu.Unlock()
	return m.oauthGen[serverID]
}

// saveOAuthState encrypts and stores one state unless the server signed out
// or signed in again after gen was read. A sign-in save (signIn true) also
// starts a new generation, so the token sources of older sessions cannot
// store their registration and token over the new state. It returns the
// generation under which the state is stored.
func (m *Manager) saveOAuthState(serverID string, gen uint64, st oauthState, signIn bool) (uint64, error) {
	// raw holds the plaintext state JSON.
	raw, err := json.Marshal(st)
	if err != nil {
		return 0, errors.New("upstream: encode oauth state")
	}
	m.oauthMu.Lock()
	defer m.oauthMu.Unlock()
	if m.oauthGen[serverID] != gen {
		return 0, errSignedOut
	}
	// ctx bounds the store write; saves run outside any request.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.store.SaveOAuthState(ctx, serverID, raw); err != nil {
		return 0, err
	}
	if signIn {
		m.oauthGen[serverID]++
	}
	return m.oauthGen[serverID], nil
}

// tokenSource returns a persisting token source over st. A token without a
// refresh token is returned as is: when it expires, the server returns 401
// and the server needs a new sign-in. client sends the refresh requests.
func (m *Manager) tokenSource(serverID string, gen uint64, st oauthState, client *http.Client) *persistingSource {
	// base issues the stored token and refreshes it when possible.
	var base oauth2.TokenSource = oauth2.StaticTokenSource(st.Token)
	if st.Token.RefreshToken != "" {
		// refreshCtx outlives every request, as the token source does.
		refreshCtx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
		base = st.config().TokenSource(refreshCtx, st.Token)
	}
	return &persistingSource{
		base: base, last: st.Token.AccessToken,
		save: func(tok *oauth2.Token) error {
			st.Token = tok
			_, err := m.saveOAuthState(serverID, gen, st, false)
			return err
		},
	}
}

// storedTokenSource loads the stored state of one server and returns its
// token source, or nil when the server has no state. An undecryptable or
// unreadable state returns an *errNeedsConfig.
func (m *Manager) storedTokenSource(ctx context.Context, serverID string, client *http.Client) (oauth2.TokenSource, error) {
	// gen is read before the load, so a sign-out after it stops the saves.
	gen := m.oauthGeneration(serverID)
	// raw holds the decrypted state JSON.
	raw, err := m.store.LoadOAuthState(ctx, serverID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, &errNeedsConfig{err: fmt.Errorf("oauth state: %w", err)}
	}
	// st holds the decoded state.
	var st oauthState
	if err := json.Unmarshal(raw, &st); err != nil || st.Token == nil {
		return nil, &errNeedsConfig{err: errors.New("oauth state is unreadable")}
	}
	return m.tokenSource(serverID, gen, st, client), nil
}

// oauthHandler builds the authorization code handler of one sign-in. The
// redirect URL is publicURL + "/oauth/callback". A configured client ID
// selects the pre-registered client only; else the handler uses the client
// ID metadata document when publicURL is HTTPS, and dynamic client
// registration. NewTokenSource stores the state when gen, read before row
// was loaded, is still current, and returns a persisting token source.
func (m *Manager) oauthHandler(ctx context.Context, row serverRow, gen uint64, publicURL string, fetcher auth.AuthorizationCodeFetcher) (*auth.AuthorizationCodeHandler, error) {
	// header holds the fixed server headers without the bearer token.
	header, _, err := resolveHeaders(ctx, row.spec.Remote, m.resolve)
	if err != nil {
		return nil, err
	}
	// remoteURL holds the parsed endpoint whose origin receives the headers.
	remoteURL, err := url.Parse(row.spec.Remote.URL)
	if err != nil {
		return nil, fmt.Errorf("upstream: remote url: %w", err)
	}
	// client sends metadata, registration, and token requests.
	client := oauthClient(header, remoteURL)
	// base holds the public URL without a trailing slash.
	base := strings.TrimSuffix(publicURL, "/")
	// cfg holds the handler configuration.
	cfg := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL:              base + "/oauth/callback",
		AuthorizationCodeFetcher: fetcher,
		RequestRefreshToken:      true,
		Client:                   client,
		NewTokenSource: func(_ context.Context, c *oauth2.Config, tok *oauth2.Token) (oauth2.TokenSource, error) {
			// st holds the registration and token to store.
			st := oauthState{
				ClientID: c.ClientID, ClientSecret: c.ClientSecret,
				AuthURL: c.Endpoint.AuthURL, TokenURL: c.Endpoint.TokenURL, AuthStyle: int(c.Endpoint.AuthStyle),
				Scopes: c.Scopes, Token: tok,
			}
			// next is the generation of the new sign-in.
			next, err := m.saveOAuthState(row.id, gen, st, true)
			if err != nil {
				return nil, err
			}
			return m.tokenSource(row.id, next, st, client), nil
		},
	}
	// auth holds the remote auth block for the registration choice.
	ra := row.spec.Remote.Auth
	if ra.ClientID != "" {
		// pre holds the pre-registered client credentials.
		pre := &oauthex.ClientCredentials{ClientID: ra.ClientID}
		if ra.ClientSecretID != "" {
			// secret holds the decrypted client secret.
			secret, err := m.resolve(ctx, ra.ClientSecretID)
			if err != nil {
				return nil, &errNeedsConfig{err: fmt.Errorf("client secret: %w", err)}
			}
			pre.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: secret}
		}
		cfg.PreregisteredClient = pre
		return auth.NewAuthorizationCodeHandler(cfg)
	}
	if strings.HasPrefix(base, "https://") {
		cfg.ClientIDMetadataDocumentConfig = &auth.ClientIDMetadataDocumentConfig{URL: base + "/oauth/client-metadata.json"}
	}
	cfg.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{
		Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs:            []string{cfg.RedirectURL},
			GrantTypes:              []string{"authorization_code", "refresh_token"},
			ResponseTypes:           []string{"code"},
			ClientName:              "Signalbox",
			TokenEndpointAuthMethod: "none",
		},
	}
	return auth.NewAuthorizationCodeHandler(cfg)
}

// BeginSignIn starts the sign-in of one remote OAuth server and returns the
// authorization URL that the admin opens. It sends one unauthenticated
// request to the server; a response other than HTTP 401 returns
// ErrNoChallenge. The flow runs in the background for at most 10 minutes and
// ends when CompleteSignIn delivers the code. A successful sign-in stores the
// token, records the server.signed_in activity, and restarts the server.
func (m *Manager) BeginSignIn(ctx context.Context, serverID, publicURL string) (string, error) {
	// gen is read before the row load, so a sign-out that runs before a
	// spec change (another URL or client) stops the save of this flow.
	gen := m.oauthGeneration(serverID)
	m.mu.Lock()
	// runCtx ends the flow on manager shutdown.
	runCtx := m.runCtx
	// row holds the server row; err reports a missing server.
	var row serverRow
	var err error
	if runCtx == nil {
		err = errors.New("upstream: manager not started")
	} else {
		row, err = m.loadRowLocked(serverID)
	}
	m.mu.Unlock()
	if err != nil {
		return "", err
	}
	if row.spec.Kind != KindRemote || row.spec.Remote == nil || row.spec.Remote.Auth.Type != AuthTypeOAuth {
		return "", ErrNotOAuth
	}
	// req and resp hold the unauthenticated request and its 401 challenge.
	req, resp, err := m.challenge(ctx, row)
	if err != nil {
		return "", err
	}
	// urls receives the authorization URL from the fetcher.
	urls := make(chan string, 1)
	// failed receives the outcome when the flow ends before the fetcher ran.
	failed := make(chan error, 1)
	// flow is set by the fetcher and read after Authorize, on the same goroutine.
	var flow *signInFlow
	// fetcher registers the flow under its state and waits for the code.
	fetcher := func(fctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		// u holds the parsed authorization URL with the state parameter.
		u, err := url.Parse(args.URL)
		if err != nil || u.Query().Get("state") == "" {
			return nil, errors.New("upstream: authorization url has no state")
		}
		// state is the random state that the SDK generated.
		state := u.Query().Get("state")
		flow = &signInFlow{
			serverID: serverID, expires: m.now().Add(signInTimeout),
			result: make(chan auth.AuthorizationResult, 1), done: make(chan error, 1),
		}
		m.flowsMu.Lock()
		m.flows[state] = flow
		m.flowsMu.Unlock()
		urls <- args.URL
		select {
		case res := <-flow.result:
			if res.Code == "" {
				return nil, errors.New("upstream: authorization server returned no code")
			}
			return &res, nil
		case <-fctx.Done():
			m.flowsMu.Lock()
			delete(m.flows, state)
			m.flowsMu.Unlock()
			return nil, fctx.Err()
		}
	}
	// handler runs discovery, registration, and the token exchange.
	handler, err := m.oauthHandler(ctx, row, gen, publicURL, fetcher)
	if err != nil {
		_ = resp.Body.Close()
		return "", err
	}
	// flowCtx bounds the whole flow and ends on manager shutdown.
	flowCtx, cancel := context.WithTimeout(runCtx, signInTimeout)
	go func() {
		defer cancel()
		// aerr holds the outcome of discovery, registration, and exchange.
		aerr := handler.Authorize(flowCtx, req, resp)
		if aerr == nil {
			m.signedIn(serverID, row.slug)
		} else {
			slog.Warn("upstream oauth sign-in failed", "server", serverID, "error", aerr)
		}
		if flow != nil {
			flow.done <- aerr
			return
		}
		failed <- aerr
	}()
	// wait bounds discovery and registration.
	wait := time.NewTimer(signInURLWait)
	defer wait.Stop()
	select {
	case u := <-urls:
		return u, nil
	case ferr := <-failed:
		return "", fmt.Errorf("upstream: sign-in: %w", ferr)
	case <-wait.C:
		cancel()
		return "", errors.New("upstream: sign-in: authorization server discovery timed out")
	case <-ctx.Done():
		cancel()
		return "", ctx.Err()
	}
}

// challenge sends one unauthenticated JSON-RPC request to the server and
// returns it with its HTTP 401 response, whose body the caller closes.
// Another status returns ErrNoChallenge.
func (m *Manager) challenge(ctx context.Context, row serverRow) (*http.Request, *http.Response, error) {
	// header holds the fixed server headers without the bearer token.
	header, _, err := resolveHeaders(ctx, row.spec.Remote, m.resolve)
	if err != nil {
		return nil, nil, err
	}
	// remoteURL holds the parsed endpoint whose origin receives the headers.
	remoteURL, err := url.Parse(row.spec.Remote.URL)
	if err != nil {
		return nil, nil, fmt.Errorf("upstream: remote url: %w", err)
	}
	// req holds the discover request without credentials.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, row.spec.Remote.URL,
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`))
	if err != nil {
		return nil, nil, fmt.Errorf("upstream: challenge request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	// resp holds the challenge response.
	resp, err := oauthClient(header, remoteURL).Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("upstream: challenge: %w", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return nil, nil, ErrNoChallenge
	}
	return req, resp, nil
}

// signedIn records the server.signed_in activity and restarts the server, so
// it leaves NeedsAuth, or replaces a Ready session, with the new token.
func (m *Manager) signedIn(serverID, slug string) {
	if m.activityFn != nil {
		// ctx bounds the activity write.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := m.activityFn(ctx, store.ActivityEvent{
			Actor: "admin", Type: "server.signed_in", SubjectType: "server", SubjectID: serverID,
			Summary: "Server " + slug + " signed in",
		}); err != nil {
			slog.Warn("write activity event", "type", "server.signed_in", "error", err)
		}
	}
	m.Restart(serverID)
}

// CompleteSignIn delivers the authorization response of one sign-in and
// waits for the token exchange. serverID, when set, must match the server
// of the flow. An unknown, expired, or mismatched state returns
// ErrUnknownSignIn and consumes nothing. An empty code ends the flow with an
// error, as when the authorization server denied access.
func (m *Manager) CompleteSignIn(serverID, state, code, iss string) (string, error) {
	m.flowsMu.Lock()
	// flow holds the waiting sign-in of this state.
	flow, ok := m.flows[state]
	if !ok || !m.now().Before(flow.expires) || (serverID != "" && flow.serverID != serverID) {
		m.flowsMu.Unlock()
		return "", ErrUnknownSignIn
	}
	delete(m.flows, state)
	m.flowsMu.Unlock()
	flow.result <- auth.AuthorizationResult{Code: code, State: state, Iss: iss}
	// wait bounds the token exchange.
	wait := time.NewTimer(signInExchangeWait)
	defer wait.Stop()
	select {
	case err := <-flow.done:
		return flow.serverID, err
	case <-wait.C:
		return flow.serverID, errors.New("upstream: sign-in: token exchange timed out")
	}
}

// SignOut deletes the stored OAuth state of one server and restarts it, so
// it needs a new sign-in. A token refresh that runs during the sign-out
// cannot store the token again.
func (m *Manager) SignOut(ctx context.Context, serverID string) error {
	m.oauthMu.Lock()
	m.oauthGen[serverID]++
	// err reports the delete failure.
	err := m.store.DeleteOAuthState(ctx, serverID)
	m.oauthMu.Unlock()
	if err != nil {
		return err
	}
	m.Restart(serverID)
	return nil
}
