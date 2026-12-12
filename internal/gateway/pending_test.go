// Contract: a legacy upstream elicitation/create reaches the downstream
// client of the one call that caused it as an MRTR round and the answer goes
// back to the upstream (A9 with a legacy upstream); an ambiguous elicitation
// is declined; an elicitation that the upstream withdraws frees its call
// for the next one, and the retry answer of the withdrawn round never
// answers the next one; each retry and timer applies to just one round;
// a detached call ends with its upstream or after 10 min without a retry; a retry
// for an ended pending call or with a wrong answer type is -32602; a
// downstream cancel ends the upstream call; completion/complete routes
// prompt and template references to their upstream.
// Defect: a lost or misrouted elicitation answer, an elicitation delivered
// to another client's call, a withdrawn elicitation that blocks the next one, an answer that
// reaches another elicitation than the one its round showed, a pending call that never ends, a replayed state
// that resumes a finished call or answers a later question, or a completion sent to the wrong server or
// name.
// No stronger test covers it: TestGateway_MRTR uses modern upstreams only,
// which never send elicitation/create. The legacy echo asks only once and
// waits for an answer. No other test calls completions.
package gateway

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
)

// newLegacyEnv builds one gateway over one legacy-only echo upstream.
func newLegacyEnv(t *testing.T) *testEnv {
	t.Helper()
	// st holds the temp store for servers, profiles, and clients.
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("store.Open() = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return newTestEnvEra(t, context.Background(), st, 1, "legacy")
}

// countingElicit answers every elicitation with name and counts the calls.
func countingElicit(name string, n *atomic.Int32) *mcp.ClientOptions {
	return &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			n.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"name": name}}, nil
		},
	}
}

// TestGateway_LegacyUpstreamElicitation checks A9 against a legacy upstream:
// a modern and a legacy-session downstream client complete ask_name through
// the bridge, and a client without elicitation gets a decline upstream.
func TestGateway_LegacyUpstreamElicitation(t *testing.T) {
	// env holds one legacy echo upstream behind the default profile.
	env := newLegacyEnv(t)
	env.addClient(t, "c1", "default", "token-bridge")
	// asked counts the downstream elicitations.
	var asked atomic.Int32
	// modern answers through automatic MRTR retries.
	modern := dialModern(t, env.url, "token-bridge", countingElicit("Ada", &asked))
	if got := textOf(t, callText(t, modern, "aaa__ask_name", map[string]any{})); got != "Hello Ada" {
		t.Fatalf("modern ask_name = %q, want Hello Ada", got)
	}
	// legacy answers elicitation/create sent by the SDK server middleware.
	legacy := dialLegacy(t, env.url, "token-bridge", countingElicit("Bob", &asked))
	if got := textOf(t, callText(t, legacy, "aaa__ask_name", map[string]any{})); got != "Hello Bob" {
		t.Fatalf("legacy ask_name = %q, want Hello Bob", got)
	}
	if got := asked.Load(); got != 2 {
		t.Fatalf("downstream elicitations = %d, want 2", got)
	}
	// plain declares no elicitation, so the bridge declines and the upstream greets nobody.
	plain := dialModern(t, env.url, "token-bridge", nil)
	if got := textOf(t, callText(t, plain, "aaa__ask_name", map[string]any{})); got != "Hello " {
		t.Fatalf("plain ask_name = %q, want Hello with an empty name", got)
	}
}

// TestGateway_BridgeAmbiguous checks that an upstream elicitation during a
// second in-flight call to the same legacy server is declined, whether the
// other call can take elicitation (pending) or not (direct).
func TestGateway_BridgeAmbiguous(t *testing.T) {
	// env holds one legacy echo upstream behind the default profile.
	env := newLegacyEnv(t)
	env.addClient(t, "c1", "default", "token-ambiguous")
	// asker answers elicitations and counts them.
	var asked atomic.Int32
	asker := dialModern(t, env.url, "token-ambiguous", countingElicit("Ada", &asked))
	// other holds the client options of the concurrent call: eliciting or plain.
	for name, other := range map[string]*mcp.ClientOptions{
		"pending": elicitingOptions("Zed"),
		"direct":  {},
	} {
		t.Run(name, func(t *testing.T) {
			// cancel ends the long call that keeps the server busy.
			cancel, inFlight := startProgressCall(t, env, "token-ambiguous", other, false)
			// before holds the elicitation count before the ambiguous call.
			before := asked.Load()
			if got := textOf(t, callText(t, asker, "aaa__ask_name", map[string]any{})); got != "Hello " {
				t.Fatalf("ambiguous ask_name = %q, want Hello with an empty name", got)
			}
			if got := asked.Load(); got != before {
				t.Fatalf("downstream elicitations = %d, want %d", got, before)
			}
			cancel()
			requireCallCancelled(t, inFlight)
		})
	}
}

// fakeExpiry records the expiry timers of detached pending calls so a test
// fires them instead of waiting 10 min.
type fakeExpiry struct {
	// fired receives the expiry function and duration of each detach.
	fired chan expiryTimer
}

// expiryTimer is one recorded expiry timer.
type expiryTimer struct {
	// d is the requested duration.
	d time.Duration
	// f is the expiry function.
	f func()
}

// after records one timer; the returned stop function reports true.
func (e *fakeExpiry) after(d time.Duration, f func()) func() bool {
	e.fired <- expiryTimer{d: d, f: f}
	return func() bool { return true }
}

// TestGateway_PendingRetry checks the retry rules of a bridged elicitation
// with manual MRTR: the answer completes the call, a replay of a finished
// call's state is -32602, a wrong answer type is -32602 without consuming
// the round, and an expired call answers cancel and rejects its retry.
func TestGateway_PendingRetry(t *testing.T) {
	// env holds one legacy echo upstream behind the default profile.
	env := newLegacyEnv(t)
	env.addClient(t, "c1", "default", "token-retry")
	// timers records the expiry timers of detached calls.
	timers := &fakeExpiry{fired: make(chan expiryTimer, 8)}
	env.gw.pending.afterFunc = timers.after
	// opts disables automatic MRTR so the test sends each retry.
	opts := elicitingOptions("unused")
	opts.MultiRoundTrip = &mcp.MultiRoundTripOptions{Disabled: true}
	manual := dialModern(t, env.url, "token-retry", opts)
	// ask starts one ask_name call and returns its sealed state.
	ask := func() string {
		t.Helper()
		// first holds the input-required result of the bridged elicitation.
		first, err := manual.CallTool(context.Background(), &mcp.CallToolParams{Name: "aaa__ask_name"})
		if err != nil {
			t.Fatalf("first ask_name = %v", err)
		}
		// params holds the bridged elicitation request.
		params, ok := first.InputRequests["e1"].(*mcp.ElicitParams)
		if !first.NeedsInput() || first.RequestState == "" || !ok || params.Message != "What is your name?" {
			t.Fatalf("first ask_name = %+v, want the upstream elicitation under e1 with a state", first)
		}
		return first.RequestState
	}
	// retry sends one answer with a state.
	retry := func(state string, answer mcp.InputResponse) (*mcp.CallToolResult, error) {
		return manual.CallTool(context.Background(), &mcp.CallToolParams{
			Name: "aaa__ask_name", RequestState: state, InputResponses: mcp.InputResponseMap{"e1": answer},
		})
	}
	// eve is the accepted answer.
	eve := &mcp.ElicitResult{Action: "accept", Content: map[string]any{"name": "Eve"}}

	// The answer completes the call; a wrong answer type before it is rejected
	// and does not consume the round.
	state := ask()
	if timer := <-timers.fired; timer.d != 10*time.Minute {
		t.Fatalf("expiry = %v, want 10m", timer.d)
	}
	_, err := retry(state, &mcp.ListRootsResult{Roots: []*mcp.Root{{URI: "file:///x"}}})
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("wrong answer type code = %d, want -32602", code)
	}
	good, err := retry(state, eve)
	if err != nil {
		t.Fatalf("retry = %v", err)
	}
	if got := textOf(t, good); got != "Hello Eve" {
		t.Fatalf("retry = %q, want Hello Eve", got)
	}
	// A replay of the finished call's state names no pending call.
	_, err = retry(state, eve)
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("replay code = %d, want -32602", code)
	}

	// An expired call answers cancel upstream and rejects its retry.
	state = ask()
	// timer holds the expiry of the second call.
	timer := <-timers.fired
	timer.f()
	_, err = retry(state, eve)
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("expired retry code = %d, want -32602", code)
	}
}

// TestGateway_PendingRounds checks that neither a duplicate answer nor a late
// timer from round A can consume round B of the same call.
func TestGateway_PendingRounds(t *testing.T) {
	// timers lets A's callback run after B detaches.
	timers := &fakeExpiry{fired: make(chan expiryTimer, 2)}
	// g uses a fixed zero key for sealing and verifying retry states.
	g := &Gateway{store: &store.Store{}}
	g.pending.afterFunc = timers.after
	// fc binds both questions to one call.
	fc := forwardCall{serverID: "s1", clientID: "c1", method: methodCallTool, name: "srv__ask", timeout: time.Minute}
	// p asks twice and returns the answers in order to the attached handler.
	p := g.pending.start(t.Context(), fc, func(ctx context.Context) (any, error) {
		// answers records which reply each upstream question received.
		var answers []string
		for _, message := range []string{"A", "B"} {
			// reply holds the answer delivered by the bridge.
			reply, err := g.BridgeElicitation(ctx, "s1", &mcp.ElicitParams{Message: message})
			if err != nil {
				return nil, err
			}
			answers = append(answers, reply.Action)
		}
		return answers, nil
	})
	defer g.pending.end(p)
	// retry answers one sealed round through the forwarding path.
	retry := func(step forwardStep, message, action string) (forwardStep, error) {
		t.Helper()
		// ask identifies the question shown to the client.
		ask, ok := step.requests["e1"].(*mcp.ElicitParams)
		if !ok || ask.Message != message || step.state == "" {
			t.Fatalf("round = %+v, want question %s with state", step, message)
		}
		// state carries the verified lookup ID from the client.
		state, err := g.mrtrUnwrap(step.state, "c1", methodCallTool, "srv__ask", "s1")
		if err != nil {
			t.Fatal(err)
		}
		return g.forward(t.Context(), fc, state, mcp.InputResponseMap{"e1": &mcp.ElicitResult{Action: action}}, nil)
	}
	// first and second hold the questions returned to the downstream client.
	first, err := g.awaitPending(t.Context(), p, fc)
	if err != nil {
		t.Fatal(err)
	}
	second, err := retry(first, "A", "accept")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := retry(first, "A", "accept"); callCode(t, err) != -32602 {
		t.Fatalf("replay = %v, want -32602", err)
	}
	(<-timers.fired).f()
	// final must contain B's own answer, not the replay of A.
	final, err := retry(second, "B", "decline")
	if err != nil || final.err != nil || !reflect.DeepEqual(final.res, []string{"accept", "decline"}) {
		t.Fatalf("final = %+v, %v, want accept then decline", final, err)
	}
}

// TestGateway_PendingUpstreamTimeout checks that the server timeout ends a
// detached call, cancels the bridge and prevents a retry taking the outcome.
func TestGateway_PendingUpstreamTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// g needs only the registry for this detached call.
		g := &Gateway{}
		// fc gives the upstream a shorter deadline than the retry limit.
		fc := forwardCall{serverID: "s1", clientID: "c1", method: methodCallTool, name: "srv__ask", timeout: time.Minute}
		// timedOut signals the upstream deadline on the virtual clock.
		timedOut := make(chan struct{})
		// p ends while its elicitation is still waiting for an answer.
		p := g.pending.start(t.Context(), fc, func(ctx context.Context) (any, error) {
			<-ctx.Done()
			close(timedOut)
			return nil, ctx.Err()
		})
		defer g.pending.end(p)
		// answer receives the upstream bridge result, independent of the call deadline.
		answer := make(chan *mcp.ElicitResult, 1)
		go func() {
			// res is the answer to the outstanding elicitation.
			res, err := g.BridgeElicitation(t.Context(), "s1", &mcp.ElicitParams{Message: "A"})
			if err != nil {
				t.Error(err)
			}
			answer <- res
		}()
		g.pending.detach(p, <-p.elicit)
		<-timedOut
		synctest.Wait()
		// err must reject a late retry instead of returning the buffered timeout.
		_, err := g.forward(t.Context(), fc, mrtrState{P: p.id}, mcp.InputResponseMap{"e1": &mcp.ElicitResult{Action: "accept"}}, nil)
		if callCode(t, err) != -32602 {
			t.Fatalf("late retry = %v, want -32602", err)
		}
		if got := <-answer; got == nil || got.Action != "cancel" {
			t.Fatalf("bridge = %+v, want cancel", got)
		}
	})
}

// TestGateway_PendingCancel checks that a downstream cancel of a pending
// call that has not asked for input ends the upstream call at once.
func TestGateway_PendingCancel(t *testing.T) {
	// env holds one legacy echo upstream behind the default profile.
	env := newLegacyEnv(t)
	env.addClient(t, "c1", "default", "token-cancel")
	// The legacy client declares elicitation, so its call runs as a pending call.
	cancel, inFlight := startProgressCall(t, env, "token-cancel", elicitingOptions("Ada"), true)
	drainCalls(env.calls)
	cancel()
	requireCallCancelled(t, inFlight)
	waitForCall(t, "cancelled progress", 5*time.Second, env.calls, "aaa__progress", OutcomeCancelled)
}

// startProgressCall dials one modern or legacy client with opts and starts a
// long progress call on it. It returns after the first relayed update, with
// the function that cancels the call and the channel of the call error.
func startProgressCall(t *testing.T, env *testEnv, token string, opts *mcp.ClientOptions, legacy bool) (context.CancelFunc, <-chan error) {
	t.Helper()
	// firstProgress signals that the call runs at the upstream.
	firstProgress := make(chan struct{}, 1)
	opts.ProgressNotificationHandler = func(context.Context, *mcp.ProgressNotificationClientRequest) {
		select {
		case firstProgress <- struct{}{}:
		default:
		}
	}
	// cs holds the client with the long call.
	var cs *mcp.ClientSession
	if legacy {
		cs = dialLegacy(t, env.url, token, opts)
	} else {
		cs = dialModern(t, env.url, token, opts)
	}
	// callCtx ends the call on cancel.
	callCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	// inFlight receives the call error.
	inFlight := make(chan error, 1)
	go func() {
		// params asks for about 30 s of paced updates.
		params := &mcp.CallToolParams{Name: "aaa__progress", Arguments: map[string]any{"n": 3000}}
		params.SetProgressToken(int64(9))
		_, err := cs.CallTool(callCtx, params)
		inFlight <- err
	}()
	waitForStruct(t, "first progress", 20*time.Second, firstProgress)
	return cancel, inFlight
}

// TestGateway_Completions checks completion routing for a prompt by its
// exposed name and for a template by its URI template, and -32602 for a
// reference outside the view.
func TestGateway_Completions(t *testing.T) {
	// env holds one echo upstream behind the default profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-complete")
	// cs holds the downstream client.
	cs := dialModern(t, env.url, "token-complete", nil)
	// cases holds the references with their expected values.
	cases := []struct {
		// name labels the case.
		name string
		// ref is the downstream reference.
		ref *mcp.CompleteReference
		// arg is the completed argument.
		arg mcp.CompleteParamsArgument
		// want holds the expected values.
		want []string
	}{
		{"prompt", &mcp.CompleteReference{Type: "ref/prompt", Name: "aaa__greeting"}, mcp.CompleteParamsArgument{Name: "who", Value: "b"}, []string{"bob"}},
		{"template", &mcp.CompleteReference{Type: "ref/resource", URI: "echo://item/{id}"}, mcp.CompleteParamsArgument{Name: "id", Value: ""}, []string{"1", "2", "3"}},
	}
	for _, tc := range cases {
		// res holds the completion result.
		res, err := cs.Complete(context.Background(), &mcp.CompleteParams{Ref: tc.ref, Argument: tc.arg})
		if err != nil {
			t.Fatalf("%s Complete() = %v", tc.name, err)
		}
		if !reflect.DeepEqual(res.Completion.Values, tc.want) {
			t.Fatalf("%s values = %v, want %v", tc.name, res.Completion.Values, tc.want)
		}
	}
	// unknown names the upstream prompt without its prefix, which the view does not expose.
	_, err := cs.Complete(context.Background(), &mcp.CompleteParams{
		Ref: &mcp.CompleteReference{Type: "ref/prompt", Name: "greeting"}, Argument: mcp.CompleteParamsArgument{Name: "who"},
	})
	if code := callCode(t, err); code != -32602 {
		t.Fatalf("unknown ref code = %d, want -32602", code)
	}
}

// TestGateway_BridgeWithdrawnElicitation checks that an elicitation which the
// upstream withdraws after the handler took it frees the call: the next
// elicitation of the same call reaches it instead of a decline.
func TestGateway_BridgeWithdrawnElicitation(t *testing.T) {
	// g holds only the pending registry that the bridge uses.
	g := &Gateway{}
	// p holds one pending call that runs until the test ends it.
	p := g.pending.start(context.Background(), forwardCall{serverID: "s1", clientID: "c1", timeout: time.Minute},
		func(ctx context.Context) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
	t.Cleanup(p.cancel)
	// bridge runs one elicitation in the background and returns its result channel.
	bridge := func(ctx context.Context) chan error {
		// errc receives the bridge error; nil means an answer.
		errc := make(chan error, 1)
		go func() {
			res, err := g.BridgeElicitation(ctx, "s1", &mcp.ElicitParams{Message: "name?"})
			if err == nil && res.Action != "accept" {
				t.Errorf("BridgeElicitation() action = %q, want accept", res.Action)
			}
			errc <- err
		}()
		return errc
	}
	// take waits for the call to receive an elicitation.
	take := func() *elicitAsk {
		select {
		case ask := <-p.elicit:
			return ask
		case <-time.After(2 * time.Second):
			t.Fatal("the pending call received no elicitation")
			return nil
		}
	}
	// withdrawCtx is the context that the upstream cancels.
	withdrawCtx, withdraw := context.WithCancel(context.Background())
	first := bridge(withdrawCtx)
	take()
	withdraw()
	if err := <-first; err != context.Canceled {
		t.Fatalf("withdrawn BridgeElicitation() = %v, want context.Canceled", err)
	}
	second := bridge(context.Background())
	take().answer <- &mcp.ElicitResult{Action: "accept"}
	if err := <-second; err != nil {
		t.Fatalf("second BridgeElicitation() = %v, want an answer", err)
	}
}

// TestGateway_BridgeStaleRetryAnswer checks that the retry answer of a round
// whose elicitation the upstream withdrew does not answer the next
// elicitation: the retry gets the next elicitation as a new round, and only
// the answer to that round reaches the upstream.
func TestGateway_BridgeStaleRetryAnswer(t *testing.T) {
	// g holds only the pending registry that the bridge uses.
	g := &Gateway{}
	// fc describes the call and its retries.
	fc := forwardCall{serverID: "s1", clientID: "c1", method: methodCallTool, name: "srv__ask", timeout: time.Minute}
	// p holds one pending call that runs until the test ends it.
	p := g.pending.start(context.Background(), fc, func(ctx context.Context) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	t.Cleanup(p.cancel)
	// result is one bridge outcome.
	type result struct {
		res *mcp.ElicitResult
		err error
	}
	// bridge runs one elicitation in the background.
	bridge := func(ctx context.Context, message string) chan result {
		// out receives the bridge outcome.
		out := make(chan result, 1)
		go func() {
			res, err := g.BridgeElicitation(ctx, "s1", &mcp.ElicitParams{Message: message})
			out <- result{res, err}
		}()
		return out
	}
	// take waits for the call to receive an elicitation.
	take := func() *elicitAsk {
		select {
		case ask := <-p.elicit:
			return ask
		case <-time.After(2 * time.Second):
			t.Fatal("the pending call received no elicitation")
			return nil
		}
	}
	// answer builds the downstream retry responses for one value.
	answer := func(value string) mcp.InputResponseMap {
		return mcp.InputResponseMap{bridgedInputKey: &mcp.ElicitResult{Action: "accept", Content: map[string]any{"for": value}}}
	}
	// Round A goes to the client, then the upstream withdraws it and asks B.
	withdrawCtx, withdraw := context.WithCancel(context.Background())
	first := bridge(withdrawCtx, "A")
	g.pending.detach(p, take())
	withdraw()
	if out := <-first; out.err != context.Canceled {
		t.Fatalf("withdrawn BridgeElicitation() = %v, want context.Canceled", out.err)
	}
	second := bridge(context.Background(), "B")
	// next holds elicitation B; receiving it proves that B holds the call, so
	// the retry below could reach it.
	next := take()
	if next.params.Message != "B" {
		t.Fatalf("next round message = %q, want B", next.params.Message)
	}
	// The retry answers A; B must not receive that answer.
	if _, err := g.pending.resume(p.id, fc, answer("A")); err != nil {
		t.Fatalf("resume(A) = %v", err)
	}
	g.pending.detach(p, next)
	if _, err := g.pending.resume(p.id, fc, answer("B")); err != nil {
		t.Fatalf("resume(B) = %v", err)
	}
	select {
	case out := <-second:
		if out.err != nil || !reflect.DeepEqual(out.res.Content, map[string]any{"for": "B"}) {
			t.Fatalf("BridgeElicitation(B) = %+v, %v; want the answer for B", out.res, out.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("BridgeElicitation(B) got no answer")
	}
}
