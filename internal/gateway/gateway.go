// Package gateway aggregates upstream MCP servers behind one downstream
// endpoint: shared profile servers per exposure mode, era routing, bearer
// auth, request forwarding with MRTR pass-through, and call events.
package gateway

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/policy"
	"signalbox/internal/store"
	"signalbox/internal/upstream"
)

// Downstream method names classified by the gateway.
const (
	// methodCallTool is the tools/call method.
	methodCallTool = "tools/call"
	// methodGetPrompt is the prompts/get method.
	methodGetPrompt = "prompts/get"
	// methodReadResource is the resources/read method.
	methodReadResource = "resources/read"
)

// Call kinds for CallEvent.Kind.
const (
	// KindTool is a tools/call request.
	KindTool = "tool"
	// KindPrompt is a prompts/get request.
	KindPrompt = "prompt"
	// KindResource is a resources/read request.
	KindResource = "resource"
)

// Call outcomes for CallEvent.Outcome.
const (
	// OutcomeOK is a completed call.
	OutcomeOK = "ok"
	// OutcomeToolError is an upstream tool result with isError.
	OutcomeToolError = "tool_error"
	// OutcomeProtocolError is an upstream JSON-RPC error or gateway failure.
	OutcomeProtocolError = "protocol_error"
	// OutcomeDenied is a call to a name in another profile but not this one.
	OutcomeDenied = "denied"
	// OutcomeUnknown is a call to a name in no profile.
	OutcomeUnknown = "unknown"
	// OutcomeNotReady is a call to a server that is not Ready.
	OutcomeNotReady = "not_ready"
	// OutcomeTimeout is a call that exceeded the server call timeout.
	OutcomeTimeout = "timeout"
	// OutcomeCancelled is a call cancelled by the downstream client.
	OutcomeCancelled = "cancelled"
	// OutcomeInputRequired is an upstream MRTR input request passed through.
	OutcomeInputRequired = "input_required"
)

// Eras for CallEvent.Era.
const (
	// EraModern is MCP 2026-07-28 and later.
	EraModern = "modern"
	// EraLegacy is MCP 2025-11-25 and earlier.
	EraLegacy = "legacy"
)

// Gateway limits and defaults.
const (
	// anonymousClientID is the principal when auth mode is none.
	anonymousClientID = "anonymous"
	// defaultSeparator prefixes exposed names when the setting is absent.
	defaultSeparator = "__"
	// defaultCallTimeoutMs bounds one upstream call when neither the server nor the default setting names a timeout.
	defaultCallTimeoutMs = 120000
	// legacySessionTimeout closes a legacy session after 30 min without traffic.
	legacySessionTimeout = 30 * time.Minute
	// maxLegacySessions caps legacy sessions per client; the 21st initialize fails.
	maxLegacySessions = 20
	// cacheTTLMs is the list ttlMs advertised to downstream clients.
	cacheTTLMs = 60000
	// cacheScopePrivate scopes list caching to the requesting client.
	cacheScopePrivate = "private"
)

// versionRE matches a calendar protocol version in an MCP-Protocol-Version header.
var versionRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// CallEvent is one finished downstream tool, prompt, or resource request.
// Slice 4b consumes it; serve logs it at debug level.
type CallEvent struct {
	// Started is the time the downstream request arrived.
	Started time.Time
	// Duration is the handler wall time.
	Duration time.Duration
	// ClientID is the authenticated downstream client.
	ClientID string
	// AgentName is the downstream clientInfo name.
	AgentName string
	// AgentVersion is the downstream clientInfo version.
	AgentVersion string
	// Era is modern or legacy for the downstream request.
	Era string
	// ServerID is the owning upstream server, empty for denied and unknown.
	ServerID string
	// Kind is tool, prompt, or resource.
	Kind string
	// Name is the exposed tool, prompt, or resource URI.
	Name string
	// Outcome is one of the Outcome* codes.
	Outcome string
	// Error is the short error text, empty on success.
	Error string
	// Arguments is the raw JSON request arguments; nil unless payload capture
	// is on for the call.
	Arguments json.RawMessage
	// Result is the raw JSON result or {"error":{...}} object; nil unless
	// payload capture is on and the upstream answered.
	Result json.RawMessage
}

// serverMeta is the per-server routing data refreshed on every sync.
type serverMeta struct {
	// slug prefixes exposed names.
	slug string
	// displayName names the server in not-ready tool errors.
	displayName string
	// timeout bounds one upstream call; 0 selects the default call timeout setting.
	timeout time.Duration
}

// callTimeout returns the upstream call timeout of one server: its own value,
// or the default call timeout setting when the server has none. It reads the
// setting on each call, so a settings change applies without a re-sync.
func (g *Gateway) callTimeout(ctx context.Context, sm serverMeta) time.Duration {
	if sm.timeout > 0 {
		return sm.timeout
	}
	// raw holds the stored default call timeout in milliseconds.
	raw, err := g.store.GetSetting(ctx, store.SettingDefaultCallTimeoutMs)
	if err != nil {
		return defaultCallTimeoutMs * time.Millisecond
	}
	// ms holds the parsed default call timeout.
	ms, err := strconv.Atoi(raw)
	if err != nil || ms <= 0 {
		return defaultCallTimeoutMs * time.Millisecond
	}
	return time.Duration(ms) * time.Millisecond
}

// signalboxServerID is the server ID of the built-in Signalbox tools. Calls
// to them never store a payload.
const signalboxServerID = policy.SystemServerID

// SystemTool is one built-in Signalbox tool that the gateway serves in the
// profiles whose Signalbox tools level includes it (TDS section 5.11). The
// admin API builds the tools, because only it may call the admin handlers.
type SystemTool struct {
	// Name is the tool name without the prefix, for example list_servers.
	Name string
	// Level is the lowest level that exposes the tool: read, operate, or manage.
	Level string
	// Definition supplies the schema for automatic exposure estimates.
	Definition *mcp.Tool
	// Install adds the tool with its handler to one profile server under
	// the exposed name, for example signalbox__list_servers.
	Install func(srv *mcp.Server, exposedName string)
}

// capturesPayloads reports whether a call to the server stores its arguments
// and result: payload capture is on and the server is an upstream server. It
// reads the setting from the store's memory cache on each call, so a settings
// change applies to the next call.
func (g *Gateway) capturesPayloads(serverID string) bool {
	if serverID == signalboxServerID {
		return false
	}
	// raw holds the stored flag; the error is sql.ErrNoRows when it was never set.
	raw, err := g.store.GetSetting(context.Background(), store.SettingPayloadCapture)
	return err == nil && raw == "true"
}

// progressRoute maps one gateway-unique upstream progress token back to the
// downstream request and its original token.
type progressRoute struct {
	// ctx is the downstream handler context for the relay notification.
	ctx context.Context
	// session is the downstream server session for the notification.
	session *mcp.ServerSession
	// serverID is the owning upstream server; only its notifications relay.
	serverID string
	// token is the downstream request progress token.
	token any
}

// trackedCall is one handler call in flight with its owner.
type trackedCall struct {
	// clientID is the downstream client of the call, empty without identity.
	clientID string
	// session is the server session of the call, legacy or modern stateless.
	session *mcp.ServerSession
	// cancel ends the call.
	cancel context.CancelFunc
}

// Gateway shares servers by profile and exposure and forwards
// downstream requests to upstream sessions.
type Gateway struct {
	// store reads profiles, rules, servers, capabilities, and settings.
	store *store.Store
	// cache maps bearer tokens and client IDs to profiles.
	cache *policy.Cache
	// upstream owns one supervised connection per enabled server.
	upstream *upstream.Manager
	// version is the gateway version in server info.
	version string
	// onCall receives one event per finished downstream request, or nil.
	onCall func(CallEvent)
	// onSeen receives every downstream request or notification with a client ID, or nil.
	onSeen func(Seen)
	// onInFlight receives +1 and -1 around each forwarded upstream call, or nil.
	onInFlight func(clientID, serverID string, delta int)
	// mu guards servers, views, estimates, indexes and routing metadata.
	mu sync.RWMutex
	// servers holds one server per profile presentation.
	servers map[serverKey]*mcp.Server
	// views maps profile IDs to the last synced exposed set.
	views map[string]policy.ProfileView
	// exposure holds the estimates by profile ID.
	exposure map[string]ExposurePreview
	// indexes holds immutable indexes for profiles with a deferred server.
	indexes map[string]toolIndex
	// searchServers supplies server labels for lazy index creation.
	searchServers map[string]policy.ServerCaps
	// meta maps server IDs to routing data.
	meta map[string]serverMeta
	// separator is the tool separator of the last sync, which forms the
	// exposed Signalbox tool names.
	separator string
	// systemTools maps Signalbox tool names without the prefix to their
	// definitions; nil until SetSystemTools runs.
	systemTools map[string]SystemTool
	// sessionClient maps legacy session IDs to the client and its initial URL override.
	sessionClient sync.Map
	// modernMu guards modern.
	modernMu sync.Mutex
	// modern groups in-flight requests by client for explicit and automatic disconnects.
	modern map[string]map[uint64]modernRequest
	// modernSeq numbers in-flight modern requests for the cancel map.
	modernSeq atomic.Uint64
	// callsMu guards calls and closing.
	callsMu sync.Mutex
	// calls holds every handler call in flight, legacy and modern, with its
	// owner. Close, DisconnectClient, and closeSessions cancel them, because
	// the SDK session close waits for running calls and does not cancel them.
	calls map[uint64]trackedCall
	// closing counts the closeSessions runs in progress per session; a call
	// on such a session does not start.
	closing map[*mcp.ServerSession]int
	// addrsMu guards addrs.
	addrsMu sync.Mutex
	// addrs maps client IDs to the remote address host of their latest
	// authenticated request. It holds one entry per client ID.
	addrs map[string]string
	// initLocks maps client IDs to the *sync.Mutex that serializes the legacy
	// initialize requests of that client.
	initLocks sync.Map
	// progressMu guards progress.
	progressMu sync.Mutex
	// progress maps gateway-unique upstream tokens to downstream routes.
	progress map[string]progressRoute
	// pending holds the legacy upstream calls that can bridge an elicitation
	// to an MRTR round (TDS section 5.2.5).
	pending pendingRegistry
}

// Option configures a Gateway.
type Option func(*Gateway)

// WithOnCall sets the call event sink. Slice 4b consumes it; serve logs at debug level.
func WithOnCall(fn func(CallEvent)) Option {
	// opt applies the event sink to the gateway.
	return func(g *Gateway) { g.onCall = fn }
}

// Seen is one downstream request or notification from an identified client.
type Seen struct {
	// ClientID is the authenticated downstream client.
	ClientID string
	// AgentName is the downstream clientInfo name, empty when unknown.
	AgentName string
	// AgentVersion is the downstream clientInfo version, empty when unknown.
	AgentVersion string
	// Era is modern or legacy.
	Era string
	// SourceIP is the remote address host of the client connection, empty when
	// unknown. The gateway reads no proxy header, so behind a reverse proxy
	// it is the proxy address.
	SourceIP string
	// ProtocolVersion is the MCP protocol version of the request, empty when unknown.
	ProtocolVersion string
}

// WithOnSeen sets the sink that receives every request and notification
// from an identified client, so presence does not wait for a finished call.
func WithOnSeen(fn func(Seen)) Option {
	// opt applies the sink to the gateway.
	return func(g *Gateway) { g.onSeen = fn }
}

// WithOnInFlight sets the sink that receives +1 when a forwarded call starts
// and -1 when it ends.
func WithOnInFlight(fn func(clientID, serverID string, delta int)) Option {
	// opt applies the sink to the gateway.
	return func(g *Gateway) { g.onInFlight = fn }
}

// legacyOwner returns the original client and URL choice until the session ends.
func (g *Gateway) legacyOwner(id string) (sessionOwner, bool) {
	// value is absent before initialization and after disconnect.
	value, _ := g.sessionClient.Load(id)
	// owner is immutable for the lifetime of this session.
	owner, ok := value.(sessionOwner)
	return owner, ok
}

// OpenSessions returns the number of open legacy sessions per client ID.
func (g *Gateway) OpenSessions() map[string]int {
	// out holds the session counts by client.
	out := map[string]int{}
	g.sessionClient.Range(func(_, v any) bool {
		out[v.(sessionOwner).clientID]++
		return true
	})
	return out
}

// New creates a gateway. The caller runs SyncAll after the upstream manager
// starts and wires SyncServer to its onCaps callback.
func New(st *store.Store, cache *policy.Cache, mgr *upstream.Manager, version string, opts ...Option) *Gateway {
	// g holds the gateway under construction for option application.
	g := &Gateway{
		store: st, cache: cache, upstream: mgr, version: version,
		servers: map[serverKey]*mcp.Server{}, views: map[string]policy.ProfileView{},
		exposure: map[string]ExposurePreview{}, indexes: map[string]toolIndex{}, meta: map[string]serverMeta{},
		modern:   map[string]map[uint64]modernRequest{},
		progress: map[string]progressRoute{},
		addrs:    map[string]string{},
	}
	// opt holds one caller option for application.
	for _, opt := range opts {
		opt(g)
	}
	return g
}

// SyncAll rebuilds every profile view from the store and syncs each profile
// server, creating servers for new profiles and dropping deleted ones. A
// profile whose revision is unchanged is skipped.
func (g *Gateway) SyncAll(ctx context.Context) error {
	g.mu.Lock()
	// changed retains prior estimates because pin costs can change independently.
	changed := map[string]ExposurePreview{}
	// dropped holds sessions of deleted profiles, closed after the unlock.
	dropped, err := g.syncLocked(ctx, changed)
	// stale holds sessions that still list the old Automatic presentation.
	var stale []*mcp.ServerSession
	if len(changed) != 0 {
		// affected selects only clients whose own savings crossed a threshold.
		affected := func(id string) bool {
			// profile, mode and pins belong to the same cached client route.
			profile, mode, pins, ok := g.cache.ClientRoute(id)
			// old is the estimate before this profile sync.
			old, updated := changed[profile]
			return ok && updated && mode == "auto" && old.automaticWithPins(pins) != g.exposure[profile].automaticWithPins(pins)
		}
		// key and srv identify a presentation with a new estimate.
		for key, srv := range g.servers {
			if _, updated := changed[key.profileID]; !updated {
				continue
			}
			// session is a legacy session if it has a recorded owner.
			for session := range srv.Sessions() {
				if owner, ok := g.legacyOwner(session.ID()); ok && owner.override == "" && affected(owner.clientID) {
					stale = append(stale, session)
				}
			}
		}
		g.modernMu.Lock()
		// id and requests identify in-flight modern calls and listen streams.
		for id, requests := range g.modern {
			if affected(id) {
				// request follows Automatic only when its URL does not force a mode.
				for _, request := range requests {
					if !request.overridden {
						request.cancel()
					}
				}
			}
		}
		g.modernMu.Unlock()
		g.pending.endWhere(func(p *pendingCall) bool { return !p.overridden && affected(p.clientID) })
	}
	g.mu.Unlock()
	// A Signalbox tool can trigger its own mode change. SDK Close waits for
	// that handler to return, so never wait on those sessions in this sync.
	if len(stale) != 0 {
		go g.closeSessions(stale)
	}
	g.closeSessions(dropped)
	return err
}

// SyncServer rebuilds all profile views after one upstream server changed
// its capabilities. Every view is rebuilt from the store, but only profiles
// with a new revision are re-synced into their profile servers.
func (g *Gateway) SyncServer(ctx context.Context, serverID string) error {
	return g.SyncAll(ctx)
}

// SetSystemTools stores the Signalbox tools and installs them in every
// profile server whose synced level includes them. serve runs the first
// SyncAll before the admin API exists, so the views of that sync already list
// the Signalbox tool names, but no tool was installed; later syncs install
// and remove the tools as levels change.
func (g *Gateway) SetSystemTools(tools []SystemTool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.systemTools = make(map[string]SystemTool, len(tools))
	// t holds one Signalbox tool for the map.
	for _, t := range tools {
		g.systemTools[t.Name] = t
	}
	// key identifies an existing presentation that needs the new handlers.
	for key, srv := range g.servers {
		g.installSystemTools(srv, g.views[key.profileID].SystemTools)
	}
	// id identifies a profile whose estimate now includes administration schemas.
	for id, view := range g.views {
		g.exposure[id] = EstimateExposure(view, g.separator, g.systemDefinition)
	}
}

// systemDefinition returns the unprefixed administration schema under g.mu.
func (g *Gateway) systemDefinition(name string) *mcp.Tool { return g.systemTools[name].Definition }

// installSystemTools adds the Signalbox tools with the exposed names to one
// profile server. The caller holds the write lock. A name without a stored
// tool is skipped: SetSystemTools installs it later.
func (g *Gateway) installSystemTools(srv *mcp.Server, names []string) {
	// name holds one exposed Signalbox tool name.
	for _, name := range names {
		// tool holds the Signalbox tool of the name; ok is false before SetSystemTools.
		tool, ok := g.systemTools[strings.TrimPrefix(name, policy.SystemServerID+g.separator)]
		if !ok {
			continue
		}
		// exposed holds the name for the install closure.
		exposed := name
		guardSync("add system tool "+name, func() { tool.Install(srv, exposed) })
	}
}

// isSystemToolName reports whether name is the exposed name of any Signalbox
// tool under the separator of the last sync, at any level.
func (g *Gateway) isSystemToolName(name string) bool {
	// base holds the name without the Signalbox prefix; ok is false without the prefix.
	base, ok := strings.CutPrefix(name, policy.SystemServerID+g.separator)
	if !ok {
		return false
	}
	_, known := policy.SystemToolLevel(base)
	return known
}

// ProfileView returns the last synced exposed set of one profile for later
// slices. It reports false when the profile is unknown.
func (g *Gateway) ProfileView(profileID string) (policy.ProfileView, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	// view holds the synced exposed set of the profile.
	view, ok := g.views[profileID]
	return view, ok
}

// DisconnectClient closes the legacy sessions of one client and cancels its
// in-flight modern requests, including open listen streams. The admin API
// calls it on profile moves, token rotation, and client deletion.
func (g *Gateway) DisconnectClient(clientID string) {
	g.modernMu.Lock()
	// cancels holds the in-flight modern request cancels of the client.
	cancels := g.modern[clientID]
	delete(g.modern, clientID)
	g.modernMu.Unlock()
	// request belongs to the client regardless of its URL override.
	for _, request := range cancels {
		request.cancel()
	}
	g.mu.RLock()
	// servers holds the profile servers for the session scan.
	servers := make([]*mcp.Server, 0, len(g.servers))
	// srv holds one profile server for the session scan.
	for _, srv := range g.servers {
		servers = append(servers, srv)
	}
	g.mu.RUnlock()
	g.cancelCalls(func(c trackedCall) bool { return c.clientID == clientID })
	// A pending call that waits for a retry of this client has no handler to cancel.
	g.pending.endWhere(func(p *pendingCall) bool { return p.clientID == clientID })
	// owned holds the legacy sessions of the client.
	var owned []*mcp.ServerSession
	// srv holds one profile server for the session scan.
	for _, srv := range servers {
		// ss holds one legacy session for the ownership check.
		for ss := range srv.Sessions() {
			// owner holds the client ID recorded for the session.
			owner, ok := g.legacyOwner(ss.ID())
			if ok && owner.clientID == clientID {
				owned = append(owned, ss)
			}
		}
	}
	g.closeSessions(owned)
	// Remove obsolete pin sets after the last client switches away or is deleted.
	g.mu.Lock()
	defer g.mu.Unlock()
	// key identifies a presentation shared by clients with identical pins.
	for key, srv := range g.servers {
		if key.pins == "" || g.cache.UsesPins(key.profileID, key.pinnedNames()) {
			continue
		}
		// active protects sessions of other clients awaiting their own disconnect.
		active := false
		for range srv.Sessions() {
			active = true
			break
		}
		if !active {
			delete(g.servers, key)
		}
	}
}

// Close cancels all in-flight modern requests and closes all legacy
// sessions across every profile server. Serve calls it before HTTP shutdown
// so open listen streams and GET streams never hold Shutdown waiting.
func (g *Gateway) Close() {
	g.modernMu.Lock()
	// pending holds every in-flight modern cancel by client for shutdown.
	pending := g.modern
	g.modern = map[string]map[uint64]modernRequest{}
	g.modernMu.Unlock()
	// Cancel every running handler call, so the session close below does not wait for it.
	g.cancelCalls(func(trackedCall) bool { return true })
	// End the pending calls that wait for a retry, so their upstream calls stop.
	g.pending.endWhere(func(*pendingCall) bool { return true })
	// cancels holds one in-flight modern request for shutdown.
	for _, cancels := range pending {
		// request is one modern request to end.
		for _, request := range cancels {
			request.cancel()
		}
	}
	g.mu.RLock()
	// servers holds the profile servers for the shutdown session scan.
	servers := make([]*mcp.Server, 0, len(g.servers))
	// srv holds one profile server for the shutdown session scan.
	for _, srv := range g.servers {
		servers = append(servers, srv)
	}
	g.mu.RUnlock()
	// all holds every legacy session for closing.
	var all []*mcp.ServerSession
	// srv holds one profile server for the session scan.
	for _, srv := range servers {
		// ss holds one legacy session for closing.
		for ss := range srv.Sessions() {
			all = append(all, ss)
		}
	}
	g.closeSessions(all)
}

// Handler returns the /mcp handler: bearer auth, the era router, and both
// SDK handlers. The caller mounts it through the httpserver Mount hook.
func (g *Gateway) Handler() http.Handler {
	// The SDK localhost protection rejects a loopback connection with a
	// public Host header with 403, which breaks a same-host reverse proxy.
	// httpserver.hostCheck owns the Host allow-list for every route, so both
	// handlers disable the SDK check.
	// modern serves 2026-07-28 without sessions.
	modern := mcp.NewStreamableHTTPHandler(g.getServer, &mcp.StreamableHTTPOptions{
		Stateless: true, PropagateRequestCancellation: true, DisableLocalhostProtection: true,
	})
	// legacy serves 2025-11-25 and earlier with sessions.
	legacy := mcp.NewStreamableHTTPHandler(g.getServer, &mcp.StreamableHTTPOptions{
		SessionTimeout: legacySessionTimeout, DisableLocalhostProtection: true,
	})
	// tracked cancels each modern request with DisconnectClient.
	tracked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// trackedCtx carries the cancellable modern request context.
		trackedCtx, untrack := g.trackModern(r)
		defer untrack()
		modern.ServeHTTP(w, r.WithContext(trackedCtx))
	})
	// limited rejects the 21st concurrent legacy session of a client and
	// serializes the initialize requests of one client, single or batched, so
	// concurrent ones cannot pass the count check together. It also cancels
	// the in-flight calls of a session before the SDK serves its DELETE,
	// because the SDK session close waits for running calls.
	limited := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			g.cancelSessionCalls(r)
		}
		if r.Method == http.MethodPost && r.Header.Get("Mcp-Session-Id") == "" {
			// initialize reports an initialize request in the sessionless body.
			initialize, clientID, status := g.checkSessionLimit(w, r)
			if status != 0 {
				http.Error(w, http.StatusText(status), status)
				return
			}
			if initialize {
				// lock serializes initialize requests of this client only.
				lock, _ := g.initLocks.LoadOrStore(clientID, &sync.Mutex{})
				mu := lock.(*sync.Mutex)
				mu.Lock()
				defer mu.Unlock()
				if g.sessionCount(clientID) >= maxLegacySessions {
					http.Error(w, http.StatusText(http.StatusTooManyRequests), http.StatusTooManyRequests)
					return
				}
			}
		}
		legacy.ServeHTTP(w, r)
	})
	// router sends modern POSTs to the stateless handler and everything else
	// to the legacy handler, per TDS section 5.2.1.
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// query must not silently discard a malformed or ambiguous override.
		query, err := url.ParseQuery(r.URL.RawQuery)
		// modes contains exactly one supported exposure when the option is present.
		modes, present := query["exposure"]
		if err != nil || present && (len(modes) != 1 || modes[0] != "direct" && modes[0] != "deferred") {
			http.Error(w, "Use exposure=direct or exposure=deferred once, or omit exposure.", http.StatusBadRequest)
			return
		}
		if present {
			// ti is unique to this HTTP request. The SDK passes it to MCP middleware.
			ti := auth.TokenInfoFromContext(r.Context())
			ti.Extra = map[string]any{"exposure": modes[0]}
		}
		g.recordAddr(r)
		if r.Method == http.MethodPost && isModernVersion(r.Header.Get("MCP-Protocol-Version")) {
			tracked.ServeHTTP(w, r)
			return
		}
		limited.ServeHTTP(w, r)
	})
	// authed verifies the bearer token and binds the session to the client ID.
	authed := auth.RequireBearerToken(g.verifyToken, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(router)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.authMode(r.Context()) == authModeNone {
			// Without bearer auth the SDK still needs a well-formed Bearer
			// header, so every request carries the anonymous placeholder that
			// the verifier maps to the anonymous client. Any header the caller
			// sent is irrelevant in this mode.
			r.Header.Set("Authorization", "Bearer signalbox-anonymous")
			// A session that a token client opened before the switch to none
			// would fail the SDK owner check with 403; closing it makes the
			// SDK answer 404, so the client re-initializes.
			if owner, ok := g.legacyOwner(r.Header.Get("Mcp-Session-Id")); ok && owner.clientID != anonymousClientID {
				g.DisconnectClient(owner.clientID)
			}
		} else if fields := strings.Fields(r.Header.Get("Authorization")); len(fields) != 2 || !strings.EqualFold(fields[0], "bearer") {
			// The SDK sends no challenge for a missing or malformed token, so
			// add the Bearer challenge here per TDS section 5.2.2. The test
			// matches the SDK parser: a scheme and one token.
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		authed.ServeHTTP(w, r)
	})
}

// recordAddr stores the remote address host of one authenticated request
// under its client ID, for the Seen events of the receive middleware. It
// reads no proxy header: the address is the direct peer of the connection.
func (g *Gateway) recordAddr(r *http.Request) {
	// ti holds the verified bearer identity of the request.
	ti := auth.TokenInfoFromContext(r.Context())
	if ti == nil || ti.UserID == "" {
		return
	}
	// host holds the peer address without the port; a value that does not
	// split stays whole.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	g.addrsMu.Lock()
	g.addrs[ti.UserID] = host
	g.addrsMu.Unlock()
}

// clientAddr returns the stored remote address host of one client, or empty.
func (g *Gateway) clientAddr(clientID string) string {
	g.addrsMu.Lock()
	defer g.addrsMu.Unlock()
	return g.addrs[clientID]
}

// cancelSessionCalls cancels the in-flight calls of the legacy session that
// one DELETE request names, when the caller owns the session.
func (g *Gateway) cancelSessionCalls(r *http.Request) {
	// sessionID holds the session the DELETE ends.
	sessionID := r.Header.Get("Mcp-Session-Id")
	// ti holds the verified bearer identity of the request.
	ti := auth.TokenInfoFromContext(r.Context())
	if owner, ok := g.legacyOwner(sessionID); ok && ti != nil && owner.clientID == ti.UserID {
		g.cancelCalls(func(c trackedCall) bool { return c.session != nil && c.session.ID() == sessionID })
	}
}

// authModeNone disables bearer checks; every request is the anonymous client.
const authModeNone = "none"

// authMode returns the client_auth_mode setting, defaulting to token.
func (g *Gateway) authMode(ctx context.Context) string {
	// raw holds the stored auth mode; absent or invalid means token.
	raw, err := g.store.GetSetting(ctx, store.SettingClientAuthMode)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Warn("gateway read auth mode", "error", err)
		}
		return "token"
	}
	if strings.TrimSpace(raw) == authModeNone {
		return authModeNone
	}
	return "token"
}

// verifyToken maps one bearer token to its client, or to the anonymous
// client in auth mode none. Unknown tokens report auth.ErrInvalidToken.
func (g *Gateway) verifyToken(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	if g.authMode(ctx) == authModeNone {
		return &auth.TokenInfo{UserID: anonymousClientID}, nil
	}
	// clientID holds the authenticated client; ok reports a known token.
	clientID, _, ok := g.cache.Authenticate(token)
	if !ok {
		return nil, auth.ErrInvalidToken
	}
	return &auth.TokenInfo{UserID: clientID}, nil
}

// getServer selects the profile server of the principal's current profile.
// A profile move takes effect on the next request; unknown principals get no server.
func (g *Gateway) getServer(r *http.Request) *mcp.Server {
	// ti holds the verified bearer identity of the request.
	ti := auth.TokenInfoFromContext(r.Context())
	if ti == nil {
		return nil
	}
	g.mu.RLock()
	// key identifies the current presentation of the client's profile.
	key, ok := g.route(ti.UserID, exposureOverride(ti))
	// srv is absent on the first deferred request for this profile.
	srv := g.servers[key]
	g.mu.RUnlock()
	if !ok {
		return nil
	}
	if srv != nil || !key.deferred {
		return srv
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	// Recheck the route before allocating a presentation after a concurrent edit.
	if current, valid := g.route(ti.UserID, exposureOverride(ti)); !valid || current != key {
		return nil
	}
	// view holds the authorization snapshot after acquiring the write lock.
	view, exists := g.views[key.profileID]
	if !exists {
		return nil
	}
	if g.servers[key] == nil {
		g.syncDeferred(key, policy.ProfileView{}, view, "")
	}
	return g.servers[key]
}

// isModernVersion reports whether one MCP-Protocol-Version header selects
// the modern handler: a calendar date on or after 2026-07-28.
func isModernVersion(header string) bool {
	return versionRE.MatchString(header) && header >= "2026-07-28"
}

// trackModern registers one modern request context under its client so
// DisconnectClient cancels it. It returns the child context and untrack.
func (g *Gateway) trackModern(r *http.Request) (context.Context, func()) {
	// clientID holds the principal of the modern request, if any.
	var clientID string
	// ti holds the verified bearer identity of the request, if any.
	ti := auth.TokenInfoFromContext(r.Context())
	if ti != nil {
		clientID = ti.UserID
	}
	// trackedCtx ends with DisconnectClient or the request.
	trackedCtx, cancel := context.WithCancel(r.Context())
	if clientID == "" {
		return trackedCtx, cancel
	}
	// id numbers this request in the client cancel map.
	id := g.modernSeq.Add(1)
	g.modernMu.Lock()
	// pending holds the in-flight cancels of the client.
	pending, ok := g.modern[clientID]
	if !ok {
		pending = map[uint64]modernRequest{}
		g.modern[clientID] = pending
	}
	pending[id] = modernRequest{cancel: cancel, overridden: exposureOverride(ti) != ""}
	g.modernMu.Unlock()
	// untrack forgets the request without cancelling it.
	untrack := func() {
		g.modernMu.Lock()
		// pending holds the remaining in-flight cancels of the client.
		if pending, ok := g.modern[clientID]; ok {
			delete(pending, id)
			if len(pending) == 0 {
				delete(g.modern, clientID)
			}
		}
		g.modernMu.Unlock()
	}
	return trackedCtx, untrack
}

// checkSessionLimit reads a sessionless POST body, at most
// mcp.DefaultMaxRequestBodyBytes. It returns whether the body opens a session
// with an initialize request, single or batched, the client ID, and a status:
// 0 to continue or 413 for a body over the limit. The session count check
// runs in the caller under the client lock.
func (g *Gateway) checkSessionLimit(w http.ResponseWriter, r *http.Request) (bool, string, int) {
	// ti holds the verified bearer identity of the request.
	ti := auth.TokenInfoFromContext(r.Context())
	if ti == nil {
		return false, "", 0
	}
	// body holds the request body for the initialize check, restored below.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcp.DefaultMaxRequestBodyBytes))
	_ = r.Body.Close()
	// tooBig holds the error of a body over the size limit.
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return false, ti.UserID, http.StatusRequestEntityTooLarge
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		return false, ti.UserID, 0
	}
	return opensSession(body), ti.UserID, 0
}

// opensSession reports whether one JSON-RPC body carries an initialize
// request, alone or inside a batch.
func opensSession(body []byte) bool {
	// single holds one JSON-RPC request for the method check.
	var single struct {
		// Method is the JSON-RPC method name.
		Method string `json:"method"`
	}
	if err := json.Unmarshal(body, &single); err == nil {
		return single.Method == "initialize"
	}
	// batch holds one JSON-RPC batch for the initialize scan.
	var batch []struct {
		// Method is the JSON-RPC method name.
		Method string `json:"method"`
	}
	if err := json.Unmarshal(body, &batch); err != nil {
		return false
	}
	// req holds one batched request for the method check.
	for _, req := range batch {
		if req.Method == "initialize" {
			return true
		}
	}
	return false
}

// sessionCount counts the known legacy sessions of one client across all
// profile servers.
func (g *Gateway) sessionCount(clientID string) int {
	g.mu.RLock()
	// servers holds the profile servers for the session scan.
	servers := make([]*mcp.Server, 0, len(g.servers))
	// srv holds one profile server for the session scan.
	for _, srv := range g.servers {
		servers = append(servers, srv)
	}
	g.mu.RUnlock()
	// n counts the sessions owned by the client.
	n := 0
	// srv holds one profile server for session counting.
	for _, srv := range servers {
		// ss holds one session for the ownership check.
		for ss := range srv.Sessions() {
			// owner holds the client ID recorded for the session.
			owner, ok := g.legacyOwner(ss.ID())
			if ok && owner.clientID == clientID {
				n++
			}
		}
	}
	return n
}

// syncLocked rebuilds every profile view from the store and syncs each
// profile server. The caller holds the write lock. It returns the sessions
// of dropped profiles; the caller closes them after it releases the lock.
func (g *Gateway) syncLocked(ctx context.Context, changed map[string]ExposurePreview) ([]*mcp.ServerSession, error) {
	// dropped holds the sessions of dropped profiles for the caller to close.
	var dropped []*mcp.ServerSession
	// separator prefixes exposed names; it defaults to a double underscore.
	separator := defaultSeparator
	// raw holds the stored separator value when present.
	if raw, err := g.store.GetSetting(ctx, store.SettingToolSeparator); err == nil && raw != "" {
		separator = raw
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	// profiles holds all profile rows for the view rebuild.
	profiles, err := g.store.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	// servers holds all server rows for the view inputs and routing meta.
	servers, err := g.store.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	// caps holds all cached capability rows for decoding.
	caps, err := g.store.ListServerCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	// decoded maps server IDs to decoded capability lists; a row that does
	// not decode contributes nothing, like a server with no cache.
	decoded := map[string]*store.CachedLists{}
	// instructions maps server IDs to their cached upstream instructions.
	instructions := map[string]string{}
	// row holds one capability row for decoding.
	for _, row := range caps {
		instructions[row.ServerID] = row.Instructions
		// lists holds the decoded tools, prompts, resources, and templates.
		lists, err := store.UnmarshalLists(row.Tools, row.Prompts, row.Resources, row.Templates)
		if err != nil {
			slog.Warn("gateway skipped undecodable capabilities", "server", row.ServerID, "error", err)
			continue
		}
		// cached holds the decoded lists for the view input.
		cached := lists
		decoded[row.ServerID] = &cached
	}
	// toolConfig holds the tool flags, overrides, and presets of every server.
	toolConfig, err := policy.LoadToolConfig(ctx, g.store)
	if err != nil {
		return nil, err
	}
	// inputs holds the per-server view inputs in store order.
	inputs := make([]policy.ServerCaps, 0, len(servers))
	// meta holds the refreshed routing data for every server row.
	meta := make(map[string]serverMeta, len(servers))
	// row holds one server row for the view input.
	for _, row := range servers {
		// timeout bounds one upstream call; 0 selects the default setting at call time.
		timeout := time.Duration(row.CallTimeoutMs) * time.Millisecond
		// display holds the human-readable name for not-ready errors.
		display := row.DisplayName
		if display == "" {
			display = row.Slug
		}
		meta[row.ID] = serverMeta{slug: row.Slug, displayName: display, timeout: timeout}
		// input holds the view input of the server.
		input := policy.ServerCaps{
			ServerID: row.ID, Slug: row.Slug, Enabled: row.Enabled != 0, Cached: decoded[row.ID],
			DisplayName: row.DisplayName, Description: row.Description, Instructions: instructions[row.ID],
		}
		toolConfig.Apply(&input)
		inputs = append(inputs, input)
	}
	g.meta = meta
	// previousSeparator identifies old wrapper names after a separator change.
	previousSeparator := g.separator
	g.separator = separator
	g.searchServers = make(map[string]policy.ServerCaps, len(inputs))
	// input supplies search labels without unfiltered tool definitions.
	for _, input := range inputs {
		g.searchServers[input.ServerID] = policy.ServerCaps{Slug: input.Slug, DisplayName: input.DisplayName, Description: input.Description}
	}
	// seen marks the profiles that still exist for server dropping.
	seen := map[string]bool{}
	// profile holds one profile row for the view rebuild.
	for _, profile := range profiles {
		seen[profile.ID] = true
		// rules holds the allow rules of the profile.
		rules, err := g.store.ListProfileRules(ctx, profile.ID)
		if err != nil {
			return nil, err
		}
		// in holds one rule input for the view build.
		in := make([]policy.ProfileRule, 0, len(rules))
		// rule holds one stored rule for conversion.
		for _, rule := range rules {
			in = append(in, policy.ProfileRule{
				Kind: rule.Kind, ServerID: rule.ServerID.String, ToolName: rule.ToolName.String,
			})
		}
		// view holds the rebuilt exposed set of the profile.
		view := policy.BuildProfileView(policy.Profile{
			ID: profile.ID, Name: profile.Name, Rules: in, SignalboxTools: profile.SignalboxTools,
		}, inputs, separator)
		// prev holds the previous authorized set, empty for a new profile.
		prev := g.views[profile.ID]
		if prev.Revision == view.Revision && previousSeparator == separator {
			continue
		}
		// direct identifies the ordinary presentation of this profile.
		direct := serverKey{profileID: profile.ID}
		if g.servers[direct] == nil {
			g.servers[direct] = g.newProfileServer(direct)
		}
		g.syncProfileServer(g.servers[direct], prev, view)
		g.views[profile.ID] = view
		if prev.Revision != "" {
			changed[profile.ID] = g.exposure[profile.ID]
		}
		g.exposure[profile.ID] = EstimateExposure(view, separator, g.systemDefinition)
		delete(g.indexes, profile.ID)
		// key identifies one lazy deferred presentation of the changed profile.
		for key := range g.servers {
			if key.profileID == profile.ID && key.deferred {
				g.syncDeferred(key, prev, view, previousSeparator)
			}
		}
	}
	// key identifies one presentation of a possibly deleted profile.
	for key, srv := range g.servers {
		if seen[key.profileID] {
			continue
		}
		// ss holds one session of the dropped profile for closing.
		for ss := range srv.Sessions() {
			dropped = append(dropped, ss)
		}
		delete(g.servers, key)
		delete(g.views, key.profileID)
		delete(g.exposure, key.profileID)
		delete(g.indexes, key.profileID)
	}
	return dropped, nil
}

// syncDeferred updates the shared search index and this presentation under g.mu.
func (g *Gateway) syncDeferred(key serverKey, prev, view policy.ProfileView, oldSeparator string) {
	// srv is shared by clients with the same profile and configured pins.
	srv := g.servers[key]
	if srv == nil {
		srv = g.newProfileServer(key)
		g.servers[key] = srv
	} else if oldSeparator != g.separator {
		// old is the prefix used by the previously registered tools.
		old := policy.SystemServerID + oldSeparator
		srv.RemoveTools(old+"search_tools", old+"call_tool")
	}
	if _, ready := g.indexes[key.profileID]; !ready {
		g.indexes[key.profileID] = newToolIndex(view.Tools, g.searchServers, policy.SystemServerID+g.separator)
	}
	// names are intersected independently so a withdrawn pin loses its handler.
	names := key.pinnedNames()
	prev.Tools = pinnedTools(prev.Tools, names, oldSeparator)
	view.Tools = pinnedTools(view.Tools, names, g.separator)
	g.syncProfileServer(srv, prev, view)
	if oldSeparator != g.separator {
		g.installDeferred(srv, key.profileID, policy.SystemServerID+g.separator)
	}
}

// newProfileServer creates one profile server with listChanged capabilities,
// completions routed to the upstreams, private list caching, and the
// classification middleware.
func (g *Gateway) newProfileServer(key serverKey) *mcp.Server {
	// profileID selects the same completion routes for both presentations.
	profileID := key.profileID
	// srv holds the profile server under construction.
	srv := mcp.NewServer(&mcp.Implementation{Name: "signalbox", Version: g.version}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{
			Tools:     &mcp.ToolCapabilities{ListChanged: true},
			Prompts:   &mcp.PromptCapabilities{ListChanged: true},
			Resources: &mcp.ResourceCapabilities{ListChanged: true},
		},
		// complete routes completion/complete to the upstream of the reference;
		// setting it declares the completions capability.
		CompletionHandler: g.completionHandler(profileID),
		// cacheListResults marks only the four list results cacheable:
		// reads and discovery carry per-request data, not list data.
		SetCacheable: func(_ context.Context, req mcp.Request, c *mcp.Cacheable) {
			switch req.(type) {
			case *mcp.ListToolsRequest, *mcp.ListPromptsRequest,
				*mcp.ListResourcesRequest, *mcp.ListResourceTemplatesRequest:
				c.TTLMs = cacheTTLMs
				c.CacheScope = cacheScopePrivate
			}
		},
	})
	srv.AddReceivingMiddleware(g.receiveMiddleware(key))
	return srv
}

// syncProfileServer diffs one profile server from the previous view to the
// next view, adding new or changed items and removing dropped ones. Each
// mutating call is guarded by recover so one bad definition cannot stop the
// gateway. The caller holds the write lock.
func (g *Gateway) syncProfileServer(srv *mcp.Server, prev, next policy.ProfileView) {
	// prevTools maps exposed names to the previous exposed tools.
	prevTools := map[string]policy.ExposedTool{}
	// t holds one previous tool for the map.
	for _, t := range prev.Tools {
		prevTools[t.Name] = t
	}
	// nextTools maps exposed names to the next exposed tools.
	nextTools := map[string]policy.ExposedTool{}
	// t holds one next tool for the map.
	for _, t := range next.Tools {
		nextTools[t.Name] = t
	}
	// nextSystem marks the next Signalbox tool names. A name that moves
	// from an upstream tool to a Signalbox tool stays registered, because
	// syncSystemTools replaces it below.
	nextSystem := map[string]bool{}
	// name holds one next Signalbox tool name.
	for _, name := range next.SystemTools {
		nextSystem[name] = true
	}
	// removedTools holds exposed names that left the view.
	var removedTools []string
	// name holds one previous tool name for the removal scan.
	for name := range prevTools {
		if _, ok := nextTools[name]; !ok && !nextSystem[name] {
			removedTools = append(removedTools, name)
		}
	}
	if len(removedTools) > 0 {
		guardSync("remove tools "+strings.Join(removedTools, ","), func() {
			srv.RemoveTools(removedTools...)
		})
	}
	// t holds one next tool for the add scan.
	for _, t := range next.Tools {
		// old holds the previous exposed tool for the change check. The
		// owner matters: when routing moves to another server, the handler
		// closure must be rebound even for an identical definition.
		old, ok := prevTools[t.Name]
		if ok && old.ServerID == t.ServerID && old.UpstreamName == t.UpstreamName && toolJSON(old.Tool) == toolJSON(t.Tool) &&
			reflect.DeepEqual(old.Preset, t.Preset) {
			continue
		}
		// exposed holds the tool under sync for its handler closure.
		exposed := t
		guardSync("add tool "+t.Name, func() {
			// tool carries the exposed name: the SDK registers by Tool.Name.
			tool := *exposed.Tool
			tool.Name = exposed.Name
			srv.AddTool(&tool, g.makeToolHandler(exposed.ServerID, exposed.UpstreamName, exposed.Name, exposed.Preset))
		})
	}
	g.syncSystemTools(srv, prev, next, nextTools)
	g.syncPrompts(srv, prev, next)
	g.syncResources(srv, prev, next)
	g.syncTemplates(srv, prev, next)
}

// syncSystemTools removes the Signalbox tools that left the view and
// installs the ones that joined it, for example after a level change. It runs
// after the upstream tool sync: a removed name that an upstream tool of
// nextTools took over stays registered with the upstream handler. The caller
// holds the write lock.
func (g *Gateway) syncSystemTools(srv *mcp.Server, prev, next policy.ProfileView, nextTools map[string]policy.ExposedTool) {
	// keep marks the next Signalbox tool names.
	keep := map[string]bool{}
	// name holds one next Signalbox tool name.
	for _, name := range next.SystemTools {
		keep[name] = true
	}
	// had marks the previous Signalbox tool names; removed holds the dropped ones.
	had, removed := map[string]bool{}, []string{}
	// name holds one previous Signalbox tool name.
	for _, name := range prev.SystemTools {
		had[name] = true
		if _, upstream := nextTools[name]; !keep[name] && !upstream {
			removed = append(removed, name)
		}
	}
	if len(removed) > 0 {
		guardSync("remove system tools "+strings.Join(removed, ","), func() { srv.RemoveTools(removed...) })
	}
	// added holds the Signalbox tool names that joined the view.
	var added []string
	// name holds one next Signalbox tool name.
	for _, name := range next.SystemTools {
		if !had[name] {
			added = append(added, name)
		}
	}
	g.installSystemTools(srv, added)
}

// syncPrompts diffs one profile server prompts from the previous view to the next view.
func (g *Gateway) syncPrompts(srv *mcp.Server, prev, next policy.ProfileView) {
	// prevPrompts maps exposed names to the previous exposed prompts.
	prevPrompts := map[string]policy.ExposedPrompt{}
	// p holds one previous prompt for the map.
	for _, p := range prev.Prompts {
		prevPrompts[p.Name] = p
	}
	// nextPrompts maps exposed names to the next exposed prompts.
	nextPrompts := map[string]policy.ExposedPrompt{}
	// p holds one next prompt for the map.
	for _, p := range next.Prompts {
		nextPrompts[p.Name] = p
	}
	// removed holds exposed names that left the view.
	var removed []string
	// name holds one previous prompt name for the removal scan.
	for name := range prevPrompts {
		if _, ok := nextPrompts[name]; !ok {
			removed = append(removed, name)
		}
	}
	if len(removed) > 0 {
		guardSync("remove prompts "+strings.Join(removed, ","), func() {
			srv.RemovePrompts(removed...)
		})
	}
	// p holds one next prompt for the add scan.
	for _, p := range next.Prompts {
		// old holds the previous exposed prompt for the change check.
		old, ok := prevPrompts[p.Name]
		if ok && old.ServerID == p.ServerID && old.UpstreamName == p.UpstreamName && toolJSON(old.Prompt) == toolJSON(p.Prompt) {
			continue
		}
		// exposed holds the prompt under sync for its handler closure.
		exposed := p
		guardSync("add prompt "+p.Name, func() {
			// prompt carries the exposed name: the SDK registers by Prompt.Name.
			prompt := *exposed.Prompt
			prompt.Name = exposed.Name
			srv.AddPrompt(&prompt, g.makePromptHandler(exposed.ServerID, exposed.UpstreamName, exposed.Name))
		})
	}
}

// syncResources diffs one profile server resources from the previous view to the next view.
func (g *Gateway) syncResources(srv *mcp.Server, prev, next policy.ProfileView) {
	// prevResources maps URIs to the previous exposed resources.
	prevResources := map[string]policy.ExposedResource{}
	// r holds one previous resource for the map.
	for _, r := range prev.Resources {
		prevResources[r.URI] = r
	}
	// nextResources maps URIs to the next exposed resources.
	nextResources := map[string]policy.ExposedResource{}
	// r holds one next resource for the map.
	for _, r := range next.Resources {
		nextResources[r.URI] = r
	}
	// removed holds URIs that left the view.
	var removed []string
	// uri holds one previous URI for the removal scan.
	for uri := range prevResources {
		if _, ok := nextResources[uri]; !ok {
			removed = append(removed, uri)
		}
	}
	if len(removed) > 0 {
		guardSync("remove resources "+strings.Join(removed, ","), func() {
			srv.RemoveResources(removed...)
		})
	}
	// r holds one next resource for the add scan.
	for _, r := range next.Resources {
		// old holds the previous exposed resource for the change check.
		old, ok := prevResources[r.URI]
		if ok && old.ServerID == r.ServerID && toolJSON(old.Resource) == toolJSON(r.Resource) {
			continue
		}
		// exposed holds the resource under sync for its handler closure.
		exposed := r
		guardSync("add resource "+r.URI, func() {
			srv.AddResource(exposed.Resource, g.makeResourceHandler(exposed.ServerID))
		})
	}
}

// syncTemplates diffs one profile server resource templates from the previous view to the next view.
func (g *Gateway) syncTemplates(srv *mcp.Server, prev, next policy.ProfileView) {
	// prevTemplates maps templates to the previous exposed templates.
	prevTemplates := map[string]policy.ExposedTemplate{}
	// t holds one previous template for the map.
	for _, t := range prev.Templates {
		prevTemplates[t.URITemplate] = t
	}
	// nextTemplates maps templates to the next exposed templates.
	nextTemplates := map[string]policy.ExposedTemplate{}
	// t holds one next template for the map.
	for _, t := range next.Templates {
		nextTemplates[t.URITemplate] = t
	}
	// removed holds templates that left the view.
	var removed []string
	// tmpl holds one previous template for the removal scan.
	for tmpl := range prevTemplates {
		if _, ok := nextTemplates[tmpl]; !ok {
			removed = append(removed, tmpl)
		}
	}
	if len(removed) > 0 {
		guardSync("remove templates "+strings.Join(removed, ","), func() {
			srv.RemoveResourceTemplates(removed...)
		})
	}
	// t holds one next template for the add scan.
	for _, t := range next.Templates {
		// old holds the previous exposed template for the change check.
		old, ok := prevTemplates[t.URITemplate]
		if ok && old.ServerID == t.ServerID && toolJSON(old.Template) == toolJSON(t.Template) {
			continue
		}
		// exposed holds the template under sync for its handler closure.
		exposed := t
		guardSync("add template "+t.URITemplate, func() {
			srv.AddResourceTemplate(exposed.Template, g.makeResourceHandler(exposed.ServerID))
		})
	}
}

// guardSync runs one sync mutation, logging and skipping a panic from a bad
// upstream definition instead of stopping the gateway.
func guardSync(what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Warn("gateway sync skipped bad definition", "what", what, "panic", r)
		}
	}()
	fn()
}

// toolJSON renders one definition for the sync change check. Unmarshalable
// values cannot occur for cache-decoded definitions, so errors encode empty.
func toolJSON(v any) string {
	// raw holds the encoded definition for comparison.
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}
