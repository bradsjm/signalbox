// Contract: the gateway exposes the union of enabled upstream tools,
// prompts, and resources per profile with prefixed deterministic names,
// forwards calls with error and MRTR pass-through, reports denied and
// unknown names, and sends each profile's current instructions to both eras.
// Defect: a wrong name map, a dropped prefix, a wrapped upstream error, or a
// missing state binding silently misroutes or hides failures; instructions
// that miss an era, leak another profile's servers, drop the upstream text,
// or keep a stale description mislead the client's model. No stronger test
// covers it: policy tests stop at the view, and upstream tests stop at the
// cached lists.
//
// Progress must stay on its own live stream when clients reuse a token.
// Keying by that token alone crosses streams. The prompt and resource
// cases use separate tokens and do not test concurrent calls.
package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/policy"
	"signalbox/internal/store"
	"signalbox/internal/store/db"
	"signalbox/internal/upstream"
	"signalbox/test/fixtures/echoserver"
)

// testUpstream is one httptest echo server registered as a remote upstream.
type testUpstream struct {
	// id is the server row ID.
	id string
	// slug prefixes the exposed names.
	slug string
	// fixture is the shared echo server, mutated by add_tool calls.
	fixture *mcp.Server
	// http serves the fixture.
	http *httptest.Server
}

// testEnv is one running gateway with real upstreams and a real manager.
type testEnv struct {
	// ctx bounds the test lifetime.
	ctx context.Context
	// st is the temp store.
	st *store.Store
	// cache is the reloaded policy cache.
	cache *policy.Cache
	// mgr supervises the test upstreams.
	mgr *upstream.Manager
	// gw is the gateway under test.
	gw *Gateway
	// down serves the gateway Handler.
	down *httptest.Server
	// url is the downstream endpoint.
	url string
	// capsCh receives one server ID per capability change.
	capsCh chan string
	// stateCh receives supervisor state changes.
	stateCh chan stateChange
	// calls receives one call event per finished downstream request.
	calls chan CallEvent
	// seen receives one Seen per request or notification from a known client.
	seen chan Seen
	// flight receives one flightEvent per in-flight change.
	flight chan flightEvent
	// upstreams maps server IDs to fixtures.
	upstreams map[string]*testUpstream
	// era is the fixture era of new upstreams: both or legacy.
	era string
}

// stateChange is one supervisor state notification.
type stateChange struct {
	// id is the server ID.
	id string
	// state is the new state.
	state upstream.State
}

// newTestEnv builds one gateway over nUp echo upstreams with slugs
// aaa, bbb, and so on. The default profile keeps its all-servers rule.
func newTestEnv(t *testing.T, nUp int) *testEnv {
	t.Helper()
	// ctx bounds the test lifetime.
	ctx := context.Background()
	// st holds the temp store for servers, profiles, and clients.
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("store.Open() = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return newTestEnvOnStore(t, ctx, st, nUp)
}

// newTestEnvOnStore builds one gateway over nUp echo upstreams on an
// existing store. Tests with a pre-seeded store, such as a master key
// mismatch, use it instead of newTestEnv.
func newTestEnvOnStore(t *testing.T, ctx context.Context, st *store.Store, nUp int) *testEnv {
	return newTestEnvEra(t, ctx, st, nUp, "both")
}

// newTestEnvEra builds one gateway over nUp echo upstreams of one fixture
// era: both (modern upstreams) or legacy.
func newTestEnvEra(t *testing.T, ctx context.Context, st *store.Store, nUp int, era string) *testEnv {
	// env holds the servers and channels under construction.
	env := &testEnv{
		era: era,
		ctx: ctx, st: st, capsCh: make(chan string, 64),
		stateCh: make(chan stateChange, 64), calls: make(chan CallEvent, 512),
		seen: make(chan Seen, 512), flight: make(chan flightEvent, 512),
		upstreams: map[string]*testUpstream{},
	}
	// slugs holds the deterministic upstream slugs.
	slugs := []string{"aaa", "bbb", "ccc", "ddd"}
	// i counts the created upstreams.
	for i := 0; i < nUp; i++ {
		// slug holds the exposed-name prefix of this upstream.
		slug := slugs[i%len(slugs)]
		// id holds the server row ID.
		id := "srv-" + slug
		env.addUpstream(t, id, slug)
	}
	// cache holds the reloaded token map.
	env.cache = policy.NewCache(st)
	if err := env.cache.Reload(ctx); err != nil {
		t.Fatalf("cache.Reload() = %v", err)
	}
	// gwHolder carries the gateway into the manager callbacks.
	var gwHolder *Gateway
	// mgr supervises the remote upstreams without Docker.
	env.mgr = upstream.New(st, nil, st.RevealSecret,
		func(serverID string) {
			if gwHolder != nil {
				// syncErr reports the downstream re-sync failure for the log.
				if syncErr := gwHolder.SyncServer(context.Background(), serverID); syncErr != nil {
					t.Logf("SyncServer(%s) = %v", serverID, syncErr)
				}
			}
			env.capsCh <- serverID
		},
		func(serverID string, state upstream.State, _ bool) {
			env.stateCh <- stateChange{id: serverID, state: state}
		},
		upstream.WithProgressHandler(func(serverID string, pctx context.Context, req *mcp.ProgressNotificationClientRequest) {
			if gwHolder != nil {
				gwHolder.OnUpstreamProgress(pctx, serverID, req)
			}
		}),
		upstream.WithElicitationBridge(func(ectx context.Context, serverID string, params *mcp.ElicitParams) (*mcp.ElicitResult, error) {
			return gwHolder.BridgeElicitation(ectx, serverID, params)
		}),
	)
	// gw terminates the downstream endpoint for the test.
	env.gw = New(st, env.cache, env.mgr, "test", WithOnCall(func(ev CallEvent) {
		env.calls <- ev
	}), WithOnSeen(func(s Seen) {
		select {
		case env.seen <- s:
		default:
		}
	}), WithOnInFlight(func(clientID, serverID string, delta int) {
		select {
		case env.flight <- flightEvent{clientID, serverID, delta}:
		default:
		}
	}))
	gwHolder = env.gw
	if err := env.mgr.Start(ctx); err != nil {
		t.Fatalf("mgr.Start() = %v", err)
	}
	t.Cleanup(func() {
		// stopCtx bounds the supervisor teardown.
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = env.mgr.Stop(stopCtx)
	})
	// seen holds the upstream IDs with stored capabilities. The wait
	// collects a set because arrivals come in any order.
	seen := map[string]bool{}
	// capsTimeout bounds the initial capability wait.
	capsTimeout := time.After(30 * time.Second)
	for len(seen) < len(env.upstreams) {
		select {
		case id := <-env.capsCh:
			seen[id] = true
		case <-capsTimeout:
			t.Fatalf("timed out waiting for capabilities, got %v", seen)
		}
	}
	if err := env.gw.SyncAll(ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// down serves the gateway handler for real downstream clients.
	env.down = httptest.NewServer(env.gw.Handler())
	t.Cleanup(env.down.Close)
	env.url = env.down.URL + "/mcp"
	return env
}

// addUpstream registers one echo fixture as a remote server row.
func (env *testEnv) addUpstream(t *testing.T, id, slug string) {
	t.Helper()
	// fixture holds the echo server shared by the test and the gateway.
	fixture := echoserver.New(env.era)
	// srv holds the httptest server for the fixture.
	srv := httptest.NewServer(echoserver.Handler(fixture, env.era))
	// Registered before the manager shutdown cleanup, so LIFO runs it
	// after mgr.Stop ends the gateway listen streams to this fixture.
	t.Cleanup(srv.Close)
	// spec holds the remote server spec for the row.
	spec, err := json.Marshal(upstream.ServerSpec{
		Kind: upstream.KindRemote,
		Remote: &upstream.RemoteSource{
			URL: srv.URL, Transport: upstream.TransportStreamableHTTP,
			Headers: []upstream.HeaderVar{}, Auth: upstream.RemoteAuth{Type: upstream.AuthTypeNone},
		},
		Env: []upstream.EnvVar{},
	})
	if err != nil {
		t.Fatalf("marshal spec = %v", err)
	}
	// createErr reports the server row insertion failure.
	if createErr := env.st.CreateServer(env.ctx, store.CreateServerParams{
		ID: id, Slug: slug, DisplayName: slug, Kind: upstream.KindRemote,
		Enabled: true, Spec: string(spec), CallTimeoutMs: 120000,
	}); createErr != nil {
		t.Fatalf("CreateServer(%s) = %v", id, createErr)
	}
	env.upstreams[id] = &testUpstream{id: id, slug: slug, fixture: fixture, http: srv}
}

// addClient creates one client with a literal token on a profile.
func (env *testEnv) addClient(t *testing.T, id, profileID, token string) {
	t.Helper()
	// sum holds the SHA-256 digest of the token for the client row.
	sum := sha256.Sum256([]byte(token))
	if err := env.st.CreateClient(env.ctx, store.CreateClientParams{
		ID: id, Name: id, ProfileID: profileID, TokenHash: sum[:], TokenPrefix: "sb_test",
	}); err != nil {
		t.Fatalf("CreateClient(%s) = %v", id, err)
	}
	if err := env.cache.Reload(env.ctx); err != nil {
		t.Fatalf("cache.Reload() = %v", err)
	}
}

// addProfile creates one profile with server rules for the given servers.
func (env *testEnv) addProfile(t *testing.T, id, name string, serverIDs ...string) {
	t.Helper()
	if err := env.st.CreateProfile(env.ctx, id, name); err != nil {
		t.Fatalf("CreateProfile(%s) = %v", id, err)
	}
	// rules holds one server rule per server ID.
	var rules []store.ProfileRuleInput
	// sid holds one server ID for the rule.
	for _, sid := range serverIDs {
		rules = append(rules, store.ProfileRuleInput{Kind: policy.RuleServer, ServerID: sid})
	}
	if err := env.st.ReplaceProfileRules(env.ctx, id, rules); err != nil {
		t.Fatalf("ReplaceProfileRules(%s) = %v", id, err)
	}
}

// waitForCall waits for one call event matching name and outcome.
func waitForCall(t *testing.T, what string, timeout time.Duration, ch <-chan CallEvent, name, outcome string) CallEvent {
	t.Helper()
	// timeoutCh bounds the wait; it fires only when the event never comes.
	timeoutCh := time.After(timeout)
	for {
		select {
		case ev := <-ch:
			if ev.Name == name && ev.Outcome == outcome {
				return ev
			}
		case <-timeoutCh:
			t.Fatalf("timed out waiting for call %s %s", what, outcome)
			return CallEvent{}
		}
	}
}

// waitForState waits for one supervisor state of a server.
func waitForState(t *testing.T, what string, timeout time.Duration, ch <-chan stateChange, id string, want upstream.State) {
	t.Helper()
	// timeoutCh bounds the wait; it fires only when the state never comes.
	timeoutCh := time.After(timeout)
	for {
		select {
		case got := <-ch:
			if got.id == id && got.state == want {
				return
			}
		case <-timeoutCh:
			t.Fatalf("timed out waiting for %s state %s", what, want)
		}
	}
}

// drainCalls empties the call event channel.
func drainCalls(ch chan CallEvent) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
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

// httpClient returns a client that always sends the token.
func httpClient(token string) *http.Client {
	return &http.Client{Transport: bearerTransport{token: token}}
}

// dialModern connects one modern downstream client with the given options.
func dialModern(t *testing.T, url, token string, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	// impl names the test client for the agent label.
	impl := &mcp.Implementation{Name: "test-client", Version: "1.0"}
	// c holds the downstream client.
	c := mcp.NewClient(impl, opts)
	// cs holds the connected modern session.
	cs, err := c.Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: url, HTTPClient: httpClient(token)}, nil)
	if err != nil {
		t.Fatalf("modern Connect() = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// dialLegacy connects one legacy downstream client.
func dialLegacy(t *testing.T, url, token string, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	// c holds the downstream client.
	c := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0"}, opts)
	// cs holds the connected legacy session.
	cs, err := c.Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: url, HTTPClient: httpClient(token)},
		&mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		t.Fatalf("legacy Connect() = %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// toolNames lists the tool names of one session in order.
func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	// res holds the tools list result.
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools() = %v", err)
	}
	// names holds the tool names in listed order.
	var names []string
	// tool holds one listed tool for the name.
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// callText calls one tool and returns the single text result.
func callText(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	// res holds the tool result.
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s) = %v", name, err)
	}
	return res
}

// textOf returns the single text part of one tool result.
func textOf(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("len(Content) = %d, want 1", len(res.Content))
	}
	// text holds the single text content.
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("Content[0] = %T, want *TextContent", res.Content[0])
	}
	return text.Text
}

// joinNames renders names for failure messages.
func joinNames(names []string) string {
	return "[" + strings.Join(names, " ") + "]"
}

// equalNames reports whether two name lists match exactly, order included.
func equalNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	// i holds the position; n holds one name for comparison.
	for i, n := range a {
		if n != b[i] {
			return false
		}
	}
	return true
}

// callCode extracts the JSON-RPC code of one call error.
func callCode(t *testing.T, err error) int64 {
	t.Helper()
	// jerr holds the JSON-RPC error of the failed call.
	var jerr *jsonrpc.Error
	if !errors.As(err, &jerr) {
		t.Fatalf("CallTool err = %v (%T), want *jsonrpc.Error", err, err)
	}
	return jerr.Code
}

// TestGateway_ListCall_BothEras checks A1 and A2: a modern and a legacy
// client each list the prefixed tools of two upstreams in exact sorted
// order and call echo on each with matching results.
func TestGateway_ListCall_BothEras(t *testing.T) {
	// env holds two echo upstreams behind the default all-servers profile.
	env := newTestEnv(t, 2)
	// want holds the exact exposed tool names in deterministic order.
	want := []string{
		"aaa__add_tool", "aaa__ask_name", "aaa__echo", "aaa__fail", "aaa__progress", "aaa__slow",
		"bbb__add_tool", "bbb__ask_name", "bbb__echo", "bbb__fail", "bbb__progress", "bbb__slow",
	}
	env.addClient(t, "c1", "default", "token-a1-list-call")
	// modern lists the tools in order.
	modern := dialModern(t, env.url, "token-a1-list-call", nil)
	if got := toolNames(t, modern); !equalNames(got, want) {
		t.Fatalf("modern tools = %s, want %s", joinNames(got), joinNames(want))
	}
	// legacy lists the same tools in order.
	legacy := dialLegacy(t, env.url, "token-a1-list-call", nil)
	if got := toolNames(t, legacy); !equalNames(got, want) {
		t.Fatalf("legacy tools = %s, want %s", joinNames(got), joinNames(want))
	}
	// echo on the first upstream returns its argument.
	if got := textOf(t, callText(t, modern, "aaa__echo", map[string]any{"text": "hello-a"})); got != "hello-a" {
		t.Fatalf("aaa__echo = %q, want %q", got, "hello-a")
	}
	// echo on the second upstream returns its argument.
	if got := textOf(t, callText(t, legacy, "bbb__echo", map[string]any{"text": "hello-b"})); got != "hello-b" {
		t.Fatalf("bbb__echo = %q, want %q", got, "hello-b")
	}
	// ok events report both calls with the test client label.
	waitForCall(t, "aaa__echo ok", 10*time.Second, env.calls, "aaa__echo", OutcomeOK)
	// ev holds the legacy call event for the agent check.
	ev := waitForCall(t, "bbb__echo ok", 10*time.Second, env.calls, "bbb__echo", OutcomeOK)
	if ev.AgentName != "test-client" || ev.ClientID != "c1" || ev.Era != EraLegacy || ev.ServerID != "srv-bbb" {
		t.Fatalf("legacy event = %+v, want agent test-client client c1 era legacy server srv-bbb", ev)
	}
	// prompts list with the same prefix rule and order.
	prompts, err := modern.ListPrompts(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListPrompts() = %v", err)
	}
	// pnames holds the listed prompt names.
	var pnames []string
	// p holds one listed prompt for the name.
	for _, p := range prompts.Prompts {
		pnames = append(pnames, p.Name)
	}
	if wantPrompts := []string{"aaa__greeting", "bbb__greeting"}; !equalNames(pnames, wantPrompts) {
		t.Fatalf("prompts = %s, want %s", joinNames(pnames), joinNames(wantPrompts))
	}
	// prompts/get forwards to the upstream prompt.
	gotPrompt, err := modern.GetPrompt(context.Background(), &mcp.GetPromptParams{
		Name: "aaa__greeting", Arguments: map[string]string{"who": "Ada"},
	})
	if err != nil {
		t.Fatalf("GetPrompt() = %v", err)
	}
	if len(gotPrompt.Messages) != 1 {
		t.Fatalf("len(Messages) = %d, want 1", len(gotPrompt.Messages))
	}
	// ptext holds the prompt message text.
	ptext, ok := gotPrompt.Messages[0].Content.(*mcp.TextContent)
	if !ok || ptext.Text != "Hello Ada" {
		t.Fatalf("prompt message = %+v, want Hello Ada", gotPrompt.Messages[0].Content)
	}
	// resources route by owner: both upstreams list echo://info, so the
	// first slug wins and serves the single routed URI.
	resources, err := modern.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListResources() = %v", err)
	}
	// uris holds the listed resource URIs.
	var uris []string
	// r holds one listed resource for the URI.
	for _, r := range resources.Resources {
		uris = append(uris, r.URI)
	}
	if wantURIs := []string{"echo://info"}; !equalNames(uris, wantURIs) {
		t.Fatalf("resources = %s, want %s", joinNames(uris), joinNames(wantURIs))
	}
	// resources/read forwards the unchanged URI to the owner.
	gotRes, err := modern.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://info"})
	if err != nil {
		t.Fatalf("ReadResource() = %v", err)
	}
	if len(gotRes.Contents) != 1 || gotRes.Contents[0].Text != "echo info" {
		t.Fatalf("resource contents = %+v, want echo info", gotRes.Contents)
	}
	// template reads route to the owner of the template match.
	gotItem, err := modern.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://item/7"})
	if err != nil {
		t.Fatalf("ReadResource(item) = %v", err)
	}
	if len(gotItem.Contents) != 1 || gotItem.Contents[0].Text != "item echo://item/7" {
		t.Fatalf("template contents = %+v, want item echo://item/7", gotItem.Contents)
	}
}

// TestGateway_DeniedUnknown checks A6: two clients on different profiles
// each see only their tools, a call to another profile's tool fails with
// JSON-RPC -32602 and a denied event, and a nonexistent name is unknown.
func TestGateway_DeniedUnknown(t *testing.T) {
	// env holds two echo upstreams for two isolated profiles.
	env := newTestEnv(t, 2)
	env.addProfile(t, "pa", "PA", "srv-aaa")
	env.addProfile(t, "pb", "PB", "srv-bbb")
	env.addClient(t, "ca", "pa", "token-a6-a")
	env.addClient(t, "cb", "pb", "token-a6-b")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// ca sees only the aaa tools.
	ca := dialModern(t, env.url, "token-a6-a", nil)
	wantA := []string{"aaa__add_tool", "aaa__ask_name", "aaa__echo", "aaa__fail", "aaa__progress", "aaa__slow"}
	if got := toolNames(t, ca); !equalNames(got, wantA) {
		t.Fatalf("ca tools = %s, want %s", joinNames(got), joinNames(wantA))
	}
	// cb calls a tool of another profile: JSON-RPC -32602 and denied.
	cb := dialModern(t, env.url, "token-a6-b", nil)
	_, err := cb.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__echo", Arguments: map[string]any{}})
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("denied code = %d, want -32602", code)
	}
	// denied names the exposed tool and the owning server.
	denied := waitForCall(t, "denied", 10*time.Second, env.calls, "aaa__echo", OutcomeDenied)
	if denied.ClientID != "cb" || denied.ServerID != "srv-aaa" || denied.Kind != KindTool {
		t.Fatalf("denied event = %+v, want client cb server srv-aaa kind tool", denied)
	}
	// cb calls a name that exists nowhere: JSON-RPC -32602 and unknown.
	_, err = cb.CallTool(context.Background(), &mcp.CallToolParams{Name: "zzz__nope", Arguments: map[string]any{}})
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("unknown code = %d, want -32602", code)
	}
	// unknown carries no owner server.
	unknown := waitForCall(t, "unknown", 10*time.Second, env.calls, "zzz__nope", OutcomeUnknown)
	if unknown.ServerID != "" || unknown.ClientID != "cb" {
		t.Fatalf("unknown event = %+v, want empty server client cb", unknown)
	}
}

// catalogLines returns the server catalog lines of an instructions text:
// the lines that start with "- ", in order.
func catalogLines(instructions string) []string {
	// out holds the catalog lines in order.
	var out []string
	// line holds one instructions line.
	for _, line := range strings.Split(instructions, "\n") {
		if strings.HasPrefix(line, "- ") {
			out = append(out, line)
		}
	}
	return out
}

// TestGateway_Instructions checks that modern and legacy clients receive
// their profile's instructions: one catalog line per included server with
// its prefix, the upstream instructions captured from each included server,
// and a changed description after the next sync.
func TestGateway_Instructions(t *testing.T) {
	// env holds two echo upstreams; the fixture sends fixed instructions.
	env := newTestEnv(t, 2)
	env.addProfile(t, "pb", "PB", "srv-bbb")
	env.addClient(t, "c-all", "default", "token-instr-all")
	env.addClient(t, "c-b", "pb", "token-instr-b")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// sessions holds one modern and one legacy session of the all-servers client.
	sessions := map[string]*mcp.ClientSession{
		"modern": dialModern(t, env.url, "token-instr-all", nil),
		"legacy": dialLegacy(t, env.url, "token-instr-all", nil),
	}
	// era names one session; cs holds it.
	for era, cs := range sessions {
		// got holds the instructions that the session received.
		got := cs.InitializeResult().Instructions
		if lines := catalogLines(got); !equalNames(lines, []string{"- aaa__ (aaa)", "- bbb__ (bbb)"}) {
			t.Fatalf("%s catalog = %q, want aaa__ and bbb__ lines", era, lines)
		}
		if n := strings.Count(got, echoserver.Instructions); n != 2 {
			t.Fatalf("%s upstream instructions count = %d, want 2 in %q", era, n, got)
		}
	}
	// onlyB holds the instructions of the client whose profile includes bbb only.
	onlyB := dialModern(t, env.url, "token-instr-b", nil).InitializeResult().Instructions
	if lines := catalogLines(onlyB); !equalNames(lines, []string{"- bbb__ (bbb)"}) {
		t.Fatalf("profile pb catalog = %q, want only the bbb__ line", lines)
	}
	if n := strings.Count(onlyB, echoserver.Instructions); n != 1 {
		t.Fatalf("profile pb upstream instructions count = %d, want 1", n)
	}
	// row holds the bbb server for the description update.
	row, err := env.st.GetServer(env.ctx, "srv-bbb")
	if err != nil {
		t.Fatalf("GetServer() = %v", err)
	}
	if err := env.st.UpdateServer(env.ctx, row.ID, store.UpdateServerParams{
		DisplayName: row.DisplayName, Description: "Echo tools\n  for tests.", Icon: row.Icon, Kind: row.Kind,
		Enabled: true, Spec: row.Spec, CallTimeoutMs: row.CallTimeoutMs,
	}); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// updated holds the instructions of a new session after the sync.
	updated := dialLegacy(t, env.url, "token-instr-b", nil).InitializeResult().Instructions
	if lines := catalogLines(updated); !equalNames(lines, []string{"- bbb__ (bbb): Echo tools for tests."}) {
		t.Fatalf("updated catalog = %q, want the bbb__ line with the one-line description", lines)
	}
}

// TestGateway_ProfileSync checks that add_tool on an upstream reaches the
// modern and legacy clients of profiles that include the server, and not
// the clients of a profile that does not, and that the new tool is listed.
func TestGateway_ProfileSync(t *testing.T) {
	// env holds one echo upstream for an included and an excluded profile.
	env := newTestEnv(t, 1)
	env.addProfile(t, "pinc", "Included", "srv-aaa")
	env.addProfile(t, "pexc", "Excluded")
	env.addClient(t, "cinc", "pinc", "token-sync-inc")
	env.addClient(t, "cexc", "pexc", "token-sync-exc")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// incChanged receives list_changed for the included modern client.
	incChanged := make(chan struct{}, 16)
	// incLegacyChanged receives list_changed for the included legacy client.
	incLegacyChanged := make(chan struct{}, 16)
	// excChanged counts list_changed for the excluded client; it must stay empty.
	excChanged := make(chan struct{}, 16)
	// incChangedHandler records one notification per list change.
	incChangedHandler := func(context.Context, *mcp.ToolListChangedRequest) {
		incChanged <- struct{}{}
	}
	// incLegacyChangedHandler records one legacy notification per change.
	incLegacyChangedHandler := func(context.Context, *mcp.ToolListChangedRequest) {
		incLegacyChanged <- struct{}{}
	}
	// excChangedHandler records excluded-profile notifications, which are forbidden.
	excChangedHandler := func(context.Context, *mcp.ToolListChangedRequest) {
		excChanged <- struct{}{}
	}
	// inc is the included modern client; legacy is its legacy sibling.
	inc := dialModern(t, env.url, "token-sync-inc", &mcp.ClientOptions{ToolListChangedHandler: incChangedHandler})
	legacy := dialLegacy(t, env.url, "token-sync-inc", &mcp.ClientOptions{ToolListChangedHandler: incLegacyChangedHandler})
	// exc is the excluded modern client.
	exc := dialModern(t, env.url, "token-sync-exc", &mcp.ClientOptions{ToolListChangedHandler: excChangedHandler})
	// excluded sees no tools.
	if got := toolNames(t, exc); len(got) != 0 {
		t.Fatalf("excluded tools = %s, want []", joinNames(got))
	}
	// add_tool on the upstream adds zeta: the gateway refreshes on the
	// upstream notification and re-syncs the profile servers.
	if got := textOf(t, callText(t, inc, "aaa__add_tool", map[string]any{"name": "zeta"})); got != "added zeta" {
		t.Fatalf("add_tool = %q, want added zeta", got)
	}
	// both included clients hear list_changed through the gateway.
	waitForStruct(t, "modern list_changed", 20*time.Second, incChanged)
	waitForStruct(t, "legacy list_changed", 20*time.Second, incLegacyChanged)
	// the new tool is listed and callable through the gateway.
	if got := toolNames(t, inc); !equalNames(got, []string{
		"aaa__add_tool", "aaa__ask_name", "aaa__echo", "aaa__fail", "aaa__progress", "aaa__slow", "aaa__zeta",
	}) {
		t.Fatalf("synced tools = %s", joinNames(got))
	}
	// the legacy sibling lists the new tool too.
	if got := toolNames(t, legacy); !equalNames(got, []string{
		"aaa__add_tool", "aaa__ask_name", "aaa__echo", "aaa__fail", "aaa__progress", "aaa__slow", "aaa__zeta",
	}) {
		t.Fatalf("legacy synced tools = %s", joinNames(got))
	}
	if got := textOf(t, callText(t, inc, "aaa__zeta", map[string]any{})); got != "hello from zeta" {
		t.Fatalf("zeta = %q, want hello from zeta", got)
	}
	// the excluded client heard nothing: its profile server never changed.
	select {
	case <-excChanged:
		t.Fatalf("excluded client received list_changed")
	default:
	}
}

// waitForStruct waits for one notification, with timeout as the upper bound.
func waitForStruct(t *testing.T, what string, timeout time.Duration, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// elicitingOptions answers the ask_name elicitation with the given name.
func elicitingOptions(name string) *mcp.ClientOptions {
	return &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"name": name}}, nil
		},
	}
}

// TestGateway_MRTR checks A9 against a modern upstream: a modern and a
// legacy downstream client complete ask_name, a client without elicitation
// gets the upstream fallback, a tampered state fails, and a state replayed
// on another tool of the same server is rejected by the binding check.
func TestGateway_MRTR(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-mrtr")
	// modern with elicitation completes ask_name through the gateway.
	modern := dialModern(t, env.url, "token-mrtr", elicitingOptions("Ada"))
	if got := textOf(t, callText(t, modern, "aaa__ask_name", map[string]any{})); got != "Hello Ada" {
		t.Fatalf("modern ask_name = %q, want Hello Ada", got)
	}
	// legacy with a session completes ask_name through the elicitation bridge.
	legacy := dialLegacy(t, env.url, "token-mrtr", elicitingOptions("Ada"))
	if got := textOf(t, callText(t, legacy, "aaa__ask_name", map[string]any{})); got != "Hello Ada" {
		t.Fatalf("legacy ask_name = %q, want Hello Ada", got)
	}
	// a client without elicitation gets the upstream fallback text.
	plain := dialModern(t, env.url, "token-mrtr", nil)
	if got := textOf(t, callText(t, plain, "aaa__ask_name", map[string]any{})); got != "no elicitation" {
		t.Fatalf("plain ask_name = %q, want no elicitation", got)
	}
	// manual disables automatic MRTR to inspect the wrapped state.
	manualOpts := elicitingOptions("Eve")
	manualOpts.MultiRoundTrip = &mcp.MultiRoundTripOptions{Disabled: true}
	manual := dialModern(t, env.url, "token-mrtr", manualOpts)
	// first holds the raw input-required result with the wrapped state.
	first, err := manual.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__ask_name"})
	if err != nil {
		t.Fatalf("first ask_name = %v", err)
	}
	if !first.NeedsInput() || first.RequestState == "" {
		t.Fatalf("first ask_name needsInput=%v state=%q, want input with state", first.NeedsInput(), first.RequestState)
	}
	// answers holds the elicitation response for the retry.
	answers := mcp.InputResponseMap{"name": &mcp.ElicitResult{Action: "accept", Content: map[string]any{"name": "Eve"}}}
	// a tampered state fails with -32602.
	_, err = manual.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "aaa__ask_name", InputResponses: answers,
		RequestState: first.RequestState[:len(first.RequestState)-2] + "xx",
	})
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("tampered code = %d, want -32602", code)
	}
	// the ask_name state replayed on echo is rejected by the name binding.
	_, err = manual.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "aaa__echo", Arguments: map[string]any{"text": "x"},
		InputResponses: answers, RequestState: first.RequestState,
	})
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("replay code = %d, want -32602", code)
	}
	// the valid state on the right tool completes the call.
	good, err := manual.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "aaa__ask_name", InputResponses: answers, RequestState: first.RequestState,
	})
	if err != nil {
		t.Fatalf("retry ask_name = %v", err)
	}
	if got := textOf(t, good); got != "Hello Eve" {
		t.Fatalf("retry ask_name = %q, want Hello Eve", got)
	}
}

// TestGateway_Auth checks bearer auth: a missing token gets 401 with a
// Bearer challenge, a bad token gets 401, and auth mode none serves the
// anonymous principal without a token.
func TestGateway_Auth(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-auth")
	// discoverBody is a modern server/discover request.
	discoverBody := `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"raw","version":"1"}}}}`
	// postAuth sends one raw /mcp POST with an optional Authorization header value.
	postAuth := func(authorization string) (int, http.Header) {
		// req holds the discover request with protocol headers.
		req, err := http.NewRequest(http.MethodPost, env.url, strings.NewReader(discoverBody))
		if err != nil {
			t.Fatalf("NewRequest() = %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2026-07-28")
		req.Header.Set("Mcp-Method", "server/discover")
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		// resp holds the response for the status check.
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do() = %v", err)
		}
		// body holds the drained response body.
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		_ = body
		return resp.StatusCode, resp.Header
	}
	// post sends one raw /mcp POST with an optional bearer token.
	post := func(token string) (int, http.Header) {
		if token == "" {
			return postAuth("")
		}
		return postAuth("Bearer " + token)
	}
	// a missing token fails with 401 and a Bearer challenge.
	code, header := post("")
	if code != http.StatusUnauthorized {
		t.Fatalf("missing token code = %d, want 401", code)
	}
	if header.Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("missing token challenge = %q, want Bearer", header.Get("WWW-Authenticate"))
	}
	// a bad token fails with 401.
	if code, _ := post("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("bad token code = %d, want 401", code)
	}
	// a valid token reaches the modern handler.
	if code, _ := post("token-auth"); code != http.StatusOK {
		t.Fatalf("valid token code = %d, want 200", code)
	}
	// auth mode none serves the anonymous principal without a token.
	if err := env.st.SetSetting(env.ctx, store.SettingClientAuthMode, "none"); err != nil {
		t.Fatalf("SetSetting() = %v", err)
	}
	if code, _ := post(""); code != http.StatusOK {
		t.Fatalf("none mode code = %d, want 200", code)
	}
	// auth mode none ignores a header that is not a Bearer token.
	if code, _ := postAuth("Basic abc"); code != http.StatusOK {
		t.Fatalf("none mode with a Basic header code = %d, want 200", code)
	}
}

// TestGateway_DisconnectClient checks that DisconnectClient ends the legacy
// session and cancels the in-flight modern call of the client, and that both
// reconnect to the new profile.
func TestGateway_DisconnectClient(t *testing.T) {
	// env holds two echo upstreams for the profile move.
	env := newTestEnv(t, 2)
	env.addProfile(t, "p", "P", "srv-aaa")
	env.addClient(t, "c1", "p", "token-disc")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// listenChanged opens the modern listen stream of the client.
	listenChanged := make(chan struct{}, 16)
	// legacy is the legacy session; modern holds the open listen stream.
	legacy := dialLegacy(t, env.url, "token-disc", nil)
	modern := dialModern(t, env.url, "token-disc", &mcp.ClientOptions{ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
		listenChanged <- struct{}{}
	}})
	// firstProgress proves the in-flight call is wired end to end before
	// the disconnect cancels it.
	firstProgress := make(chan struct{}, 16)
	// progOpts carries the progress handler for the in-flight call.
	progOpts := &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			listenChanged <- struct{}{}
		},
		ProgressNotificationHandler: func(context.Context, *mcp.ProgressNotificationClientRequest) {
			// firstProgress records the first relayed notification only.
			select {
			case firstProgress <- struct{}{}:
			default:
			}
		},
	}
	// inFlight runs one long progress call with the same downstream token.
	inFlight := dialModern(t, env.url, "token-disc", progOpts)
	// inFlightRes carries the cancelled call outcome.
	inFlightRes := make(chan error, 1)
	go func() {
		// progressParams carries n=50 so the call outlives the disconnect.
		progressParams := &mcp.CallToolParams{Name: "aaa__progress", Arguments: map[string]any{"n": 50}}
		progressParams.SetProgressToken(int64(7))
		_, err := inFlight.CallTool(context.Background(), progressParams)
		inFlightRes <- err
	}()
	// the first relayed notification proves the call reached the upstream.
	waitForStruct(t, "first progress", 20*time.Second, firstProgress)
	// the profile moves to the other server, the client disconnects, sync runs.
	if err := env.st.ReplaceProfileRules(env.ctx, "p", []store.ProfileRuleInput{{Kind: policy.RuleServer, ServerID: "srv-bbb"}}); err != nil {
		t.Fatalf("ReplaceProfileRules() = %v", err)
	}
	env.gw.DisconnectClient("c1")
	// the in-flight modern call ends with cancellation, not success.
	select {
	case err := <-inFlightRes:
		if err == nil {
			t.Fatalf("in-flight call succeeded after DisconnectClient, want cancellation")
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for the in-flight call to end")
	}
	// cancelled names the disconnect outcome of the in-flight call.
	cancelled := waitForCall(t, "in-flight cancel", 10*time.Second, env.calls, "aaa__progress", OutcomeCancelled)
	if cancelled.ClientID != "c1" {
		t.Fatalf("cancelled event = %+v, want client c1", cancelled)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// the old legacy session is closed: the next call fails.
	if _, err := legacy.ListTools(context.Background(), nil); err == nil {
		t.Fatalf("old legacy session still works after DisconnectClient")
	}
	// the legacy client reconnects and sees its new profile.
	legacy2 := dialLegacy(t, env.url, "token-disc", nil)
	wantB := []string{"bbb__add_tool", "bbb__ask_name", "bbb__echo", "bbb__fail", "bbb__progress", "bbb__slow"}
	if got := toolNames(t, legacy2); !equalNames(got, wantB) {
		t.Fatalf("reconnected legacy tools = %s, want %s", joinNames(got), joinNames(wantB))
	}
	// the modern client sees its new profile on the next request.
	if got := toolNames(t, modern); !equalNames(got, wantB) {
		t.Fatalf("modern tools after move = %s, want %s", joinNames(got), joinNames(wantB))
	}
	// a fresh modern client proves the next notification is broadcast.
	freshChanged := make(chan struct{}, 16)
	fresh := dialModern(t, env.url, "token-disc", &mcp.ClientOptions{ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
		freshChanged <- struct{}{}
	}})
	_ = fresh
	// the profile moves back, which re-syncs and broadcasts list_changed.
	if err := env.st.ReplaceProfileRules(env.ctx, "p", []store.ProfileRuleInput{{Kind: policy.RuleServer, ServerID: "srv-aaa"}}); err != nil {
		t.Fatalf("ReplaceProfileRules() = %v", err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	waitForStruct(t, "fresh list_changed", 20*time.Second, freshChanged)
}

// TestGateway_SessionLimit checks that the 21st concurrent legacy session of
// one client is rejected: the first 20 initializes succeed and the 21st fails.
func TestGateway_SessionLimit(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-limit")
	// held keeps the 20 sessions open for the cap check.
	held := make([]*mcp.ClientSession, 0, 20)
	for range 20 {
		// cs holds one more open legacy session of the client.
		cs := dialLegacy(t, env.url, "token-limit", nil)
		held = append(held, cs)
	}
	// the 21st initialize exceeds the per-client cap and fails.
	c := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0"}, nil)
	_, err := c.Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: env.url, HTTPClient: httpClient("token-limit")},
		&mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err == nil {
		t.Fatalf("21st initialize succeeded, want rejection")
	}
	// the 20 held sessions still list tools.
	if got := toolNames(t, held[0]); len(got) == 0 {
		t.Fatalf("held session lists no tools after the cap")
	}
	// a sessionless POST of 4 MiB + 1 byte exceeds the body limit.
	big, err := httpClient("token-limit").Post(env.url, "application/json",
		strings.NewReader(strings.Repeat("a", 4<<20+1)))
	if err != nil {
		t.Fatalf("POST oversized body = %v", err)
	}
	_ = big.Body.Close()
	if big.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized POST status = %d, want 413", big.StatusCode)
	}
}

// TestGateway_CallTimeout checks that a call exceeding the server call
// timeout returns an isError tool result with a timeout call event.
func TestGateway_CallTimeout(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-timeout")
	// row holds the server row for the timeout update.
	row, err := env.st.GetServer(env.ctx, "srv-aaa")
	if err != nil {
		t.Fatalf("GetServer() = %v", err)
	}
	// update holds the 1 ms call timeout that the slow call must exceed.
	update := store.UpdateServerParams{
		DisplayName: row.DisplayName, Description: row.Description, Icon: row.Icon,
		Kind: row.Kind, Enabled: true, Spec: row.Spec, CallTimeoutMs: 1,
	}
	if err := env.st.UpdateServer(env.ctx, "srv-aaa", update); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// the slow call exceeds 1 ms and times out with an isError result.
	modern := dialModern(t, env.url, "token-timeout", nil)
	res, err := modern.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "aaa__slow", Arguments: map[string]any{"ms": 100},
	})
	if err != nil {
		t.Fatalf("CallTool(slow) = %v", err)
	}
	if !res.IsError {
		t.Fatalf("CallTool(slow).IsError = false, want true")
	}
	// ev holds the timeout event of the slow call.
	ev := waitForCall(t, "timeout", 10*time.Second, env.calls, "aaa__slow", OutcomeTimeout)
	if ev.ServerID != "srv-aaa" || ev.ClientID != "c1" {
		t.Fatalf("timeout event = %+v, want server srv-aaa client c1", ev)
	}
}

// TestGateway_DefaultCallTimeout checks that the default call timeout setting
// bounds a server with call timeout 0, applies without a re-sync, and leaves a
// server with its own call timeout alone. A gateway that ignores the setting
// or applies it over a server value fails one of the two calls.
func TestGateway_DefaultCallTimeout(t *testing.T) {
	// env holds two echo upstreams behind the default all-servers profile.
	env := newTestEnv(t, 2)
	env.addClient(t, "c1", "default", "token-default-timeout")
	// row holds the server row whose call timeout becomes 0.
	row, err := env.st.GetServer(env.ctx, "srv-aaa")
	if err != nil {
		t.Fatalf("GetServer() = %v", err)
	}
	if err := env.st.UpdateServer(env.ctx, "srv-aaa", store.UpdateServerParams{
		DisplayName: row.DisplayName, Description: row.Description, Icon: row.Icon,
		Kind: row.Kind, Enabled: true, Spec: row.Spec, CallTimeoutMs: 0,
	}); err != nil {
		t.Fatalf("UpdateServer() = %v", err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// the setting changes after the sync, so only a per-call read sees it.
	if err := env.st.SetSetting(env.ctx, store.SettingDefaultCallTimeoutMs, "1"); err != nil {
		t.Fatalf("SetSetting() = %v", err)
	}
	// modern holds the downstream client.
	modern := dialModern(t, env.url, "token-default-timeout", nil)
	// slow holds the server whose timeout is 0 and uses the 1 ms default.
	res, err := modern.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__slow", Arguments: map[string]any{"ms": 100}})
	if err != nil {
		t.Fatalf("CallTool(aaa__slow) = %v", err)
	}
	if !res.IsError {
		t.Fatalf("aaa__slow IsError = false, want a timeout")
	}
	waitForCall(t, "default timeout", 10*time.Second, env.calls, "aaa__slow", OutcomeTimeout)
	// own holds the server with its own 120 s timeout, which the default must not shorten.
	res, err = modern.CallTool(context.Background(), &mcp.CallToolParams{Name: "bbb__slow", Arguments: map[string]any{"ms": 100}})
	if err != nil {
		t.Fatalf("CallTool(bbb__slow) = %v", err)
	}
	if res.IsError {
		t.Fatalf("bbb__slow IsError = true, want success under its own timeout")
	}
}

// TestGateway_NotReady checks that a disabled server keeps its cached tool
// listed, and that calling it returns an isError tool result with a
// not_ready call event.
func TestGateway_NotReady(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-notready")
	// wait for the supervisor to report Ready before disabling.
	waitForState(t, "server", 30*time.Second, env.stateCh, "srv-aaa", upstream.StateReady)
	// the cached tool is listed while Ready.
	modern := dialModern(t, env.url, "token-notready", nil)
	if got := toolNames(t, modern); len(got) == 0 || got[2] != "aaa__echo" {
		t.Fatalf("tools = %s, want aaa__echo third", joinNames(got))
	}
	// disabling the server parks it without a gateway re-sync.
	if err := env.st.SetServerEnabled(env.ctx, "srv-aaa", false); err != nil {
		t.Fatalf("SetServerEnabled() = %v", err)
	}
	env.mgr.Apply("srv-aaa")
	waitForState(t, "server", 30*time.Second, env.stateCh, "srv-aaa", upstream.StateDisabled)
	// the cached tool is still listed.
	if got := toolNames(t, modern); len(got) == 0 || got[2] != "aaa__echo" {
		t.Fatalf("disabled tools = %s, want aaa__echo third", joinNames(got))
	}
	// calling it returns an isError tool result and a not_ready event.
	res, err := modern.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__echo", Arguments: map[string]any{"text": "x"}})
	if err != nil {
		t.Fatalf("CallTool(disabled) = %v", err)
	}
	if !res.IsError {
		t.Fatalf("CallTool(disabled).IsError = false, want true")
	}
	// ev holds the not_ready event for the disabled call.
	ev := waitForCall(t, "not_ready", 10*time.Second, env.calls, "aaa__echo", OutcomeNotReady)
	if ev.ServerID != "srv-aaa" || ev.ClientID != "c1" {
		t.Fatalf("not_ready event = %+v, want server srv-aaa client c1", ev)
	}
}

// TestGateway_ErrorPassthrough checks that an upstream tool error result
// passes through unchanged, and that an upstream JSON-RPC error keeps its
// code with a slug-prefixed message.
func TestGateway_ErrorPassthrough(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-err")
	modern := dialModern(t, env.url, "token-err", nil)
	// the fail tool error result passes through with isError set.
	res, err := modern.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__fail"})
	if err != nil {
		t.Fatalf("CallTool(fail) = %v", err)
	}
	if !res.IsError || textOf(t, res) != "fail tool failed" {
		t.Fatalf("fail result = isError %v text %q, want true fail tool failed", res.IsError, textOf(t, res))
	}
	// an upstream JSON-RPC error keeps its code with a slug prefix.
	_, err = modern.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__add_tool", Arguments: map[string]any{}})
	// jerr holds the downstream JSON-RPC error for the code check.
	var jerr *jsonrpc.Error
	if !errors.As(err, &jerr) {
		t.Fatalf("CallTool(add_tool) err = %v (%T), want *jsonrpc.Error", err, err)
	}
	if jerr.Code != -32603 || jerr.Message != "aaa: add_tool: name is required" {
		t.Fatalf("passthrough = (%d, %q), want (-32603, aaa: add_tool: name is required)", jerr.Code, jerr.Message)
	}
}

// TestGateway_BadSchema checks that a fake capability row with a non-object
// inputSchema is skipped and does not crash the gateway.
func TestGateway_BadSchema(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-bad")
	// toolsJSON holds the encoded bad and good tool definitions.
	toolsJSON, _, _, _, hash, err := store.MarshalLists(
		[]*mcp.Tool{
			{Name: "bad", InputSchema: map[string]any{"type": "string"}},
			{Name: "good", InputSchema: map[string]any{"type": "object"}},
		}, nil, nil, nil)
	if err != nil {
		t.Fatalf("MarshalLists() = %v", err)
	}
	// capsErr reports the fake capability row insertion failure.
	if capsErr := env.st.UpsertServerCapabilities(env.ctx, db.UpsertServerCapabilitiesParams{
		ServerID: "srv-aaa", Tools: toolsJSON, Prompts: "[]",
		Resources: "[]", Templates: "[]", Hash: hash,
	}); capsErr != nil {
		t.Fatalf("UpsertServerCapabilities() = %v", capsErr)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// only the valid tool is listed; the bad definition is skipped.
	modern := dialModern(t, env.url, "token-bad", nil)
	if got := toolNames(t, modern); !equalNames(got, []string{"aaa__good"}) {
		t.Fatalf("tools = %s, want [aaa__good]", joinNames(got))
	}
	// view holds the synced set for the skipped-item check.
	view, ok := env.gw.ProfileView("default")
	if !ok {
		t.Fatalf("ProfileView(default) missing")
	}
	// skipped reports the bad definition with its reason code.
	found := false
	// item holds one skipped definition for the reason check.
	for _, item := range view.Skipped {
		if item.ServerID == "srv-aaa" && item.Name == "bad" && item.Reason == "bad-input-schema" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Skipped = %+v, want srv-aaa bad bad-input-schema", view.Skipped)
	}
}

// TestGateway_OwnerRebinding checks that a routing move rebinds handlers:
// two upstreams expose the same resource URI and template, the profile
// first includes both (aaa wins), then only bbb; reads must route to bbb.
func TestGateway_OwnerRebinding(t *testing.T) {
	// env holds two echo upstreams listing the same URIs.
	env := newTestEnv(t, 2)
	env.addProfile(t, "p", "P", "srv-aaa", "srv-bbb")
	env.addClient(t, "c1", "p", "token-rebind")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	drainCalls(env.calls)
	// modern reads the shared URI and template match through the winner aaa.
	modern := dialModern(t, env.url, "token-rebind", nil)
	if _, err := modern.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://info"}); err != nil {
		t.Fatalf("ReadResource(info) = %v", err)
	}
	if _, err := modern.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://item/9"}); err != nil {
		t.Fatalf("ReadResource(item) = %v", err)
	}
	// infoOwner holds the owner of the shared URI before the move.
	infoOwner := waitForCall(t, "info owner", 10*time.Second, env.calls, "echo://info", OutcomeOK)
	if infoOwner.ServerID != "srv-aaa" || infoOwner.Kind != KindResource {
		t.Fatalf("info owner = %+v, want server srv-aaa kind resource", infoOwner)
	}
	// itemOwner holds the owner of the template match before the move.
	itemOwner := waitForCall(t, "item owner", 10*time.Second, env.calls, "echo://item/9", OutcomeOK)
	if itemOwner.ServerID != "srv-aaa" {
		t.Fatalf("item owner = %+v, want server srv-aaa", itemOwner)
	}
	// the profile moves to only bbb and re-syncs.
	if err := env.st.ReplaceProfileRules(env.ctx, "p", []store.ProfileRuleInput{{Kind: policy.RuleServer, ServerID: "srv-bbb"}}); err != nil {
		t.Fatalf("ReplaceProfileRules() = %v", err)
	}
	drainCalls(env.calls)
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// the same reads now route to bbb, never the stale aaa handler.
	if _, err := modern.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://info"}); err != nil {
		t.Fatalf("ReadResource(info) after move = %v", err)
	}
	if _, err := modern.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://item/9"}); err != nil {
		t.Fatalf("ReadResource(item) after move = %v", err)
	}
	// movedInfo holds the owner of the shared URI after the move.
	movedInfo := waitForCall(t, "moved info owner", 10*time.Second, env.calls, "echo://info", OutcomeOK)
	if movedInfo.ServerID != "srv-bbb" {
		t.Fatalf("moved info owner = %+v, want server srv-bbb", movedInfo)
	}
	// movedItem holds the owner of the template match after the move.
	movedItem := waitForCall(t, "moved item owner", 10*time.Second, env.calls, "echo://item/9", OutcomeOK)
	if movedItem.ServerID != "srv-bbb" {
		t.Fatalf("moved item owner = %+v, want server srv-bbb", movedItem)
	}
}

// progressNote is one downstream progress notification for assertions.
type progressNote struct {
	// token is the echoed downstream progress token.
	token any
	// index is the notification progress number.
	index float64
	// total is the call total reported by the upstream.
	total float64
	// message is the notification message.
	message string
}

// progressOpts returns client options that forward progress to ch.
func progressOpts(ch chan progressNote) *mcp.ClientOptions {
	return &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			ch <- progressNote{token: req.Params.ProgressToken, index: req.Params.Progress, total: req.Params.Total, message: req.Params.Message}
		},
	}
}

// TestGateway_ProgressRelay checks that two downstream clients calling the
// same upstream tool concurrently with the same downstream token each
// receive only their own progress notifications.
func TestGateway_ProgressRelay(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "ca", "default", "token-prog-a")
	env.addClient(t, "cb", "default", "token-prog-b")
	// The SDK queues notifications but delivers the result directly. Hold
	// both routes open until the clients have observed the live progress,
	// rather than relying on the fixture's pacing to delay each result.
	hold, release := context.WithCancel(t.Context())
	defer release()
	env.upstreams["srv-aaa"].fixture.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			if method == "tools/call" && err == nil {
				select {
				case <-hold.Done():
				case <-ctx.Done():
				}
			}
			return result, err
		}
	})
	// chA collects the progress of client A; chB of client B.
	chA := make(chan progressNote, 16)
	chB := make(chan progressNote, 16)
	downA := dialModern(t, env.url, "token-prog-a", progressOpts(chA))
	downB := dialModern(t, env.url, "token-prog-b", progressOpts(chB))
	// callOut carries one concurrent call outcome.
	type callOut struct {
		// text is the result text of a successful call.
		text string
		// err is the call error, if any.
		err error
	}
	// outA carries the result of client A; outB of client B.
	outA := make(chan callOut, 1)
	outB := make(chan callOut, 1)
	// runCall calls progress with n notifications and the shared token 7.
	runCall := func(cs *mcp.ClientSession, n int, out chan callOut) {
		// progressParams carries the count and the shared downstream token.
		progressParams := &mcp.CallToolParams{Name: "aaa__progress", Arguments: map[string]any{"n": n}}
		progressParams.SetProgressToken(int64(7))
		// res holds the tool result; callErr holds the call error.
		res, callErr := cs.CallTool(context.Background(), progressParams)
		// outRes carries the outcome without test helpers, which must run
		// on the test goroutine.
		outRes := callOut{err: callErr}
		if callErr == nil && len(res.Content) == 1 {
			// text holds the single text part of the result.
			if text, ok := res.Content[0].(*mcp.TextContent); ok {
				outRes.text = text.Text
			}
		}
		out <- outRes
	}
	go runCall(downA, 2, outA)
	go runCall(downB, 3, outB)
	// notesA holds exactly the 2 notifications of A; notesB the 3 of B.
	// A cross-delivered notification would starve one side and time out.
	notesA := readProgress(t, "A", chA, 2)
	notesB := readProgress(t, "B", chB, 3)
	release()
	// resA holds the completion of A; resB of B.
	resA := waitForOut(t, "A", outA)
	resB := waitForOut(t, "B", outB)
	if resA.err != nil || resA.text != "sent 2" {
		t.Fatalf("A = (%q, %v), want (sent 2, nil)", resA.text, resA.err)
	}
	if resB.err != nil || resB.text != "sent 3" {
		t.Fatalf("B = (%q, %v), want (sent 3, nil)", resB.text, resB.err)
	}
	// every note carries the downstream token and its own call total, so a
	// leaked notification fails the total or the message sequence.
	checkProgress(t, "A", notesA, 2)
	checkProgress(t, "B", notesB, 3)
}

// readProgress reads exactly n progress notes, with timeout as the upper bound.
func readProgress(t *testing.T, who string, ch <-chan progressNote, n int) []progressNote {
	t.Helper()
	// notes holds the progress notes read so far.
	notes := make([]progressNote, 0, n)
	for len(notes) < n {
		select {
		case note := <-ch:
			notes = append(notes, note)
		case <-time.After(20 * time.Second):
			t.Fatalf("timed out waiting for %d progress notes of %s, got %d", n, who, len(notes))
		}
	}
	return notes
}

// waitForOut waits for one concurrent call outcome, with timeout as the upper bound.
func waitForOut[T any](t *testing.T, who string, ch <-chan T) T {
	t.Helper()
	select {
	case out := <-ch:
		return out
	case <-time.After(20 * time.Second):
		t.Fatalf("timed out waiting for the call of %s", who)
		var zero T
		return zero
	}
}

// checkProgress asserts the token, total, and message sequence of one side.
func checkProgress(t *testing.T, who string, notes []progressNote, total float64) {
	t.Helper()
	// i holds the note index; note holds one progress note.
	for i, note := range notes {
		// wantMessage holds the expected message of this position.
		wantMessage := "p" + strconv.Itoa(i)
		if note.token != float64(7) || note.total != total || note.message != wantMessage {
			t.Fatalf("%s note %d = %+v, want token 7 total %v message %s", who, i, note, total, wantMessage)
		}
	}
}

// TestGateway_Close checks that Close ends the legacy session, cancels the
// in-flight modern call, and lets the test server shut down promptly after.
func TestGateway_Close(t *testing.T) {
	// env holds two echo upstreams for the notifying rule change.
	env := newTestEnv(t, 2)
	env.addProfile(t, "p", "P", "srv-aaa")
	env.addClient(t, "c1", "p", "token-close")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	// heard opens when a list_changed notification reaches a stream.
	heard := make(chan struct{}, 16)
	// firstProgress opens when the in-flight call relays its first update.
	firstProgress := make(chan struct{}, 1)
	// notifyOpts opens a notification stream for the dialed client.
	notifyOpts := func() *mcp.ClientOptions {
		return &mcp.ClientOptions{ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			heard <- struct{}{}
		}}
	}
	legacy := dialLegacy(t, env.url, "token-close", notifyOpts())
	// modern holds the open listen stream and the in-flight call.
	modern := dialModern(t, env.url, "token-close", &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			heard <- struct{}{}
		},
		ProgressNotificationHandler: func(context.Context, *mcp.ProgressNotificationClientRequest) {
			// firstProgress records the first relayed update only.
			select {
			case firstProgress <- struct{}{}:
			default:
			}
		},
	})
	// Widening the profile re-syncs and broadcasts: one delivery per
	// stream proves both streams are open and registered before Close.
	if err := env.st.ReplaceProfileRules(env.ctx, "p", []store.ProfileRuleInput{
		{Kind: policy.RuleServer, ServerID: "srv-aaa"},
		{Kind: policy.RuleServer, ServerID: "srv-bbb"},
	}); err != nil {
		t.Fatalf("ReplaceProfileRules() = %v", err)
	}
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	waitForStruct(t, "legacy stream open", 20*time.Second, heard)
	waitForStruct(t, "modern stream open", 20*time.Second, heard)
	// inFlight runs one paced progress call that outlives Close, so only
	// the modern cancel loop can end it with an error. Session closing
	// alone leaves the stateless handler running to success.
	inFlight := make(chan error, 1)
	go func() {
		// progressParams carries n=30, about 300 ms of paced updates.
		progressParams := &mcp.CallToolParams{Name: "aaa__progress", Arguments: map[string]any{"n": 30}}
		progressParams.SetProgressToken(int64(7))
		_, err := modern.CallTool(context.Background(), progressParams)
		inFlight <- err
	}()
	// the first relayed update proves the call is wired end to end.
	waitForStruct(t, "first progress", 20*time.Second, firstProgress)
	env.gw.Close()
	// the cancelled in-flight call proves the modern cancel loop ran: a
	// mere session close would let the call succeed instead.
	select {
	case err := <-inFlight:
		if err == nil {
			t.Fatalf("in-flight modern call succeeded after Close, want cancellation")
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for the in-flight call to end")
	}
	// the legacy session is closed: the next call fails.
	if _, err := legacy.ListTools(context.Background(), nil); err == nil {
		t.Fatalf("legacy session still works after Close")
	}
	// closed carries the test server shutdown after Close.
	closed := make(chan struct{})
	go func() {
		env.down.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatalf("test server shutdown hung after Close")
	}
}

// TestGateway_CloseCancelsLegacyCall checks that Close does not wait for a
// running legacy tool call: the SDK session close waits for in-flight
// requests and does not cancel them, so a 30 s call held shutdown for 30 s.
func TestGateway_CloseCancelsLegacyCall(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addProfile(t, "p", "P", "srv-aaa")
	env.addClient(t, "c1", "p", "token-close-legacy")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	firstProgress := make(chan struct{}, 1)
	legacy := dialLegacy(t, env.url, "token-close-legacy", &mcp.ClientOptions{
		ProgressNotificationHandler: func(context.Context, *mcp.ProgressNotificationClientRequest) {
			select {
			case firstProgress <- struct{}{}:
			default:
			}
		},
	})
	inFlight := make(chan error, 1)
	go func() {
		// n=3000 paces updates for about 30 s, far longer than the bound below.
		params := &mcp.CallToolParams{Name: "aaa__progress", Arguments: map[string]any{"n": 3000}}
		params.SetProgressToken(int64(9))
		_, err := legacy.CallTool(context.Background(), params)
		inFlight <- err
	}()
	// The first relayed update proves the legacy call is running in the gateway.
	waitForStruct(t, "first legacy progress", 20*time.Second, firstProgress)
	closed := make(chan struct{})
	go func() {
		env.gw.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatalf("Close waited for the running legacy call")
	}
	select {
	case err := <-inFlight:
		if err == nil {
			t.Fatalf("legacy call succeeded after Close, want an error")
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("legacy call did not end after Close")
	}
}

// startLegacyProgressCall opens a legacy session for token and starts one
// long progress call on it. It returns the session and a channel that
// receives the call error, after the first relayed update proved the call
// runs in the gateway.
func startLegacyProgressCall(t *testing.T, env *testEnv, token string) (*mcp.ClientSession, <-chan error) {
	t.Helper()
	firstProgress := make(chan struct{}, 1)
	legacy := dialLegacy(t, env.url, token, &mcp.ClientOptions{
		ProgressNotificationHandler: func(context.Context, *mcp.ProgressNotificationClientRequest) {
			select {
			case firstProgress <- struct{}{}:
			default:
			}
		},
	})
	inFlight := make(chan error, 1)
	go func() {
		// n=3000 paces updates for about 30 s, far longer than the bounds in the tests.
		params := &mcp.CallToolParams{Name: "aaa__progress", Arguments: map[string]any{"n": 3000}}
		params.SetProgressToken(int64(9))
		_, err := legacy.CallTool(context.Background(), params)
		inFlight <- err
	}()
	waitForStruct(t, "first legacy progress", 20*time.Second, firstProgress)
	return legacy, inFlight
}

// requireCallCancelled fails unless the legacy call ends with an error
// within 5 s.
func requireCallCancelled(t *testing.T, inFlight <-chan error) {
	t.Helper()
	select {
	case err := <-inFlight:
		if err == nil {
			t.Fatalf("legacy call succeeded, want a cancellation error")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("legacy call did not end")
	}
}

// TestGateway_DropProfileDuringLegacyCall checks that dropping a profile with
// a legacy call in flight cancels the call and does not block the gateway.
// Defect: SyncAll held the gateway lock while the session close waited for
// the call, which stalled every request that needs the lock.
func TestGateway_DropProfileDuringLegacyCall(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addProfile(t, "p", "P", "srv-aaa")
	env.addClient(t, "c1", "p", "token-drop")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	_, inFlight := startLegacyProgressCall(t, env, "token-drop")
	// The client moves to default first: the profile row is restricted while a client uses it.
	if _, err := env.st.UpdateClient(env.ctx, "c1", "c1", "", "default"); err != nil {
		t.Fatalf("UpdateClient() = %v", err)
	}
	if err := env.st.DeleteProfile(env.ctx, "p"); err != nil {
		t.Fatalf("DeleteProfile() = %v", err)
	}
	synced := make(chan error, 1)
	go func() { synced <- env.gw.SyncAll(env.ctx) }()
	select {
	case err := <-synced:
		if err != nil {
			t.Fatalf("SyncAll() = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("SyncAll waited for the running legacy call")
	}
	requireCallCancelled(t, inFlight)
}

// TestGateway_DisconnectCancelsLegacyCall checks that DisconnectClient
// cancels a legacy call in flight instead of waiting for it. Defect: the
// session close waited for the running call, which held the admin request.
func TestGateway_DisconnectCancelsLegacyCall(t *testing.T) {
	env := newTestEnv(t, 1)
	env.addProfile(t, "p", "P", "srv-aaa")
	env.addClient(t, "c1", "p", "token-disc-legacy")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	_, inFlight := startLegacyProgressCall(t, env, "token-disc-legacy")
	disconnected := make(chan struct{})
	go func() {
		env.gw.DisconnectClient("c1")
		close(disconnected)
	}()
	select {
	case <-disconnected:
	case <-time.After(5 * time.Second):
		t.Fatalf("DisconnectClient waited for the running legacy call")
	}
	requireCallCancelled(t, inFlight)
}

// TestGateway_ProfileMoveClosesStaleSession checks that a legacy session
// never serves a profile that its client no longer has. Defect: after a move
// that DisconnectClient did not see, the session kept the old profile server.
func TestGateway_ProfileMoveClosesStaleSession(t *testing.T) {
	env := newTestEnv(t, 2)
	env.addProfile(t, "p", "P", "srv-aaa")
	env.addClient(t, "c1", "p", "token-stale")
	if err := env.gw.SyncAll(env.ctx); err != nil {
		t.Fatalf("SyncAll() = %v", err)
	}
	legacy := dialLegacy(t, env.url, "token-stale", nil)
	// live holds the server side of the one open session.
	live := liveSessions(env.gw)
	if len(live) != 1 {
		t.Fatalf("live sessions = %d, want 1", len(live))
	}
	ended := make(chan struct{})
	go func() {
		_ = live[0].Wait()
		close(ended)
	}()
	// The move reaches the policy cache without DisconnectClient.
	if _, err := env.st.UpdateClient(env.ctx, "c1", "c1", "", "default"); err != nil {
		t.Fatalf("UpdateClient() = %v", err)
	}
	if err := env.cache.Reload(env.ctx); err != nil {
		t.Fatalf("cache.Reload() = %v", err)
	}
	if _, err := legacy.ListTools(context.Background(), nil); err == nil {
		t.Fatalf("stale legacy session listed tools after the profile move")
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatalf("stale legacy session did not end")
	}
}

// TestGateway_CacheScope checks that list results advertise the private
// cache ttl while resources/read carries no list ttl.
func TestGateway_CacheScope(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-cache")
	modern := dialModern(t, env.url, "token-cache", nil)
	// tools lists the tools with the private cache hint.
	tools, err := modern.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools() = %v", err)
	}
	if tools.GetTTLMs() != 60000 || tools.GetCacheScope() != "private" {
		t.Fatalf("list cache = (%d, %q), want (60000, private)", tools.GetTTLMs(), tools.GetCacheScope())
	}
	// read carries the resource without a list ttl.
	read, err := modern.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "echo://info"})
	if err != nil {
		t.Fatalf("ReadResource() = %v", err)
	}
	if read.GetTTLMs() == 60000 {
		t.Fatalf("read ttl = %d, want no 60000 list ttl", read.GetTTLMs())
	}
}

// TestGateway_SessionPruned checks that the session map drops entries when
// sessions close instead of leaking them.
func TestGateway_SessionPruned(t *testing.T) {
	// env holds one echo upstream behind the default all-servers profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-prune")
	s1 := dialLegacy(t, env.url, "token-prune", nil)
	s2 := dialLegacy(t, env.url, "token-prune", nil)
	// Connect returns after the initialize response, which the recording
	// middleware sends after storing the session, so both are mapped now.
	if got := env.gw.sessionCount("c1"); got != 2 {
		t.Fatalf("sessionCount = %d, want 2", got)
	}
	// live holds the server-side sessions for the end events below.
	live := liveSessions(env.gw)
	if len(live) != 2 {
		t.Fatalf("live sessions = %d, want 2", len(live))
	}
	// closing both sessions must prune both map entries.
	_ = s1.Close()
	_ = s2.Close()
	// ss holds one server-side session for its end event.
	for _, ss := range live {
		// waitErr reports the session end.
		if waitErr := ss.Wait(); waitErr != nil {
			t.Logf("session Wait() = %v", waitErr)
		}
	}
	// pruned bounds the watcher delete after the end events above. The spin
	// bridges only goroutine scheduling: the session ends were already
	// observed through Wait, so no sleep or timer waits for state here.
	pruned := time.Now().Add(10 * time.Second)
	for sessionMapSize(env.gw) != 0 {
		if time.Now().After(pruned) {
			t.Fatalf("session map size = %d, want 0", sessionMapSize(env.gw))
		}
	}
}

// liveSessions returns the live server sessions of all profile servers.
func liveSessions(g *Gateway) []*mcp.ServerSession {
	g.mu.RLock()
	// servers holds the profile servers for the session scan.
	servers := make([]*mcp.Server, 0, len(g.servers))
	// srv holds one profile server for the session scan.
	for _, srv := range g.servers {
		servers = append(servers, srv)
	}
	g.mu.RUnlock()
	// out holds the live server sessions.
	var out []*mcp.ServerSession
	// srv holds one profile server for session collection.
	for _, srv := range servers {
		// ss holds one live server session.
		for ss := range srv.Sessions() {
			out = append(out, ss)
		}
	}
	return out
}

// sessionMapSize counts the entries of the session to client map.
func sessionMapSize(g *Gateway) int {
	// n counts the map entries.
	n := 0
	// keep ranges one entry while counting; both values are skipped.
	keep := func(_, _ any) bool {
		n++
		return true
	}
	g.sessionClient.Range(keep)
	return n
}

// TestGateway_MRTRKeyMismatch checks that an MRTR call completes even when
// the master key no longer decrypts stored secrets.
func TestGateway_MRTRKeyMismatch(t *testing.T) {
	// dir holds the temp data directory shared by both store opens.
	dir := t.TempDir()
	// ctx bounds the test lifetime.
	ctx := context.Background()
	// firstKey holds 32 random bytes for the first master key.
	firstKey := make([]byte, 32)
	if _, err := rand.Read(firstKey); err != nil {
		t.Fatalf("rand.Read() = %v", err)
	}
	t.Setenv("SIGNALBOX_MASTER_KEY", base64.StdEncoding.EncodeToString(firstKey))
	// first holds the store opened with the first key for the secret.
	first, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatalf("store.Open() = %v", err)
	}
	if _, err := first.CreateSecret(ctx, "probe", "value"); err != nil {
		t.Fatalf("CreateSecret() = %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first.Close() = %v", err)
	}
	// secondKey holds 32 random bytes for the wrong master key.
	secondKey := make([]byte, 32)
	if _, err := rand.Read(secondKey); err != nil {
		t.Fatalf("rand.Read() = %v", err)
	}
	t.Setenv("SIGNALBOX_MASTER_KEY", base64.StdEncoding.EncodeToString(secondKey))
	// st holds the store reopened with the wrong key.
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatalf("store.Open() = %v", err)
	}
	if !st.KeyMismatch() {
		t.Fatalf("KeyMismatch() = false, want true")
	}
	// env holds one echo upstream on the mismatched store.
	env := newTestEnvOnStore(t, ctx, st, 1)
	t.Cleanup(func() { _ = st.Close() })
	env.addClient(t, "c1", "default", "token-mismatch")
	// modern with elicitation completes ask_name despite the mismatch.
	modern := dialModern(t, env.url, "token-mismatch", elicitingOptions("Ada"))
	if got := textOf(t, callText(t, modern, "aaa__ask_name", map[string]any{})); got != "Hello Ada" {
		t.Fatalf("ask_name under mismatch = %q, want Hello Ada", got)
	}
}
