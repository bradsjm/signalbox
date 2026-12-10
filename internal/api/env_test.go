// Test harness for the admin API tests; it holds no test.
// Contract: every API test runs against the real handler stack (httpserver
// Host check and cross-origin protection, real store, policy cache,
// upstream manager, and gateway), so the tests protect the wiring and not a
// mock of it.
// Defect: a harness that mocks the store, the session check, or the
// gateway would let a missing Security requirement, a skipped sync, or a
// wrong status pass unnoticed.
// No stronger existing test covers this: package tests of store, policy,
// upstream, and gateway stop below the HTTP admin layer.
package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/crypto/argon2"

	"signalbox/internal/docker"
	"signalbox/internal/gateway"
	"signalbox/internal/httpserver"
	"signalbox/internal/lookup"
	"signalbox/internal/policy"
	"signalbox/internal/store"
	"signalbox/internal/telemetry"
	"signalbox/internal/upstream"
	"signalbox/test/fixtures/echoserver"
)

// testPassword is the admin password of the harness admin.
const testPassword = "correct-horse-battery"

// env is one running admin API over real collaborators.
type env struct {
	// t reports harness failures.
	t *testing.T
	// ctx bounds store calls of the test.
	ctx context.Context
	// dir is the data directory of the store.
	dir string
	// st is the real store.
	st *store.Store
	// mgr supervises the remote upstreams started through the API.
	mgr *upstream.Manager
	// gw is the real gateway.
	gw *gateway.Gateway
	// cache is the real token cache.
	cache *policy.Cache
	// srv serves the real handler stack.
	srv *httptest.Server
	// setupDone feeds the Host check like serve does.
	setupDone atomic.Bool
	// capsCh receives a server ID for each capability change.
	capsCh chan string
	// mu guards bodies and upstreams.
	mu sync.Mutex
	// bodies holds every response body that the harness received.
	bodies [][]byte
	// upstreams holds the echo fixtures to close after the manager stops.
	upstreams []*httptest.Server
	// tel is the real telemetry service behind /live.
	tel *telemetry.Service
	// deltaTick drives the telemetry delta build, replacing its 250 ms ticker.
	deltaTick chan time.Time
	// keepAlive drives the SSE keep-alive comments, replacing the 15 s ticker.
	keepAlive chan time.Time
	// shutdown ends the SSE streams when a test closes it.
	shutdown chan struct{}
}

// envOpts selects the collaborators that differ between tests.
type envOpts struct {
	// rt is the container runtime, nil for Docker mode none.
	rt *docker.Runtime
	// live replaces the telemetry service behind /live when set.
	live LiveSource
	// onCall receives each call record of the gateway when set, as the
	// telemetry recorder does in cmd/signalbox.
	onCall func(gateway.CallEvent)
	// lookup replaces the registry client of the /lookup operations when set.
	lookup lookup.Client
}

// resp is one HTTP response of the harness.
type resp struct {
	// status is the HTTP status code.
	status int
	// body is the raw response body.
	body []byte
	// header holds the response headers.
	header http.Header
}

// newEnv starts the stack with an empty store and no admin.
func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvOpts(t, envOpts{})
}

// newEnvOpts starts the stack with the collaborators of opts.
func newEnvOpts(t *testing.T, opts envOpts) *env {
	t.Helper()
	// e holds the harness under construction.
	e := &env{
		t: t, ctx: context.Background(), dir: t.TempDir(), capsCh: make(chan string, 64),
		deltaTick: make(chan time.Time), keepAlive: make(chan time.Time), shutdown: make(chan struct{}),
	}
	// st holds the real store.
	st, err := store.Open(e.ctx, e.dir)
	if err != nil {
		t.Fatalf("store.Open() = %v", err)
	}
	e.st = st
	t.Cleanup(func() { _ = st.Close() })
	// telCtx ends the telemetry loops before its final flush.
	telCtx, stopTel := context.WithCancel(e.ctx)
	e.tel = telemetry.New(st, telemetry.WithTickers(telemetry.Tickers{Delta: e.deltaTick}))
	go e.tel.Run(telCtx)
	t.Cleanup(func() {
		stopTel()
		_ = e.tel.Close(context.Background())
	})
	// live is the source behind /live.
	var live LiveSource = e.tel
	if opts.live != nil {
		live = opts.live
	}
	// cache holds the real token cache.
	cache := policy.NewCache(st)
	e.cache = cache
	if err := cache.Reload(e.ctx); err != nil {
		t.Fatalf("cache.Reload() = %v", err)
	}
	// Registered first, so LIFO closes the fixtures after the manager stops.
	t.Cleanup(func() {
		// u holds one echo fixture server.
		for _, u := range e.upstreams {
			u.Close()
		}
	})
	// gwHolder carries the gateway into the manager callback.
	var gwHolder *gateway.Gateway
	e.mgr = upstream.New(st, opts.rt, st.RevealSecret,
		func(serverID string) {
			if gwHolder != nil {
				_ = gwHolder.SyncServer(context.Background(), serverID)
			}
			e.capsCh <- serverID
		},
		func(string, upstream.State, bool) {},
		upstream.WithProgressHandler(func(serverID string, pctx context.Context, req *mcp.ProgressNotificationClientRequest) {
			if gwHolder != nil {
				gwHolder.OnUpstreamProgress(pctx, serverID, req)
			}
		}),
	)
	// gwOpts holds the gateway options of opts.
	var gwOpts []gateway.Option
	if opts.onCall != nil {
		gwOpts = append(gwOpts, gateway.WithOnCall(opts.onCall))
	}
	e.gw = gateway.New(st, cache, e.mgr, "test", gwOpts...)
	gwHolder = e.gw
	if err := e.mgr.Start(e.ctx); err != nil {
		t.Fatalf("mgr.Start() = %v", err)
	}
	t.Cleanup(func() {
		// stopCtx bounds the supervisor teardown.
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = e.mgr.Stop(stopCtx)
	})
	if err := e.gw.SyncAll(e.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// handler holds the real mux with Host check and cross-origin protection.
	handler := httpserver.New(httpserver.Config{PublicURL: "http://127.0.0.1:8080"}, httpserver.Deps{
		Mount: func(mux *http.ServeMux) {
			mux.Handle("/mcp", e.gw.Handler())
			// deps holds the admin API dependencies, shared with the Signalbox tools as in cmd/signalbox.
			deps := Deps{
				Store: st, Policy: cache, Gateway: e.gw, Upstream: e.mgr,
				PublicURL: "http://127.0.0.1:8080", Version: "test-1.2.3", StartedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				OnSetup: func() { e.setupDone.Store(true) }, Live: live, Lookup: opts.lookup, Docker: opts.rt, KeepAlive: e.keepAlive, Done: e.shutdown,
			}
			e.gw.SetSystemTools(NewSystemTools(Mount(mux, deps), deps))
		},
		SetupDone: e.setupDone.Load,
		Ping:      st.Ping,
		// ExtraAllowedHosts mirrors cmd/signalbox: the stored extra hosts and
		// the stored public URL host.
		ExtraAllowedHosts: func(ctx context.Context) []string {
			raw, _ := st.GetSetting(ctx, store.SettingExtraAllowedHosts)
			hosts := httpserver.ParseExtraHosts(raw)
			if stored, err := st.GetSetting(ctx, store.SettingPublicURL); err == nil {
				if u, uerr := url.Parse(stored); uerr == nil && u.Hostname() != "" {
					hosts = append(hosts, u.Hostname())
				}
			}
			return hosts
		},
	})
	e.srv = httptest.NewServer(handler)
	t.Cleanup(e.srv.Close)
	t.Cleanup(e.gw.Close)
	return e
}

// do sends one request with an optional JSON body and session cookie.
func (e *env) do(method, path string, body any, cookie string, headers ...string) resp {
	e.t.Helper()
	// reader holds the request body.
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal body = %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	// ctx bounds the request, so an SSE route that loses its auth check fails fast instead of hanging.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// req holds the request.
	req, err := http.NewRequestWithContext(ctx, method, e.srv.URL+path, reader)
	if err != nil {
		e.t.Fatalf("NewRequest = %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	}
	for i := 0; i+1 < len(headers); i += 2 {
		// Go sends req.Host, not a Host entry in the header map.
		if headers[i] == "Host" {
			req.Host = headers[i+1]
			continue
		}
		req.Header.Set(headers[i], headers[i+1])
	}
	// res holds the response.
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s = %v", method, path, err)
	}
	defer res.Body.Close()
	// buf holds the response body.
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	e.mu.Lock()
	e.bodies = append(e.bodies, buf.Bytes())
	e.mu.Unlock()
	return resp{status: res.StatusCode, body: buf.Bytes(), header: res.Header}
}

// decode unmarshals the response body into v.
func (r resp) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %q = %v", r.body, err)
	}
}

// locations returns the problem-detail error locations of the response.
func (r resp) locations(t *testing.T) []string {
	t.Helper()
	// p holds the problem details.
	var p struct {
		Errors []struct {
			Location string `json:"location"`
		} `json:"errors"`
	}
	r.decode(t, &p)
	// out holds the distinct locations in first-seen order.
	var out []string
	// seen marks the locations already listed.
	seen := map[string]bool{}
	// e holds one error entry.
	for _, e := range p.Errors {
		if !seen[e.Location] {
			seen[e.Location] = true
			out = append(out, e.Location)
		}
	}
	return out
}

// cheapHash returns a valid PHC hash with tiny cost, so most tests log in
// without paying for the 19 MiB production parameters. verifyPassword reads
// the cost from the hash, so this exercises the same verify path.
func cheapHash(password string) string {
	// salt is a fixed test salt.
	salt := []byte("0123456789abcdef")
	// key holds the derived key at minimal cost.
	key := argon2.IDKey([]byte(password), salt, 1, 64, 1, 16)
	return fmt.Sprintf("$argon2id$v=19$m=64,t=1,p=1$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// admin creates the admin with a cheap hash when absent and marks setup done.
func (e *env) admin() {
	e.t.Helper()
	if has, _ := e.st.HasAdmin(e.ctx); !has {
		if err := e.st.CreateFirstAdmin(e.ctx, []byte(cheapHash(testPassword)), ""); err != nil {
			e.t.Fatalf("CreateFirstAdmin() = %v", err)
		}
	}
	e.setupDone.Store(true)
}

// login returns the raw session cookie value of a fresh admin session.
func (e *env) login() string {
	e.t.Helper()
	e.admin()
	// r holds the login response.
	r := e.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"password": testPassword}, "")
	if r.status != http.StatusNoContent {
		e.t.Fatalf("login status = %d, want 204: %s", r.status, r.body)
	}
	// c holds one response cookie.
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if c.Name == cookieName {
			return c.Value
		}
	}
	e.t.Fatalf("login set no %s cookie", cookieName)
	return ""
}

// echoSpec returns a remote ServerSpec body that points at url.
func echoSpec(url string) map[string]any {
	return map[string]any{
		"kind": "remote", "env": []any{},
		"remote": map[string]any{
			"url": url, "transport": "streamable-http", "headers": []any{},
			"auth": map[string]any{"type": "none"},
		},
	}
}

// addRemote creates one remote server on a new echo fixture through the API
// and waits until the manager cached its tools. It returns the server ID.
func (e *env) addRemote(cookie, slug string, profileIDs ...string) string {
	e.t.Helper()
	// fixture serves the echo tools of one server.
	fixture := httptest.NewServer(echoserver.Handler(echoserver.New("both"), "both"))
	e.mu.Lock()
	e.upstreams = append(e.upstreams, fixture)
	e.mu.Unlock()
	if profileIDs == nil {
		profileIDs = []string{}
	}
	// r holds the create response.
	r := e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": slug, "displayName": slug, "enabled": true, "profileIds": profileIDs, "spec": echoSpec(fixture.URL),
	}, cookie)
	if r.status != http.StatusCreated {
		e.t.Fatalf("create server %s status = %d: %s", slug, r.status, r.body)
	}
	// created holds the new server ID.
	var created struct {
		ID string `json:"id"`
	}
	r.decode(e.t, &created)
	e.waitCaps(created.ID)
	return created.ID
}

// waitCaps blocks until the manager reports capabilities for the server.
func (e *env) waitCaps(id string) {
	e.t.Helper()
	// deadline bounds the wait.
	deadline := time.After(30 * time.Second)
	for {
		select {
		case got := <-e.capsCh:
			if got == id {
				return
			}
		case <-deadline:
			e.t.Fatalf("timed out waiting for capabilities of %s", id)
		}
	}
}

// noneOf fails when any response body that the harness received contains needle.
func (e *env) noneOf(needles ...string) {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	// b holds one received body.
	for _, b := range e.bodies {
		// n holds one forbidden text.
		for _, n := range needles {
			if strings.Contains(string(b), n) {
				e.t.Fatalf("response body leaked %q: %s", n, b)
			}
		}
	}
}

// occurrences counts the received response bodies that contain needle.
func (e *env) occurrences(needle string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	// n counts the matching bodies.
	n := 0
	// b holds one received body.
	for _, b := range e.bodies {
		if strings.Contains(string(b), needle) {
			n++
		}
	}
	return n
}

// bearerTransport adds one Authorization header to every request.
type bearerTransport struct {
	// token is the client token.
	token string
}

// RoundTrip implements http.RoundTripper.
func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// dup carries the request with the bearer token.
	dup := r.Clone(r.Context())
	dup.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(dup)
}

// dial connects one downstream MCP client to /mcp with a bearer token.
func (e *env) dial(token string, legacy bool) (*mcp.ClientSession, error) {
	return e.dialWith(token, legacy, nil)
}

// dialWith connects one downstream MCP client with client options.
func (e *env) dialWith(token string, legacy bool, clientOpts *mcp.ClientOptions) (*mcp.ClientSession, error) {
	// c holds the downstream client.
	c := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0"}, clientOpts)
	// opts selects the legacy protocol version when asked.
	var opts *mcp.ClientSessionOptions
	if legacy {
		opts = &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"}
	}
	return c.Connect(e.ctx, &mcp.StreamableClientTransport{
		Endpoint: e.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{token: token}},
	}, opts)
}

// toolNames lists the tool names that one session sees.
func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	// res holds the tools list result.
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools() = %v", err)
	}
	// names holds the tool names in listed order.
	names := []string{}
	// tool holds one listed tool.
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// dbPath returns the SQLite file of the harness store for direct row checks.
func (e *env) dbPath() string {
	return filepath.Join(e.dir, "signalbox.db")
}
