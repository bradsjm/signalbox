// Downstream request classification and upstream forwarding: the receiving
// middleware fills the session map and reports denied and unknown names,
// and each tool, prompt, and resource handler forwards to its upstream.
package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yosida95/uritemplate/v3"
	"go.opentelemetry.io/otel/trace"

	"signalbox/internal/policy"
	"signalbox/internal/tracing"
	"signalbox/internal/upstream"
)

// receiveMiddleware returns the middleware shared by all profile servers. It
// records each legacy session under its client for DisconnectClient and
// classifies unknown names as denied or unknown before the SDK lookup. An
// upstream -32602 is never denied: the tool handler reports it instead,
// because this middleware only reports when the name is absent from the view.
// A Signalbox tool call gets its record from one view snapshot and the
// handler outcome, so a SyncAll between the snapshot and the SDK lookup
// cannot drop the record or log a level-down call as a protocol error.
func (g *Gateway) receiveMiddleware(key serverKey) mcp.Middleware {
	// profileID selects the shared authorization and telemetry scope.
	profileID := key.profileID
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (res mcp.Result, callErr error) {
			// clientID holds the authenticated downstream client.
			clientID := requestClient(req)
			// span covers the whole request; the handlers add the call outcome
			// through emit, and a returned error marks it failed here.
			ctx, span := g.startServerSpan(ctx, profileID, method, req, clientID)
			// fixedStatus reports that a Signalbox, denied, or unknown call event
			// set the span status with its fixed text and outcome class. The
			// returned error must not replace them: its text can quote argument values.
			fixedStatus := false
			defer func() {
				if callErr != nil && !fixedStatus {
					tracing.SetError(span, callErr)
				}
				span.End()
			}()
			// sess holds the server session of the request: a legacy session,
			// or the per-request session of a modern stateless request.
			sess, _ := req.GetSession().(*mcp.ServerSession)
			// override follows the initialize URL throughout a legacy session, even on a bare POST.
			var override string
			if clientID != "" {
				override = exposureOverride(req.GetExtra().TokenInfo)
				if sess != nil && sess.ID() != "" {
					if owner, known := g.legacyOwner(sess.ID()); known {
						override = owner.override
					}
				}
				g.mu.RLock()
				// current also detects a session that raced an exposure change.
				current, ok := g.route(clientID, override)
				g.mu.RUnlock()
				if !ok || current != key {
					if sess != nil && sess.ID() != "" {
						go g.closeSessions([]*mcp.ServerSession{sess})
					}
					return refusedRequest(req, errProfileChanged)
				}
			}
			// callCtx is the handler context that Close and closeSessions cancel.
			callCtx, untrack, ok := g.trackCall(ctx, clientID, sess)
			if !ok {
				return refusedRequest(req, context.Canceled)
			}
			defer untrack()
			ctx = callCtx
			g.recordSession(req, clientID, override)
			if override != "" {
				ctx = context.WithValue(ctx, exposureOverrideKey{}, true)
			}
			if clientID != "" && g.onSeen != nil {
				// era, agentName and agentVersion describe the caller.
				era, agentName, agentVersion, protocolVersion := requestFacts(req)
				g.onSeen(Seen{
					ClientID: clientID, AgentName: agentName, AgentVersion: agentVersion, Era: era,
					SourceIP: g.clientAddr(clientID), ProtocolVersion: protocolVersion,
				})
			}
			// prefix selects the two discovery names and their instructions.
			var prefix string
			if key.deferred {
				g.mu.RLock()
				prefix = policy.SystemServerID + g.separator
				g.mu.RUnlock()
			}
			// name identifies wrappers whose handlers record discovery or the actual upstream call.
			name, _ := requestName(method, req)
			// outcome, owner and system classify requests other than the two wrappers.
			var outcome, owner, system string
			if !key.deferred || method != methodCallTool || !wrapperName(prefix, name) {
				outcome, owner, system = g.classify(key, method, req)
			}
			if system != "" {
				defer g.trackInFlight(clientID, signalboxServerID)()
			}
			// started marks the request arrival for a Signalbox call record.
			started := time.Now()
			// res holds the handler result; callErr holds the SDK lookup or handler error.
			res, callErr = next(ctx, method, req)
			// lateSystem reports a denied Signalbox name whose handler ran,
			// because a SyncAll installed the tool before the SDK lookup.
			lateSystem := outcome == OutcomeDenied && owner == signalboxServerID && callErr == nil
			fixedStatus = system != "" || lateSystem || (callErr != nil && (outcome == OutcomeDenied || outcome == OutcomeUnknown))
			switch {
			case system != "" && callErr != nil && !g.viewHasSystemTool(profileID, system):
				// A SyncAll removed the tool before the SDK lookup: the call
				// is above the level now, so record it as denied.
				outcome, owner = OutcomeDenied, signalboxServerID
			case system != "":
				g.recordSystemCall(ctx, req, clientID, system, started, res, callErr)
			case lateSystem:
				// name holds the Signalbox tool name that the handler served.
				name, _ := requestName(method, req)
				g.recordSystemCall(ctx, req, clientID, name, started, res, callErr)
			}
			// The SDK fills instructions from fixed server options; the
			// profile view holds the current text, so set it on each answer.
			// instructions points to the response field for the negotiated protocol era.
			var instructions *string
			switch r := res.(type) {
			case *mcp.InitializeResult:
				instructions = &r.Instructions
			case *mcp.DiscoverResult:
				instructions = &r.Instructions
			}
			if instructions != nil {
				if view, ok := g.ProfileView(profileID); ok {
					*instructions = view.Instructions
					if key.deferred {
						*instructions = deferredInstructions(prefix, *instructions)
					}
				}
			}
			if callErr != nil && (outcome == OutcomeDenied || outcome == OutcomeUnknown) {
				// era, agentName and agentVersion describe the caller.
				era, agentName, agentVersion, _ := requestFacts(req)
				// name holds the exposed name or URI of the request.
				name, kind := requestName(method, req)
				// errText holds the stored error; a Signalbox denial gets a
				// fixed text, because a handler error can quote argument values.
				errText := callErr.Error()
				if owner == signalboxServerID {
					errText = systemDeniedText
				}
				g.emit(ctx, CallEvent{
					Started: time.Now(), ClientID: clientID, AgentName: agentName,
					AgentVersion: agentVersion, Era: era, ServerID: owner,
					Kind: kind, Name: name, Outcome: outcome, Error: errText,
				})
			}
			return res, callErr
		}
	}
}

// viewHasSystemTool reports whether the current synced view of a profile
// exposes the Signalbox tool with the exposed name.
func (g *Gateway) viewHasSystemTool(profileID, name string) bool {
	// view holds the synced exposed set of the profile.
	view, ok := g.ProfileView(profileID)
	return ok && slices.Contains(view.SystemTools, name)
}

// systemToolErrorText, systemProtocolErrorText, and systemDeniedText are the
// fixed error texts of Signalbox call records. The tool and SDK error texts can quote argument
// values, such as a literal env value, so the record never stores them; the
// client gets the full text in its answer.
const (
	systemToolErrorText     = "The Signalbox tool returned an error. The error text is not stored because it can hold argument values."
	systemProtocolErrorText = "The Signalbox tool call failed with a protocol error. The error text is not stored because it can hold argument values."
	systemDeniedText        = "The Signalbox tool is above the Signalbox tools level of the client's profile."
)

// recordSystemCall emits the call record of one Signalbox tool call with the
// server ID signalbox, no payload, and a fixed error text (TDS section 5.11),
// and writes one log line without the arguments. A cancelled context gives
// cancelled, a result with isError gives tool_error, and an error without a
// result gives protocol_error.
func (g *Gateway) recordSystemCall(ctx context.Context, req mcp.Request, clientID, name string, started time.Time, res mcp.Result, callErr error) {
	// outcome and errText hold the classified result of the call.
	outcome, errText := OutcomeOK, ""
	// tool holds the tool result, nil after a protocol error.
	tool, _ := res.(*mcp.CallToolResult)
	switch {
	case ctx.Err() != nil:
		outcome, errText = OutcomeCancelled, ctx.Err().Error()
	case callErr != nil:
		outcome, errText = OutcomeProtocolError, systemProtocolErrorText
	case tool != nil && tool.IsError:
		outcome, errText = OutcomeToolError, systemToolErrorText
	}
	// era, agentName and agentVersion describe the caller.
	era, agentName, agentVersion, _ := requestFacts(req)
	// duration holds the handler wall time.
	duration := time.Since(started)
	g.emit(ctx, CallEvent{
		Started: started, Duration: duration, ClientID: clientID, AgentName: agentName,
		AgentVersion: agentVersion, Era: era, ServerID: signalboxServerID,
		Kind: KindTool, Name: name, Outcome: outcome, Error: errText,
	})
	slog.InfoContext(ctx, "signalbox tool call", "client", clientID, "tool", name,
		"duration_ms", duration.Milliseconds(), "outcome", outcome)
}

// errProfileChanged is returned for a request on a session whose client
// moved to another profile.
var errProfileChanged = errors.New("signalbox: the client's profile changed; reconnect")

// refusedRequest answers a refused request: notifications get no reply and
// no error, calls get err.
func refusedRequest(req mcp.Request, err error) (mcp.Result, error) {
	if !req.GetID().IsValid() {
		return nil, nil
	}
	return nil, err
}

// trackCall registers a cancellable context for one handler call so Close,
// DisconnectClient, and closeSessions can end it. It returns the child
// context and a function that cancels and unregisters it. It reports false,
// without registering, when the session is being closed.
func (g *Gateway) trackCall(ctx context.Context, clientID string, sess *mcp.ServerSession) (context.Context, func(), bool) {
	// id numbers this call in the cancel map.
	id := g.modernSeq.Add(1)
	g.callsMu.Lock()
	if sess != nil && g.closing[sess] > 0 {
		g.callsMu.Unlock()
		return ctx, nil, false
	}
	// child is the cancellable handler context.
	child, cancel := context.WithCancel(ctx)
	if g.calls == nil {
		g.calls = map[uint64]trackedCall{}
	}
	g.calls[id] = trackedCall{clientID: clientID, session: sess, cancel: cancel}
	g.callsMu.Unlock()
	return child, func() {
		g.callsMu.Lock()
		delete(g.calls, id)
		g.callsMu.Unlock()
		cancel()
	}, true
}

// cancelCalls cancels every in-flight call that match accepts. The entries
// stay in the map; each call's untrack removes its own. The cancel functions
// run after callsMu is released.
func (g *Gateway) cancelCalls(match func(trackedCall) bool) {
	g.callsMu.Lock()
	// cancels holds the cancel functions of the matching calls.
	cancels := make([]context.CancelFunc, 0, len(g.calls))
	// call holds one in-flight call for the match test.
	for _, call := range g.calls {
		if match(call) {
			cancels = append(cancels, call.cancel)
		}
	}
	g.callsMu.Unlock()
	// cancel ends one matching call.
	for _, cancel := range cancels {
		cancel()
	}
}

// closeSessions ends server sessions without holding any gateway lock. It
// first marks the sessions closing, so no new call on them starts, then
// cancels their in-flight calls, because the SDK session close waits for
// running calls. It closes each session and forgets its client entry.
// Modern stateless sessions have no ID, so the sessions are keyed by pointer.
func (g *Gateway) closeSessions(sessions []*mcp.ServerSession) {
	// set holds the sessions to close.
	set := map[*mcp.ServerSession]bool{}
	// ss holds one session for the set.
	for _, ss := range sessions {
		set[ss] = true
	}
	// cancels holds the cancel functions of the in-flight calls on these sessions.
	var cancels []context.CancelFunc
	g.callsMu.Lock()
	if g.closing == nil {
		g.closing = map[*mcp.ServerSession]int{}
	}
	// ss holds one session to mark closing.
	for ss := range set {
		g.closing[ss]++
	}
	// call holds one in-flight call for the session match.
	for _, call := range g.calls {
		if call.session != nil && set[call.session] {
			cancels = append(cancels, call.cancel)
		}
	}
	g.callsMu.Unlock()
	// cancel ends one in-flight call on a closing session.
	for _, cancel := range cancels {
		cancel()
	}
	// ss holds one session to close.
	for _, ss := range sessions {
		_ = ss.Close()
		if id := ss.ID(); id != "" {
			g.sessionClient.Delete(id)
		}
	}
	g.callsMu.Lock()
	// ss holds one session to unmark.
	for ss := range set {
		if g.closing[ss]--; g.closing[ss] <= 0 {
			delete(g.closing, ss)
		}
	}
	g.callsMu.Unlock()
}

// requestClient returns the client ID bound to one downstream request, or
// empty when the request carries no bearer identity.
func requestClient(req mcp.Request) string {
	// extra holds the transport extras of the request.
	extra := req.GetExtra()
	if extra == nil || extra.TokenInfo == nil {
		return ""
	}
	return extra.TokenInfo.UserID
}

// recordSession maps one legacy session ID to its client. Modern requests
// carry a calendar protocol version in _meta and use temporary sessions,
// which are never recorded so the map stays bounded.
func (g *Gateway) recordSession(req mcp.Request, clientID, override string) {
	if clientID == "" {
		return
	}
	// sess holds the server session of the request, if any. Other session
	// kinds carry no legacy state worth recording.
	sess, ok := req.GetSession().(*mcp.ServerSession)
	if !ok || sess == nil || sess.ID() == "" {
		return
	}
	// params holds the request params for the era check. The list methods,
	// ping, and notifications/initialized carry no params; HasParams tells
	// those apart from requests that do, because GetParams returns a
	// non-nil Params holding a nil pointer for them.
	if mcp.HasParams(req) {
		// params holds the present params for the _meta check.
		if params := req.GetParams(); params != nil {
			// version holds the modern protocol version from _meta, if present.
			if version, ok := params.GetMeta()[mcp.MetaKeyProtocolVersion].(string); ok && isModernVersion(version) {
				return
			}
		}
	}
	// loaded reports whether the session was already known; only the first
	// request of a session starts its end watcher.
	_, loaded := g.sessionClient.LoadOrStore(sess.ID(), sessionOwner{clientID: clientID, override: override})
	if !loaded {
		go g.watchSession(sess)
	}
}

// watchSession deletes one legacy session ID from the client map when the
// session ends, so the map never grows with dead sessions.
func (g *Gateway) watchSession(sess *mcp.ServerSession) {
	// waitErr reports the session end; the result is irrelevant here.
	_ = sess.Wait()
	g.sessionClient.Delete(sess.ID())
}

// classify maps one tools/call, prompts/get, or resources/read name to
// denied when it is absent from the view of the profile but present in
// another profile's view, and to unknown when it is nowhere. Other methods
// and names inside the view report empty. The owner server ID is set for
// denied. system holds the name of a Signalbox tool call in the view, read
// from the same view snapshot as the outcome. The middleware checked before
// that the client still uses this profile and presentation.
func (g *Gateway) classify(key serverKey, method string, req mcp.Request) (outcome, owner, system string) {
	// name holds the exposed name or URI; kind holds its call kind.
	name, kind := requestName(method, req)
	if name == "" {
		return "", "", ""
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	// own holds the profile's exposed set.
	own, ok := g.views[key.profileID]
	if ok && kind == KindTool && slices.Contains(own.SystemTools, name) {
		return "", "", name
	}
	if server, found := viewOwner(own, kind, name); found {
		// Deferred registers upstream handlers only for authorized pins.
		if key.deferred && kind == KindTool && !slices.Contains(key.pinnedNames(), name) {
			return OutcomeDenied, server, ""
		}
		return "", "", ""
	}
	// A Signalbox tool above the level of the profile is denied, also when
	// no other profile has its level.
	if kind == KindTool && g.isSystemToolName(name) {
		return OutcomeDenied, signalboxServerID, ""
	}
	// id holds one other profile ID for the denied scan.
	for id, view := range g.views {
		if id == key.profileID {
			continue
		}
		// ownerID holds the owning server of the name; found reports a match.
		if ownerID, found := viewOwner(view, kind, name); found {
			return OutcomeDenied, ownerID, ""
		}
	}
	return OutcomeUnknown, "", ""
}

// requestName extracts the exposed tool, prompt, or resource name of one
// downstream request with its call kind. Other methods and requests without
// params report empty.
func requestName(method string, req mcp.Request) (name, kind string) {
	if !mcp.HasParams(req) {
		return "", ""
	}
	// params holds the request params for the type switch.
	params := req.GetParams()
	if params == nil {
		return "", ""
	}
	switch method {
	case methodCallTool:
		// call holds the tool call params for the name.
		call, ok := params.(*mcp.CallToolParamsRaw)
		if !ok || call == nil {
			return "", ""
		}
		return call.Name, KindTool
	case methodGetPrompt:
		// prompt holds the prompt params for the name.
		prompt, ok := params.(*mcp.GetPromptParams)
		if !ok || prompt == nil {
			return "", ""
		}
		return prompt.Name, KindPrompt
	case methodReadResource:
		// resource holds the resource params for the URI.
		resource, ok := params.(*mcp.ReadResourceParams)
		if !ok || resource == nil {
			return "", ""
		}
		return resource.URI, KindResource
	default:
		return "", ""
	}
}

// viewOwner returns the owning server of a name of a kind in one exposed
// set: exact matches for tools, prompts, and resources, plus template
// matches for resource URIs.
func viewOwner(view policy.ProfileView, kind, name string) (string, bool) {
	switch kind {
	case KindTool:
		// t holds one exposed tool for the name check.
		for _, t := range view.Tools {
			if t.Name == name {
				return t.ServerID, true
			}
		}
	case KindPrompt:
		// p holds one exposed prompt for the name check.
		for _, p := range view.Prompts {
			if p.Name == name {
				return p.ServerID, true
			}
		}
	case KindResource:
		// r holds one exposed resource for the URI check.
		for _, r := range view.Resources {
			if r.URI == name {
				return r.ServerID, true
			}
		}
		// t holds one exposed template for the URI match.
		for _, t := range view.Templates {
			// tmpl matches like the go-sdk resource router; BuildProfileView
			// keeps only templates that parse.
			tmpl, err := uritemplate.New(t.URITemplate)
			if err == nil && tmpl.Regexp().MatchString(name) {
				return t.ServerID, true
			}
		}
	}
	return "", false
}

// requestIdentity is implemented by every mcp.ServerRequest and reports the
// negotiated protocol version and the client label of the request.
type requestIdentity interface {
	// ProtocolVersion returns the protocol version of the request.
	ProtocolVersion() string
	// ClientInfo returns the client label, or nil when the client sent none.
	ClientInfo() *mcp.Implementation
}

// requestFacts returns the downstream era, agent label, and protocol version
// of one request. An initialize request carries them in its params, because
// its session has no initialize params yet. A legacy session reports the
// version the gateway negotiated, not the version the client asked for.
func requestFacts(req mcp.Request) (era, agentName, agentVersion, protocolVersion string) {
	era = EraLegacy
	// info holds the downstream client label, if the client sent one.
	var info *mcp.Implementation
	if init, ok := req.(*mcp.ServerRequest[*mcp.InitializeParams]); ok {
		if init.Params != nil {
			protocolVersion = negotiatedLegacyVersion(init.Params.ProtocolVersion)
			info = init.Params.ClientInfo
		}
	} else if r, ok := req.(requestIdentity); ok {
		protocolVersion = r.ProtocolVersion()
		// A version outside _meta comes from the initialize params of a
		// legacy session, so it is the requested version.
		if _, inMeta := metaProtocolVersion(req); !inMeta && protocolVersion != "" {
			protocolVersion = negotiatedLegacyVersion(protocolVersion)
		}
		era = eraOfProtocol(protocolVersion)
		info = r.ClientInfo()
	}
	if info != nil {
		agentName, agentVersion = info.Name, info.Version
	}
	return era, agentName, agentVersion, protocolVersion
}

// metaProtocolVersion returns the protocol version in the _meta of a modern
// request. The list methods, ping, and notifications carry no params, so
// HasParams guards GetParams, which returns a typed nil for them.
func metaProtocolVersion(req mcp.Request) (string, bool) {
	if !mcp.HasParams(req) {
		return "", false
	}
	// params holds the present request params.
	params := req.GetParams()
	if params == nil {
		return "", false
	}
	// version holds the _meta protocol version, if present.
	version, ok := params.GetMeta()[mcp.MetaKeyProtocolVersion].(string)
	return version, ok
}

// negotiatedLegacyVersion returns the version that the initialize handshake
// of the go-sdk answers for a requested version: the requested version when
// the SDK supports it and it is older than 2026-07-28, else the newest
// supported version older than 2026-07-28.
func negotiatedLegacyVersion(requested string) string {
	// supported holds the SDK versions, newest first.
	supported := mcp.SupportedProtocolVersions()
	if requested < "2026-07-28" && slices.Contains(supported, requested) {
		return requested
	}
	// v holds one supported version.
	for _, v := range supported {
		if v < "2026-07-28" {
			return v
		}
	}
	return ""
}

// eraOfProtocol maps one negotiated protocol version to modern or legacy.
func eraOfProtocol(version string) string {
	if version >= "2026-07-28" {
		return EraModern
	}
	return EraLegacy
}

// mergePreset returns the call arguments with each preset value set over the
// downstream value of the same name. Nil or null arguments count as an empty
// object; any other non-object value is an error.
func mergePreset(arguments json.RawMessage, preset map[string]json.RawMessage) (json.RawMessage, error) {
	// merged holds the downstream arguments as raw JSON values, so numbers keep
	// every digit, and receives the preset values.
	merged := map[string]json.RawMessage{}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &merged); err != nil {
			return nil, errors.New("arguments must be an object")
		}
		// A JSON null decodes to a nil map.
		if merged == nil {
			merged = map[string]json.RawMessage{}
		}
	}
	// name holds one preset argument name.
	for name, value := range preset {
		merged[name] = value
	}
	return json.Marshal(merged)
}

// makeToolHandler returns the closure that forwards one exposed tool to its
// upstream server per TDS section 5.2.4. A non-nil preset holds fixed
// arguments that replace the downstream values of the same names.
func (g *Gateway) makeToolHandler(serverID, upstreamName, exposedName string, preset map[string]json.RawMessage) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if !mcp.HasParams(req) {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "missing params"}
		}
		// start marks the downstream arrival time for the call event.
		start := time.Now()
		// clientID holds the authenticated downstream client.
		clientID := requestClient(req)
		defer g.trackInFlight(clientID, serverID)()
		// era, agentName and agentVersion describe the caller.
		era, agentName, agentVersion, _ := requestFacts(req)
		// payloads holds the captured arguments and result of this call.
		var payloads callPayloads
		if g.capturesPayloads(serverID) {
			payloads.arguments = rawArguments(req.Params.Arguments)
		}
		// report emits one call event for this attempt.
		report := func(outcome, errText string) {
			g.emit(ctx, CallEvent{
				Started: start, Duration: time.Since(start), ClientID: clientID,
				AgentName: agentName, AgentVersion: agentVersion, Era: era,
				ServerID: serverID, Kind: KindTool, Name: exposedName,
				Outcome: outcome, Error: errText,
				Arguments: payloads.arguments, Result: payloads.result,
			})
		}
		// sm holds the routing data of the server; state holds its last known state.
		sm, state, ready := g.readyServer(serverID)
		if !ready {
			// text names the server state for the model to read.
			text := notReadyText(sm, serverID, state)
			report(OutcomeNotReady, text)
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: text}},
				IsError: true,
			}, nil
		}
		// sess holds the live upstream session.
		sess, ok := g.upstream.Session(serverID)
		if !ok {
			// text names the server state for the model to read.
			text := notReadyText(sm, serverID, state)
			report(OutcomeNotReady, text)
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: text}},
				IsError: true,
			}, nil
		}
		// routeKey maps upstream progress back to this request; release ends
		// the route when the call ends.
		routeKey, release, keyErr := g.progressRoute(ctx, req.Session, serverID, req.Params.GetProgressToken())
		if keyErr != nil {
			report(OutcomeProtocolError, keyErr.Error())
			return nil, keyErr
		}
		defer release()
		// st unwraps the MRTR retry state, if this call is a retry.
		st, err := g.mrtrUnwrap(req.Params.RequestState, clientID, methodCallTool, exposedName, serverID)
		if err != nil {
			report(OutcomeProtocolError, err.Error())
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
		}
		// upParams carries the upstream call with the gateway-unique progress
		// token instead of the downstream one, so concurrent downstream calls
		// sharing one token never collide on the shared upstream session.
		upParams := &mcp.CallToolParams{
			Meta:           g.forwardMeta(req.Params.GetMeta(), req.ClientCapabilities(), g.upstreamEra(serverID)),
			Name:           upstreamName,
			InputResponses: req.Params.InputResponses, RequestState: st.Rs,
		}
		// Omitted or null arguments stay nil so the SDK sends {} instead of null.
		if len(req.Params.Arguments) > 0 && !bytes.Equal(req.Params.Arguments, []byte("null")) {
			upParams.Arguments = req.Params.Arguments
		}
		if preset != nil {
			// merged holds the downstream arguments with the preset values on top.
			merged, mergeErr := mergePreset(req.Params.Arguments, preset)
			if mergeErr != nil {
				report(OutcomeProtocolError, mergeErr.Error())
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: mergeErr.Error()}
			}
			upParams.Arguments = merged
		}
		if routeKey != "" {
			upParams.SetProgressToken(routeKey)
		}
		// step holds the upstream outcome, or a bridged elicitation round.
		step, ferr := g.forward(ctx, forwardCall{
			serverID: serverID, clientID: clientID, method: methodCallTool, name: exposedName,
			caps: req.ClientCapabilities(), session: req.Session, progressToken: req.Params.GetProgressToken(),
			routeKey: routeKey, timeout: g.callTimeout(ctx, sm),
		}, st, req.Params.InputResponses, func(c context.Context) (any, error) { return sess.CallTool(c, upParams) })
		if ferr != nil {
			report(OutcomeProtocolError, ferr.Error())
			return nil, ferr
		}
		if step.requests != nil {
			report(OutcomeInputRequired, "")
			return &mcp.CallToolResult{InputRequests: step.requests, RequestState: step.state}, nil
		}
		// res holds the upstream result for pass-through.
		res, _ := step.res.(*mcp.CallToolResult)
		if step.err != nil {
			payloads.setError(step.err)
			return g.toolCallError(ctx, ctx, step.err, sm, report)
		}
		// The upstream answered, so health checks may skip it for a while.
		g.upstream.MarkActivity(serverID)
		res.Meta = withoutServerInfo(res.Meta)
		if res.NeedsInput() {
			// requests and sealed hold the input requests and the upstream state
			// bound to this client, method, and name per TDS section 5.2.5.
			requests, sealed, serr := g.mrtrForward(res.InputRequests, mrtrState{
				V: mrtrVersion, Sid: serverID, Cid: clientID, M: methodCallTool,
				N: exposedName, Rs: res.RequestState, Exp: time.Now().Add(mrtrTTL).Unix(),
			})
			if serr != nil {
				report(OutcomeProtocolError, serr.Error())
				return nil, serr
			}
			report(OutcomeInputRequired, "")
			return &mcp.CallToolResult{InputRequests: requests, RequestState: sealed}, nil
		}
		payloads.setResult(res)
		if res.IsError {
			report(OutcomeToolError, toolText(res))
			return res, nil
		}
		report(OutcomeOK, "")
		return res, nil
	}
}

// makePromptHandler returns the closure that forwards one exposed prompt to
// its upstream server.
func (g *Gateway) makePromptHandler(serverID, upstreamName, exposedName string) mcp.PromptHandler {
	return func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		if !mcp.HasParams(req) {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "missing params"}
		}
		// start marks the downstream arrival time for the call event.
		start := time.Now()
		// clientID holds the authenticated downstream client.
		clientID := requestClient(req)
		defer g.trackInFlight(clientID, serverID)()
		// era, agentName and agentVersion describe the caller.
		era, agentName, agentVersion, _ := requestFacts(req)
		// payloads holds the captured arguments and result of this call.
		var payloads callPayloads
		if g.capturesPayloads(serverID) {
			payloads.arguments = rawArguments(req.Params.Arguments)
		}
		// report emits one call event for this attempt.
		report := func(outcome, errText string) {
			g.emit(ctx, CallEvent{
				Started: start, Duration: time.Since(start), ClientID: clientID,
				AgentName: agentName, AgentVersion: agentVersion, Era: era,
				ServerID: serverID, Kind: KindPrompt, Name: exposedName,
				Outcome: outcome, Error: errText,
				Arguments: payloads.arguments, Result: payloads.result,
			})
		}
		// sm holds the routing data of the server; state holds its last known state.
		sm, state, ready := g.readyServer(serverID)
		if !ready {
			// text names the server state.
			text := notReadyText(sm, serverID, state)
			report(OutcomeNotReady, text)
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: text}
		}
		// sess holds the live upstream session.
		sess, ok := g.upstream.Session(serverID)
		if !ok {
			// text names the server state.
			text := notReadyText(sm, serverID, state)
			report(OutcomeNotReady, text)
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: text}
		}
		// routeKey maps upstream progress back to this request; release ends
		// the route when the call ends.
		routeKey, release, keyErr := g.progressRoute(ctx, req.Session, serverID, req.Params.GetProgressToken())
		if keyErr != nil {
			report(OutcomeProtocolError, keyErr.Error())
			return nil, keyErr
		}
		defer release()
		// st unwraps the MRTR retry state, if this call is a retry.
		st, err := g.mrtrUnwrap(req.Params.RequestState, clientID, methodGetPrompt, exposedName, serverID)
		if err != nil {
			report(OutcomeProtocolError, err.Error())
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
		}
		// upParams carries the upstream call with the gateway-unique progress token.
		upParams := &mcp.GetPromptParams{
			Meta: g.forwardMeta(req.Params.GetMeta(), req.ClientCapabilities(), g.upstreamEra(serverID)),
			Name: upstreamName, Arguments: req.Params.Arguments,
			InputResponses: req.Params.InputResponses, RequestState: st.Rs,
		}
		if routeKey != "" {
			upParams.SetProgressToken(routeKey)
		}
		// step holds the upstream outcome, or a bridged elicitation round.
		step, ferr := g.forward(ctx, forwardCall{
			serverID: serverID, clientID: clientID, method: methodGetPrompt, name: exposedName,
			caps: req.ClientCapabilities(), session: req.Session, progressToken: req.Params.GetProgressToken(),
			routeKey: routeKey, timeout: g.callTimeout(ctx, sm),
		}, st, req.Params.InputResponses, func(c context.Context) (any, error) { return sess.GetPrompt(c, upParams) })
		if ferr != nil {
			report(OutcomeProtocolError, ferr.Error())
			return nil, ferr
		}
		if step.requests != nil {
			report(OutcomeInputRequired, "")
			return &mcp.GetPromptResult{InputRequests: step.requests, RequestState: step.state}, nil
		}
		// res holds the upstream result for pass-through.
		res, _ := step.res.(*mcp.GetPromptResult)
		if step.err != nil {
			payloads.setError(step.err)
			return g.promptCallError(ctx, ctx, step.err, sm, report)
		}
		// The upstream answered, so health checks may skip it for a while.
		g.upstream.MarkActivity(serverID)
		res.Meta = withoutServerInfo(res.Meta)
		if res.NeedsInput() {
			// requests and sealed hold the input requests and the upstream state
			// bound to this client, method, and name.
			requests, sealed, serr := g.mrtrForward(res.InputRequests, mrtrState{
				V: mrtrVersion, Sid: serverID, Cid: clientID, M: methodGetPrompt,
				N: exposedName, Rs: res.RequestState, Exp: time.Now().Add(mrtrTTL).Unix(),
			})
			if serr != nil {
				report(OutcomeProtocolError, serr.Error())
				return nil, serr
			}
			report(OutcomeInputRequired, "")
			return &mcp.GetPromptResult{Description: res.Description, Messages: res.Messages, InputRequests: requests, RequestState: sealed}, nil
		}
		payloads.setResult(res)
		report(OutcomeOK, "")
		return res, nil
	}
}

// makeResourceHandler returns the closure that forwards one exposed resource
// or template match to its owning upstream server. Resource URIs pass
// through unchanged, so the downstream URI is the upstream URI.
func (g *Gateway) makeResourceHandler(serverID string) mcp.ResourceHandler {
	return func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		if !mcp.HasParams(req) {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "missing params"}
		}
		// start marks the downstream arrival time for the call event.
		start := time.Now()
		// clientID holds the authenticated downstream client.
		clientID := requestClient(req)
		defer g.trackInFlight(clientID, serverID)()
		// era, agentName and agentVersion describe the caller.
		era, agentName, agentVersion, _ := requestFacts(req)
		// uri is the downstream and upstream resource URI.
		uri := req.Params.URI
		// payloads holds the captured arguments and result of this call.
		var payloads callPayloads
		if g.capturesPayloads(serverID) {
			payloads.arguments, _ = json.Marshal(map[string]string{"uri": uri})
		}
		// report emits one call event for this attempt.
		report := func(outcome, errText string) {
			g.emit(ctx, CallEvent{
				Started: start, Duration: time.Since(start), ClientID: clientID,
				AgentName: agentName, AgentVersion: agentVersion, Era: era,
				ServerID: serverID, Kind: KindResource, Name: uri,
				Outcome: outcome, Error: errText,
				Arguments: payloads.arguments, Result: payloads.result,
			})
		}
		// sm holds the routing data of the server; state holds its last known state.
		sm, state, ready := g.readyServer(serverID)
		if !ready {
			// text names the server state.
			text := notReadyText(sm, serverID, state)
			report(OutcomeNotReady, text)
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: text}
		}
		// sess holds the live upstream session.
		sess, ok := g.upstream.Session(serverID)
		if !ok {
			// text names the server state.
			text := notReadyText(sm, serverID, state)
			report(OutcomeNotReady, text)
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: text}
		}
		// routeKey maps upstream progress back to this request; release ends
		// the route when the call ends.
		routeKey, release, keyErr := g.progressRoute(ctx, req.Session, serverID, req.Params.GetProgressToken())
		if keyErr != nil {
			report(OutcomeProtocolError, keyErr.Error())
			return nil, keyErr
		}
		defer release()
		// st unwraps the MRTR retry state, if this call is a retry.
		st, err := g.mrtrUnwrap(req.Params.RequestState, clientID, methodReadResource, uri, serverID)
		if err != nil {
			report(OutcomeProtocolError, err.Error())
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
		}
		// upParams carries the upstream call with the gateway-unique progress token.
		upParams := &mcp.ReadResourceParams{
			Meta: g.forwardMeta(req.Params.GetMeta(), req.ClientCapabilities(), g.upstreamEra(serverID)),
			URI:  uri, InputResponses: req.Params.InputResponses, RequestState: st.Rs,
		}
		if routeKey != "" {
			upParams.SetProgressToken(routeKey)
		}
		// step holds the upstream outcome, or a bridged elicitation round.
		step, ferr := g.forward(ctx, forwardCall{
			serverID: serverID, clientID: clientID, method: methodReadResource, name: uri,
			caps: req.ClientCapabilities(), session: req.Session, progressToken: req.Params.GetProgressToken(),
			routeKey: routeKey, timeout: g.callTimeout(ctx, sm),
		}, st, req.Params.InputResponses, func(c context.Context) (any, error) { return sess.ReadResource(c, upParams) })
		if ferr != nil {
			report(OutcomeProtocolError, ferr.Error())
			return nil, ferr
		}
		if step.requests != nil {
			report(OutcomeInputRequired, "")
			return &mcp.ReadResourceResult{InputRequests: step.requests, RequestState: step.state}, nil
		}
		// res holds the upstream result for pass-through.
		res, _ := step.res.(*mcp.ReadResourceResult)
		if step.err != nil {
			payloads.setError(step.err)
			return g.resourceCallError(ctx, ctx, step.err, sm, report)
		}
		// The upstream answered, so health checks may skip it for a while.
		g.upstream.MarkActivity(serverID)
		if res.NeedsInput() {
			// requests and sealed hold the input requests and the upstream state
			// bound to this client, method, and URI.
			requests, sealed, serr := g.mrtrForward(res.InputRequests, mrtrState{
				V: mrtrVersion, Sid: serverID, Cid: clientID, M: methodReadResource,
				N: uri, Rs: res.RequestState, Exp: time.Now().Add(mrtrTTL).Unix(),
			})
			if serr != nil {
				report(OutcomeProtocolError, serr.Error())
				return nil, serr
			}
			report(OutcomeInputRequired, "")
			return &mcp.ReadResourceResult{Contents: res.Contents, InputRequests: requests, RequestState: sealed}, nil
		}
		payloads.setResult(res)
		report(OutcomeOK, "")
		return cloneReadResult(res), nil
	}
}

// callPayloads holds the captured payload parts of one call. Both parts stay
// nil when payload capture is off for the call.
type callPayloads struct {
	// arguments is the raw JSON request arguments.
	arguments json.RawMessage
	// result is the raw JSON result or {"error":{...}} object.
	result json.RawMessage
}

// setResult stores the marshaled upstream result when capture is on, which
// is when arguments is set. A result that cannot be marshaled stays unset.
func (p *callPayloads) setResult(res any) {
	if p.arguments == nil {
		return
	}
	// raw holds the marshaled result; err reports a marshal failure.
	if raw, err := json.Marshal(res); err == nil {
		p.result = raw
	}
}

// setError stores {"error":{"code","message","data"}} when capture is on and
// err is an upstream JSON-RPC error. Other errors leave the result unset.
func (p *callPayloads) setError(err error) {
	if p.arguments == nil {
		return
	}
	// jerr holds the upstream JSON-RPC error.
	var jerr *jsonrpc.Error
	if !errors.As(err, &jerr) {
		return
	}
	// body holds the error object in the JSON-RPC shape; data is omitted when empty.
	body := struct {
		Code    int64           `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data,omitempty"`
	}{Code: jerr.Code, Message: jerr.Message, Data: jerr.Data}
	// raw holds the marshaled wrapper; err reports a marshal failure.
	if raw, merr := json.Marshal(map[string]any{"error": body}); merr == nil {
		p.result = raw
	}
}

// rawArguments returns the arguments of one call as JSON for the call
// record. Omitted arguments become an empty object so that a captured call
// always has non-nil arguments.
func rawArguments(args any) json.RawMessage {
	// raw holds the encoded arguments; err reports a marshal failure.
	raw, err := json.Marshal(args)
	if err != nil || string(raw) == "null" {
		return json.RawMessage("{}")
	}
	return raw
}

// withoutServerInfo returns a copy of one upstream result _meta without the
// upstream server identity, so the downstream client sees only the gateway
// identity that the SDK adds. Other keys pass through; nil stays nil.
func withoutServerInfo(meta mcp.Meta) mcp.Meta {
	if meta == nil {
		return nil
	}
	// out holds the copy that the caller may keep.
	out := maps.Clone(meta)
	delete(out, mcp.MetaKeyServerInfo)
	return out
}

// cloneReadResult copies one upstream resource result. The SDK client caches
// a cacheable result and hands the same pointer to every caller, while the
// downstream server writes into the result it returns, so each downstream
// read needs its own Meta map and contents.
func cloneReadResult(res *mcp.ReadResourceResult) *mcp.ReadResourceResult {
	// out holds the shallow copy with every scalar and unexported field.
	out := *res
	out.Meta = withoutServerInfo(res.Meta)
	if res.Contents != nil {
		out.Contents = make([]*mcp.ResourceContents, len(res.Contents))
		// i holds the content index; c holds one upstream content item.
		for i, c := range res.Contents {
			if c != nil {
				// cp holds the copy of one content item with its own Meta map.
				cp := *c
				cp.Meta = maps.Clone(c.Meta)
				out.Contents[i] = &cp
			}
		}
	}
	return &out
}

// trackInFlight reports one started upstream call to the in-flight hook and
// returns the function that reports its end. Calls without a client ID and
// gateways without a hook report nothing.
func (g *Gateway) trackInFlight(clientID, serverID string) func() {
	if g.onInFlight == nil || clientID == "" {
		return func() {}
	}
	g.onInFlight(clientID, serverID, 1)
	return func() { g.onInFlight(clientID, serverID, -1) }
}

// readyServer returns the routing data and supervisor state of one server
// and whether it is Ready. Unknown servers report not ready with an empty state.
func (g *Gateway) readyServer(serverID string) (serverMeta, upstream.State, bool) {
	g.mu.RLock()
	// sm holds the routing data of the server.
	sm, ok := g.meta[serverID]
	g.mu.RUnlock()
	if !ok {
		return serverMeta{}, "", false
	}
	// st holds the supervisor status of the server.
	st, ok := g.upstream.Status(serverID)
	if !ok || st.State != upstream.StateReady {
		// state holds the last known supervisor state, empty when unknown.
		state := upstream.State("")
		if ok {
			state = st.State
		}
		return sm, state, false
	}
	return sm, st.State, true
}

// upstreamEra reports whether one upstream server speaks the modern era.
func (g *Gateway) upstreamEra(serverID string) bool {
	// st holds the supervisor status of the server.
	st, ok := g.upstream.Status(serverID)
	return ok && st.Era == upstream.EraModern
}

// notReadyText names the server state for the model to read. An empty state
// reports missing.
func notReadyText(sm serverMeta, serverID string, state upstream.State) string {
	// name holds the display name, falling back to the slug or server ID.
	name := sm.displayName
	if name == "" {
		name = sm.slug
	}
	if name == "" {
		name = serverID
	}
	// text holds the supervisor state, defaulting to missing when unknown.
	text := string(state)
	if text == "" {
		text = "missing"
	}
	return "Server \"" + name + "\" is " + text + "."
}

// toolCallError maps one upstream tool failure to a downstream result: a
// fired call timeout becomes an isError tool result, a dead downstream
// context propagates, and a JSON-RPC error passes through with its code and
// data and a slug-prefixed message. It never wraps with fmt.Errorf, which
// would hide the code.
func (g *Gateway) toolCallError(callCtx, ctx context.Context, err error, sm serverMeta, report func(string, string)) (*mcp.CallToolResult, error) {
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		// text names the timed-out server for the model to read.
		text := "Server \"" + sm.displayName + "\" timed out."
		report(OutcomeTimeout, text)
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: text}},
			IsError: true,
		}, nil
	}
	if ctx.Err() != nil {
		report(OutcomeCancelled, err.Error())
		return nil, err
	}
	// jerr holds the upstream JSON-RPC error for pass-through.
	var jerr *jsonrpc.Error
	if errors.As(err, &jerr) {
		// prefixed carries the same code and data with a slug-prefixed message.
		prefixed := prefixError(jerr, sm.slug)
		report(OutcomeProtocolError, prefixed.Message)
		return nil, prefixed
	}
	report(OutcomeProtocolError, err.Error())
	return nil, err
}

// promptCallError maps one upstream prompt failure like toolCallError, but a
// fired timeout is a JSON-RPC error because prompts have no isError result.
func (g *Gateway) promptCallError(callCtx, ctx context.Context, err error, sm serverMeta, report func(string, string)) (*mcp.GetPromptResult, error) {
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		// text names the timed-out server.
		text := "Server \"" + sm.displayName + "\" timed out."
		report(OutcomeTimeout, text)
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: text}
	}
	if ctx.Err() != nil {
		report(OutcomeCancelled, err.Error())
		return nil, err
	}
	// jerr holds the upstream JSON-RPC error for pass-through.
	var jerr *jsonrpc.Error
	if errors.As(err, &jerr) {
		// prefixed carries the same code and data with a slug-prefixed message.
		prefixed := prefixError(jerr, sm.slug)
		report(OutcomeProtocolError, prefixed.Message)
		return nil, prefixed
	}
	report(OutcomeProtocolError, err.Error())
	return nil, err
}

// resourceCallError maps one upstream resource failure like promptCallError.
func (g *Gateway) resourceCallError(callCtx, ctx context.Context, err error, sm serverMeta, report func(string, string)) (*mcp.ReadResourceResult, error) {
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		// text names the timed-out server.
		text := "Server \"" + sm.displayName + "\" timed out."
		report(OutcomeTimeout, text)
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: text}
	}
	if ctx.Err() != nil {
		report(OutcomeCancelled, err.Error())
		return nil, err
	}
	// jerr holds the upstream JSON-RPC error for pass-through.
	var jerr *jsonrpc.Error
	if errors.As(err, &jerr) {
		// prefixed carries the same code and data with a slug-prefixed message.
		prefixed := prefixError(jerr, sm.slug)
		report(OutcomeProtocolError, prefixed.Message)
		return nil, prefixed
	}
	report(OutcomeProtocolError, err.Error())
	return nil, err
}

// prefixError adds the server slug to one upstream JSON-RPC error message,
// keeping its code and data.
func prefixError(err *jsonrpc.Error, slug string) *jsonrpc.Error {
	// prefix holds the slug prefix, empty when the slug is unknown.
	prefix := ""
	if slug != "" {
		prefix = slug + ": "
	}
	return &jsonrpc.Error{Code: err.Code, Message: prefix + err.Message, Data: err.Data}
}

// toolText renders the text of one isError tool result for the call record.
func toolText(res *mcp.CallToolResult) string {
	// out accumulates the text parts of the result.
	out := ""
	// c holds one content item for text extraction.
	for _, c := range res.Content {
		// t holds one text item.
		if t, ok := c.(*mcp.TextContent); ok {
			out += t.Text
		}
	}
	return out
}

// forwardMeta builds the upstream request _meta: the trace keys pass through
// unchanged (while tracing is on, the upstream client span replaces them
// with its own context in the same trace), and modern upstreams get the downstream client capabilities so
// they send only input requests the client can answer.
func (g *Gateway) forwardMeta(downMeta map[string]any, caps *mcp.ClientCapabilities, modern bool) mcp.Meta {
	// meta holds the upstream request metadata.
	meta := mcp.Meta{}
	// k holds one trace key for pass-through.
	for _, k := range []string{"traceparent", "tracestate", "baggage"} {
		// v holds the trace value; ok reports a present key.
		if v, ok := downMeta[k]; ok {
			meta[k] = v
		}
	}
	if modern {
		// wire holds the capabilities with roots only when the client declared them.
		wire := &wireClientCapabilities{}
		if caps != nil {
			wire.ClientCapabilities = *caps
			wire.Roots = caps.RootsV2
		}
		meta[mcp.MetaKeyClientCapabilities] = wire
	}
	return meta
}

// wireClientCapabilities is the wire form of the client capabilities. The
// SDK Roots field is a struct that encoding/json never omits, so the outer
// pointer field shadows it and drops roots unless the client declared them.
type wireClientCapabilities struct {
	mcp.ClientCapabilities
	// Roots is present only when the client supports roots.
	Roots *mcp.RootCapabilities `json:"roots,omitempty"`
}

// progressRoute registers the downstream progress token of one call, if any,
// and returns the gateway-unique upstream token with the function that ends
// the route. Without a token it returns an empty key and a no-op function.
func (g *Gateway) progressRoute(ctx context.Context, sess *mcp.ServerSession, serverID string, token any) (string, func(), error) {
	if token == nil {
		return "", func() {}, nil
	}
	// key holds the gateway-unique upstream token for this call.
	key, err := g.progressAdd(ctx, sess, serverID, token)
	if err != nil {
		return "", nil, err
	}
	return key, func() { g.progressRemove(key) }, nil
}

// progressAdd registers one downstream request under a gateway-unique token
// and returns that token for the upstream call. The token carries 128
// random bits so a client cannot guess another call's token.
func (g *Gateway) progressAdd(ctx context.Context, sess *mcp.ServerSession, serverID string, token any) (string, error) {
	// raw holds 128 random bits for the gateway-unique token.
	raw := make([]byte, 16)
	// readErr reports the random read failure.
	if _, readErr := rand.Read(raw); readErr != nil {
		return "", readErr
	}
	// key holds the gateway-unique upstream progress token.
	key := "sb-" + hex.EncodeToString(raw)
	g.progressMu.Lock()
	g.progress[key] = progressRoute{ctx: ctx, session: sess, serverID: serverID, token: token}
	g.progressMu.Unlock()
	return key, nil
}

// progressRemove forgets one gateway-unique progress token at call end.
func (g *Gateway) progressRemove(key string) {
	g.progressMu.Lock()
	delete(g.progress, key)
	g.progressMu.Unlock()
}

// OnUpstreamProgress relays one upstream progress notification to the
// downstream request that owns the gateway-unique token. Unknown tokens are
// ignored: their call already ended. Notifications from another server than
// the route owner are ignored: tokens never cross servers. The upstream
// manager calls it through WithProgressHandler.
func (g *Gateway) OnUpstreamProgress(ctx context.Context, serverID string, req *mcp.ProgressNotificationClientRequest) {
	// key holds the gateway-unique token echoed by the upstream.
	key, ok := req.Params.ProgressToken.(string)
	if !ok {
		return
	}
	g.progressMu.Lock()
	// route holds the downstream request behind the token.
	route, ok := g.progress[key]
	g.progressMu.Unlock()
	if !ok || route.session == nil || route.serverID != serverID {
		return
	}
	// The relay uses the downstream handler context: the upstream client
	// context cannot route to the downstream request stream.
	_ = route.session.NotifyProgress(route.ctx, &mcp.ProgressNotificationParams{
		ProgressToken: route.token, Progress: req.Params.Progress,
		Total: req.Params.Total, Message: req.Params.Message,
	})
}

// emit adds one call event to the request span in ctx and sends it to the
// sink, if any.
func (g *Gateway) emit(ctx context.Context, ev CallEvent) {
	g.annotateSpan(trace.SpanFromContext(ctx), ev)
	if g.onCall != nil {
		g.onCall(ev)
	}
}
