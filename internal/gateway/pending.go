// Pending-call registry: bridges an elicitation/create request of a legacy
// upstream to an MRTR round of the downstream request that waits on the
// upstream call (TDS section 5.2.5). A legacy upstream asks for input in
// the middle of a call, so the gateway runs such a call in a goroutine,
// returns the elicitation to the downstream client as input requests, and
// resumes the waiting call when the client retries with the answer.
package gateway

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/oklog/ulid/v2"
)

// Pending-call constants.
const (
	// pendingTTL bounds the wait for the downstream retry that answers one
	// bridged elicitation. It matches the MRTR state expiry.
	pendingTTL = mrtrTTL
	// bridgedInputKey is the input request key of a bridged elicitation.
	bridgedInputKey = "e1"
)

// errInvalidResponses rejects a retry whose answer to a bridged elicitation
// is missing or is not an elicitation result.
var errInvalidResponses = errors.New("Invalid inputResponses.")

// elicitAsk is one upstream elicitation handed to the downstream request
// that waits on a pending call.
type elicitAsk struct {
	// params is the upstream elicitation request.
	params *mcp.ElicitParams
	// answer receives the downstream answer; it has room for one value, so
	// the sender never blocks.
	answer chan *mcp.ElicitResult
}

// callOutcome is the end of one upstream call of a pending call.
type callOutcome struct {
	// res is the typed upstream result, possibly a typed nil pointer.
	res any
	// err is the upstream call error, or nil.
	err error
}

// pendingCall is one upstream call to a legacy server that runs apart from
// the downstream request, so that it survives the MRTR rounds of a bridged
// elicitation.
type pendingCall struct {
	// id is the registry key, renewed under the registry mutex for each
	// detached round and sealed into requestState as P.
	id string
	// serverID is the upstream server of the call.
	serverID string
	// clientID is the downstream client that may resume the call.
	clientID string
	// overridden keeps detached calls alive across unrelated Automatic transitions.
	overridden bool
	// method is the downstream method: tools/call, prompts/get, or resources/read.
	method string
	// name is the exposed tool or prompt name, or the resource URI.
	name string
	// routeKey is the gateway-unique upstream progress token of the call,
	// empty when the first request had no progress token.
	routeKey string
	// elicit carries an upstream elicitation to the attached handler.
	elicit chan *elicitAsk
	// done receives the call outcome once; it has room for one value, so the
	// call goroutine never blocks.
	done chan callOutcome
	// ended is closed when the call leaves the registry.
	ended chan struct{}
	// cancel ends the upstream call.
	cancel context.CancelFunc
	// ask is the elicitation that waits for a downstream answer, nil while
	// the call waits on the upstream. The registry mutex guards it.
	ask *elicitAsk
	// handed is the elicitation of the round that the downstream client
	// holds while the call is detached; its retry answers only that one. The
	// registry mutex guards it.
	handed *elicitAsk
	// attached reports that a downstream handler waits on the call. The
	// registry mutex guards it.
	attached bool
	// stopExpiry stops the expiry timer of a detached call, nil while the
	// call is attached. The registry mutex guards it.
	stopExpiry func() bool
}

// pendingRegistry holds the pending calls and the count of the other
// in-flight calls to legacy servers. Its zero value is ready to use.
type pendingRegistry struct {
	// mu guards calls, direct, and the guarded fields of each call.
	mu sync.Mutex
	// calls maps pending call IDs to calls.
	calls map[string]*pendingCall
	// direct counts per server the in-flight legacy calls that run without
	// the registry; such a call can also cause an upstream elicitation.
	direct map[string]int
	// afterFunc starts the expiry timer of a detached call and returns its
	// stop function; nil selects time.AfterFunc. Tests replace it.
	afterFunc func(d time.Duration, f func()) func() bool
}

// forwardCall describes one upstream call of a tool, prompt, or resource
// handler.
type forwardCall struct {
	// serverID is the upstream server.
	serverID string
	// clientID is the downstream client.
	clientID string
	// method is the downstream method.
	method string
	// name is the exposed tool or prompt name, or the resource URI.
	name string
	// caps are the downstream client capabilities of the request.
	caps *mcp.ClientCapabilities
	// session is the downstream server session for progress relays.
	session *mcp.ServerSession
	// progressToken is the downstream progress token, or nil.
	progressToken any
	// routeKey is the upstream progress token of this request, or empty.
	routeKey string
	// timeout is the server call timeout.
	timeout time.Duration
}

// forwardStep is the result of one forwarded upstream call: the upstream
// result and error, or the input requests and sealed state of a bridged
// elicitation round.
type forwardStep struct {
	// res is the typed upstream result, possibly a typed nil pointer.
	res any
	// err is the upstream call error.
	err error
	// requests holds the bridged elicitation; non-nil only for an input round.
	requests mcp.InputRequestMap
	// state is the sealed requestState of the input round.
	state string
}

// forward runs one upstream call. A retry that carries a pending call ID
// resumes that call with the downstream answer. A first call to a legacy
// server from a client that declared elicitation runs as a pending call, so
// an upstream elicitation can become an MRTR round. Every other call runs
// directly under the server call timeout. The returned error is a protocol
// error of the gateway, not an upstream error.
func (g *Gateway) forward(ctx context.Context, fc forwardCall, st mrtrState, responses mcp.InputResponseMap, call func(context.Context) (any, error)) (forwardStep, error) {
	if st.P != "" {
		// p holds the resumed call, attached to this request.
		p, err := g.pending.resume(st.P, fc, responses)
		if err != nil {
			return forwardStep{}, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
		}
		// The upstream keeps the progress token of the first request, so
		// its route now points at this request until the handler returns.
		if p.routeKey != "" && fc.progressToken != nil {
			g.progressMu.Lock()
			g.progress[p.routeKey] = progressRoute{ctx: ctx, session: fc.session, serverID: fc.serverID, token: fc.progressToken}
			g.progressMu.Unlock()
			defer g.progressRemove(p.routeKey)
		}
		return g.awaitPending(ctx, p, fc)
	}
	// modern reports an MRTR upstream, which never sends elicitation/create.
	modern := g.upstreamEra(fc.serverID)
	if modern || fc.caps == nil || fc.caps.Elicitation == nil {
		if !modern {
			defer g.pending.trackDirect(fc.serverID)()
		}
		// callCtx bounds the upstream call by the server timeout; its
		// cancellation also ends the upstream call with the downstream one.
		callCtx, cancel := context.WithTimeout(ctx, fc.timeout)
		defer cancel()
		// res and err hold the upstream outcome.
		res, err := call(callCtx)
		return forwardStep{res: res, err: err}, nil
	}
	return g.awaitPending(ctx, g.pending.start(ctx, fc, call), fc)
}

// awaitPending waits on one attached pending call until the upstream call
// ends, the upstream asks for input, or the downstream request ends. A
// downstream end cancels the upstream call. An upstream elicitation detaches
// the call, which then waits for the downstream retry up to pendingTTL.
func (g *Gateway) awaitPending(ctx context.Context, p *pendingCall, fc forwardCall) (forwardStep, error) {
	select {
	case out := <-p.done:
		return forwardStep{res: out.res, err: out.err}, nil
	case ask := <-p.elicit:
		// A request that ended at the same moment cannot retry.
		if ctx.Err() != nil {
			p.cancel()
			break
		}
		// id is empty if the upstream finished before we could detach.
		id := g.pending.detach(p, ask)
		if id == "" {
			break
		}
		// sealed binds this round to the client, method, and name.
		sealed, err := g.mrtrSeal(mrtrState{
			V: mrtrVersion, Sid: fc.serverID, Cid: fc.clientID, M: fc.method,
			N: fc.name, P: id, Exp: time.Now().Add(mrtrTTL).Unix(),
		})
		if err != nil {
			g.pending.end(p)
			return forwardStep{}, err
		}
		return forwardStep{requests: mcp.InputRequestMap{bridgedInputKey: ask.params}, state: sealed}, nil
	case <-ctx.Done():
		p.cancel()
	}
	// out is the upstream outcome after cancellation or concurrent completion.
	out := <-p.done
	return forwardStep{res: out.res, err: out.err}, nil
}

// BridgeElicitation answers one elicitation/create request of a legacy
// upstream server. When exactly one in-flight call to the server can cause
// it and that call is a pending call, the elicitation goes to its downstream
// client as an MRTR round, and the downstream answer comes back. Otherwise
// the gateway cannot know which call asked, so it declines. A pending call
// that ends or expires before the answer arrives answers cancel. The
// upstream manager calls it through WithElicitationBridge.
func (g *Gateway) BridgeElicitation(ctx context.Context, serverID string, params *mcp.ElicitParams) (*mcp.ElicitResult, error) {
	// p holds the matched call; ask carries the elicitation; n counts the candidate calls.
	p, ask, n := g.pending.claim(serverID, params)
	if p == nil {
		slog.Warn("elicitation could not be matched to one call", "server", serverID, "pending", n)
		return &mcp.ElicitResult{Action: "decline"}, nil
	}
	select {
	case p.elicit <- ask:
	case <-p.ended:
		return &mcp.ElicitResult{Action: "cancel"}, nil
	case <-ctx.Done():
		g.pending.unclaim(p, ask)
		return nil, ctx.Err()
	}
	select {
	case answer := <-ask.answer:
		return answer, nil
	case <-p.ended:
		// An answer that arrived just before the end still wins.
		select {
		case answer := <-ask.answer:
			return answer, nil
		default:
			return &mcp.ElicitResult{Action: "cancel"}, nil
		}
	case <-ctx.Done():
		// The upstream withdrew the elicitation; the call can take its next one.
		g.pending.unclaim(p, ask)
		return nil, ctx.Err()
	}
}

// TrackDirectCall counts one upstream call that runs outside the gateway
// handlers, such as an admin console call, until the returned function runs.
// An elicitation of the server during the call is then ambiguous and gets
// declined, so it never reaches the downstream client of another call.
func (g *Gateway) TrackDirectCall(serverID string) func() {
	return g.pending.trackDirect(serverID)
}

// exposureOverrideKey marks calls started with a fixed URL presentation.
type exposureOverrideKey struct{}

// start registers one attached pending call and runs the upstream call in a
// goroutine. The call context drops the downstream cancellation, so the
// call survives the end of a request that returned an elicitation, and
// keeps the server call timeout.
func (r *pendingRegistry) start(ctx context.Context, fc forwardCall, call func(context.Context) (any, error)) *pendingCall {
	// upCtx bounds the upstream call; only the pending call ends it early.
	upCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fc.timeout)
	// p holds the new call, attached to the starting request.
	p := &pendingCall{
		id: ulid.Make().String(), serverID: fc.serverID, clientID: fc.clientID,
		overridden: ctx.Value(exposureOverrideKey{}) == true,
		method:     fc.method, name: fc.name, routeKey: fc.routeKey,
		elicit: make(chan *elicitAsk), done: make(chan callOutcome, 1),
		ended: make(chan struct{}), cancel: cancel, attached: true,
	}
	r.mu.Lock()
	if r.calls == nil {
		r.calls = map[string]*pendingCall{}
	}
	r.calls[p.id] = p
	r.mu.Unlock()
	go func() {
		// res and err hold the upstream outcome.
		res, err := call(upCtx)
		// End registration even without a handler. An attached handler
		// still receives the outcome through the buffered channel.
		r.end(p)
		p.done <- callOutcome{res: res, err: err}
	}()
	return p
}

// resume attaches the downstream retry of one detached pending call and
// hands its answer to the waiting elicitation, but only when that is still
// the elicitation of the round. An answer to a round that the upstream
// withdrew is dropped, so it never answers a later elicitation; the handler
// then returns that later elicitation as the next round. The call must exist, belong
// to the same client, server, method, and name, and wait for an answer.
func (r *pendingRegistry) resume(id string, fc forwardCall, responses mcp.InputResponseMap) (*pendingCall, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// p holds the call named by the retry state.
	p := r.calls[id]
	if p == nil || p.attached || p.clientID != fc.clientID || p.serverID != fc.serverID ||
		p.method != fc.method || p.name != fc.name {
		return nil, errors.New("Invalid requestState.")
	}
	// answer holds the downstream answer to the bridged elicitation.
	answer, ok := responses[bridgedInputKey].(*mcp.ElicitResult)
	if !ok || answer == nil {
		return nil, errInvalidResponses
	}
	p.attached = true
	if p.stopExpiry != nil {
		p.stopExpiry()
		p.stopExpiry = nil
	}
	if p.ask != nil && p.ask == p.handed {
		p.ask.answer <- answer
		p.ask = nil
	}
	p.handed = nil
	return p, nil
}

// detach gives this round a fresh retry ID and starts its expiry timer.
// It returns an empty ID if the call has already ended.
func (r *pendingRegistry) detach(p *pendingCall, ask *elicitAsk) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls[p.id] != p {
		return ""
	}
	// id names only this question, so a repeated retry cannot answer the next one.
	id := ulid.Make().String()
	delete(r.calls, p.id)
	p.id = id
	r.calls[id] = p
	p.attached = false
	p.handed = ask
	// after starts the expiry timer.
	after := r.afterFunc
	if after == nil {
		after = func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
	}
	p.stopExpiry = after(pendingTTL, func() { r.expire(id) })
	return id
}

// expire ends a call only if it still waits for this round's retry.
func (r *pendingRegistry) expire(id string) {
	r.mu.Lock()
	// p is nil if a later round replaced this ID or the call ended.
	p := r.calls[id]
	if p == nil || p.attached {
		r.mu.Unlock()
		return
	}
	r.removeLocked(p)
	r.mu.Unlock()
	p.cancel()
}

// end removes one call from the registry, if it is still there, and
// cancels its upstream call.
func (r *pendingRegistry) end(p *pendingCall) {
	r.mu.Lock()
	if r.calls[p.id] == p {
		r.removeLocked(p)
	}
	r.mu.Unlock()
	p.cancel()
}

// endWhere ends every call that match accepts. Close and DisconnectClient
// use it, because a detached call has no handler context to cancel.
func (r *pendingRegistry) endWhere(match func(*pendingCall) bool) {
	r.mu.Lock()
	// ended holds the removed calls for cancellation after the unlock.
	var ended []*pendingCall
	// p holds one call for the match test.
	for _, p := range r.calls {
		if match(p) {
			r.removeLocked(p)
			ended = append(ended, p)
		}
	}
	r.mu.Unlock()
	// p holds one removed call to cancel.
	for _, p := range ended {
		p.cancel()
	}
}

// removeLocked deletes one registered call, stops its expiry timer, and
// closes ended. The caller holds mu and has checked that p is registered.
func (r *pendingRegistry) removeLocked(p *pendingCall) {
	delete(r.calls, p.id)
	if p.stopExpiry != nil {
		p.stopExpiry()
		p.stopExpiry = nil
	}
	close(p.ended)
}

// claim finds the one call of a server that can have caused an upstream
// elicitation and marks it as asked. It counts the pending calls that wait
// on the upstream and the direct legacy calls; any count other than one, or
// one direct call, returns a nil call with the count.
func (r *pendingRegistry) claim(serverID string, params *mcp.ElicitParams) (*pendingCall, *elicitAsk, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// n counts the candidate calls; match holds the last pending candidate.
	n, match := r.direct[serverID], (*pendingCall)(nil)
	// p holds one pending call for the server check.
	for _, p := range r.calls {
		if p.serverID == serverID && p.ask == nil {
			n++
			match = p
		}
	}
	if n != 1 || match == nil {
		return nil, nil, n
	}
	// ask carries the elicitation to the handler and its answer back.
	ask := &elicitAsk{params: params, answer: make(chan *mcp.ElicitResult, 1)}
	match.ask = ask
	return match, ask, n
}

// unclaim clears an ask that the upstream withdrew, before or after a
// handler took it, so the call can take the next elicitation of the upstream.
func (r *pendingRegistry) unclaim(p *pendingCall, ask *elicitAsk) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p.ask == ask {
		p.ask = nil
	}
}

// trackDirect counts one direct legacy call of a server and returns the
// function that ends the count.
func (r *pendingRegistry) trackDirect(serverID string) func() {
	r.mu.Lock()
	if r.direct == nil {
		r.direct = map[string]int{}
	}
	r.direct[serverID]++
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		if r.direct[serverID]--; r.direct[serverID] <= 0 {
			delete(r.direct, serverID)
		}
		r.mu.Unlock()
	}
}
