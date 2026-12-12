// Upstream dialing: stdio and HTTP container lifecycles, remote HTTP
// clients, era detection, and the list-changed client options.
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/docker"
)

// legacyProtocolVersion is the newest pre-discover protocol version; a
// session that requests it skips server/discover and sends initialize first.
const legacyProtocolVersion = "2025-11-25"

// newUpstreamClient builds the go-sdk client for one server: no declared
// sampling or roots capabilities, elicitation only when the manager has an
// elicitation bridge, disabled MRTR middleware, list-changed handlers that
// trigger a debounced refresh, and the gateway progress relay when the
// manager has one.
func (m *Manager) newUpstreamClient(id string) *mcp.Client {
	// client holds the configured client before the trace middleware is added.
	client := mcp.NewClient(
		&mcp.Implementation{Name: "signalbox", Version: "0.1.0"},
		&mcp.ClientOptions{
			// An explicit empty Capabilities avoids the roots the go-sdk
			// declares by default; the elicitation handler below adds the
			// only declared capability.
			Capabilities: &mcp.ClientCapabilities{},
			// elicit bridges legacy upstream elicitation to the gateway; nil
			// without the bridge option, so no elicitation is declared.
			ElicitationHandler: m.elicitHandler(id),
			MultiRoundTrip: &mcp.MultiRoundTripOptions{
				Disabled: true,
			},
			// progress relays upstream progress to the gateway with the
			// server ID; nil without the slice 4 gateway option.
			ProgressNotificationHandler: m.progressHandler(id),
			ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
				m.scheduleRefresh(id)
			},
			PromptListChangedHandler: func(context.Context, *mcp.PromptListChangedRequest) {
				m.scheduleRefresh(id)
			},
			ResourceListChangedHandler: func(context.Context, *mcp.ResourceListChangedRequest) {
				m.scheduleRefresh(id)
			},
		},
	)
	client.AddSendingMiddleware(m.clientSpans(id))
	return client
}

// progressHandler returns the per-server progress relay, or nil when the
// gateway did not set one. A nil handler keeps client behavior unchanged.
func (m *Manager) progressHandler(id string) func(context.Context, *mcp.ProgressNotificationClientRequest) {
	// fn holds the gateway relay set by WithProgressHandler.
	fn := m.progressFn
	if fn == nil {
		return nil
	}
	return func(ctx context.Context, req *mcp.ProgressNotificationClientRequest) {
		fn(id, ctx, req)
	}
}

// elicitHandler returns the per-server elicitation bridge, or nil when the
// gateway did not set one. A nil handler keeps the elicitation capability
// undeclared.
func (m *Manager) elicitHandler(id string) func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
	// fn holds the gateway bridge set by WithElicitationBridge.
	fn := m.elicitFn
	if fn == nil {
		return nil
	}
	return func(ctx context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		return fn(ctx, id, req.Params)
	}
}

// dialServer establishes one upstream connection for a server row inside
// one upstream.connect span.
func (m *Manager) dialServer(ctx context.Context, row serverRow, sup *supervisor) (res dialResult, err error) {
	ctx, span := startConnectSpan(ctx, row)
	defer func() { endConnectSpan(span, res, err) }()
	switch row.spec.Kind {
	case KindContainerStdio, KindPackage:
		return m.dialStdio(ctx, row, sup)
	case KindContainerHTTP:
		return m.dialContainerHTTP(ctx, row, sup)
	case KindRemote:
		return m.dialRemote(ctx, row, sup)
	default:
		return dialResult{}, fmt.Errorf("upstream: unknown kind %q", row.spec.Kind)
	}
}

// dialStdio starts a stdio container and connects legacy first, restarting
// the container and connecting modern first when the server answers
// initialize with a protocol-level rejection.
func (m *Manager) dialStdio(ctx context.Context, row serverRow, sup *supervisor) (dialResult, error) {
	if m.rt == nil {
		return dialResult{}, fmt.Errorf("upstream: docker is not configured")
	}
	// env holds the secret-resolved container environment.
	env, err := resolveEnv(ctx, row.spec.Env, m.resolve)
	if err != nil {
		return dialResult{}, err
	}
	// spec holds the container spec for this revision.
	spec := mapToContainer(row.slug, revisionName(row.revision), row.spec, env)
	spec.Test = row.probe != nil
	// err reports the image pull failure.
	if err := m.pullImage(ctx, row, spec.Image); err != nil {
		return dialResult{}, err
	}
	row.probe.begin(stepStart)
	// sc holds the running stdio container.
	sc, err := m.rt.StartStdio(ctx, spec)
	row.probe.end(stepStart, err)
	if err != nil {
		return dialResult{}, fmt.Errorf("upstream: start %q: %w", spec.Image, err)
	}
	m.setConnState(ctx, sup, StateConnecting)
	row.probe.begin(stepConnect)
	// hsTimeout bounds one handshake: 120 s for package downloads, 20 s otherwise.
	hsTimeout := defaultHandshakeTimeout
	if row.spec.Kind == KindPackage {
		hsTimeout = packageHandshakeTimeout
	}
	// connect runs one handshake over the attach stream with its own timeout.
	connect := func(transport *mcp.IOTransport, legacyFirst bool) (*mcp.ClientSession, error) {
		// opts selects the legacy-first handshake for older stdio servers.
		var opts *mcp.ClientSessionOptions
		if legacyFirst {
			opts = &mcp.ClientSessionOptions{ProtocolVersion: legacyProtocolVersion}
		}
		// hsCtx bounds one handshake attempt.
		hsCtx, hsCancel := context.WithTimeout(ctx, hsTimeout)
		defer hsCancel()
		return m.newUpstreamClient(row.id).Connect(hsCtx, transport, opts)
	}
	// sess holds the connected session.
	sess, err := connect(&mcp.IOTransport{
		Reader:        sc.Stdout,
		Writer:        sc.Stdin,
		MaxLineLength: maxLineLength,
	}, true)
	if err != nil {
		// tail holds the last stderr lines for the failure reason.
		tail := stderrTail(sc.Logs.Lines())
		row.probe.setTail(sc.Logs.Lines())
		_ = sc.Stop(context.Background())
		// A cancelled dial must not start a second container: a replacement dial may own the name.
		if ctxErr := ctx.Err(); ctxErr != nil {
			row.probe.end(stepConnect, ctxErr)
			return dialResult{}, ctxErr
		}
		if !legacyRejected(err) {
			row.probe.end(stepConnect, err)
			return dialResult{}, fmt.Errorf("upstream: connect %q: %w (stderr: %s)", spec.Image, err, tail)
		}
		// retry holds the restarted container for the modern-first attempt.
		retry, rerr := m.rt.StartStdio(ctx, spec)
		if rerr != nil {
			row.probe.end(stepConnect, rerr)
			// The restart error is wrapped so a Docker outage stays detectable.
			return dialResult{}, fmt.Errorf("upstream: reconnect %q: %w (handshake: %v, stderr: %s)", spec.Image, rerr, err, tail)
		}
		m.setConnState(ctx, sup, StateConnecting)
		// sess holds the modern-first session with a fresh timeout.
		sess, merr := connect(&mcp.IOTransport{
			Reader:        retry.Stdout,
			Writer:        retry.Stdin,
			MaxLineLength: maxLineLength,
		}, false)
		if merr != nil {
			// tail holds the restarted container stderr for the reason.
			tail := stderrTail(retry.Logs.Lines())
			row.probe.setTail(retry.Logs.Lines())
			row.probe.end(stepConnect, merr)
			_ = retry.Stop(context.Background())
			return dialResult{}, fmt.Errorf("upstream: connect %q: %w (stderr: %s)", spec.Image, merr, tail)
		}
		row.probe.end(stepConnect, nil)
		return m.stdioResult(row, retry, sess), nil
	}
	row.probe.end(stepConnect, nil)
	return m.stdioResult(row, sc, sess), nil
}

// closeSession closes one upstream session and waits at most until ctx ends.
// The SDK's Close waits for every in-flight call, so a session whose calls
// are still running would hold a teardown until the last call timeout; after
// ctx ends the close finishes in the background.
func closeSession(ctx context.Context, sess *mcp.ClientSession) {
	// closed is closed when Close returns.
	closed := make(chan struct{})
	go func() {
		_ = sess.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-ctx.Done():
	}
}

// legacyRejected reports whether a legacy-first handshake failed because the
// server answered initialize with a rejection, such as a JSON-RPC error or an
// unsupported protocol version, as a modern-only server does. A timeout or a
// closed stream (container exit, including a write to a peer that is gone)
// says nothing about the protocol era, so a modern-first retry would only
// repeat the failure and start a second container.
func legacyRejected(err error) bool {
	return !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) &&
		!errors.Is(err, mcp.ErrConnectionClosed) && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) &&
		!errors.Is(err, syscall.EPIPE) && !errors.Is(err, syscall.ECONNRESET) && !errors.Is(err, net.ErrClosed) &&
		!strings.Contains(err.Error(), "broken pipe")
}

// pullImage ensures the image of one dial is present, reporting the pull
// step and progress to a wizard test.
func (m *Manager) pullImage(ctx context.Context, row serverRow, image string) error {
	row.probe.begin(stepPull)
	// auth resolves the registry credential of the image only when a pull is needed.
	auth := func(ctx context.Context) (string, error) { return m.registryAuth(ctx, image) }
	// err reports the pull failure or the credential failure of a needed pull.
	err := m.rt.EnsureImage(ctx, image, auth, row.probe.pullFn())
	row.probe.end(stepPull, err)
	if err != nil {
		return fmt.Errorf("upstream: pull %q: %w", image, err)
	}
	return nil
}

// stdioResult wraps a stdio session with combined connection-loss detection.
func (m *Manager) stdioResult(row serverRow, sc *docker.StdioContainer, sess *mcp.ClientSession) dialResult {
	// done closes when the attach stream ends or the session terminates.
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-sc.Done:
		case <-waitChan(sess):
		case <-m.runCtx.Done():
		}
	}()
	// version holds the negotiated protocol version.
	version, info, instructions, modern, changed := sessionFacts(sess)
	return dialResult{
		session:         sess,
		modern:          modern,
		era:             eraOf(version),
		protocolVersion: version,
		serverInfo:      info,
		instructions:    instructions,
		listChanged:     changed,
		containerID:     sc.ID,
		containerName:   sc.Name,
		logs:            sc.Logs,
		done:            done,
		// The container stops first: its end fails the in-flight calls, which
		// Close would otherwise wait for until their call timeouts. Close then
		// only frees local state, so it runs in the background.
		cleanup: func(ctx context.Context) {
			_ = sc.Stop(ctx)
			go func() { _ = sess.Close() }()
		},
	}
}

// dialContainerHTTP starts an HTTP container and discovers it with short
// repeated attempts inside the 60 s readiness window, each attempt bounded
// by a short timeout for hosts where the first connection stalls.
func (m *Manager) dialContainerHTTP(ctx context.Context, row serverRow, sup *supervisor) (dialResult, error) {
	if m.rt == nil {
		return dialResult{}, fmt.Errorf("upstream: docker is not configured")
	}
	// env holds the secret-resolved container environment.
	env, err := resolveEnv(ctx, row.spec.Env, m.resolve)
	if err != nil {
		return dialResult{}, err
	}
	// spec holds the container spec for this revision.
	spec := mapToContainer(row.slug, revisionName(row.revision), row.spec, env)
	spec.Test = row.probe != nil
	// err reports the image pull failure.
	if err := m.pullImage(ctx, row, spec.Image); err != nil {
		return dialResult{}, err
	}
	row.probe.begin(stepStart)
	// hc holds the running HTTP container.
	hc, err := m.rt.StartHTTP(ctx, spec)
	row.probe.end(stepStart, err)
	if err != nil {
		return dialResult{}, fmt.Errorf("upstream: start %q: %w", spec.Image, err)
	}
	m.setConnState(ctx, sup, StateConnecting)
	row.probe.begin(stepConnect)
	// cleanup stops the container on every failure path below.
	cleanup := func() {
		_ = hc.Stop(context.Background())
	}
	// endpoint holds the MCP endpoint URL for the readiness attempts.
	endpoint := strings.TrimSuffix(hc.URL, "/") + row.spec.Container.Path
	// readyCtx bounds the readiness window per TDS 5.4.5, independent of
	// any handshake timeout.
	readyCtx, readyCancel := context.WithDeadline(ctx, time.Now().Add(httpReadinessWindow))
	defer readyCancel()
	// statuses keeps the HTTP error status of the latest request of every
	// attempt and of the session, for the failure report of a server test.
	statuses := &statusRecorder{}
	// base sends the requests and records their status.
	base := &statusTransport{base: http.DefaultTransport, statuses: statuses}
	// connect runs one discovery attempt with the given context. Its error
	// carries the status of this attempt, because the loop may report an
	// earlier attempt than the last one.
	connect := func(attemptCtx context.Context) (*mcp.ClientSession, error) {
		// sess holds the session when the attempt connects.
		sess, err := m.connectDiscover(attemptCtx, row.id, endpoint, base)
		if err != nil {
			return nil, statuses.wrap(err)
		}
		return sess, nil
	}
	// sess holds the session when one attempt connects.
	sess, err := discoverLoop(ctx, readyCtx, endpoint, httpAttemptTimeout, httpAttemptInterval, hc.Done, connect)
	row.probe.end(stepConnect, err)
	if err != nil {
		row.probe.setTail(hc.Logs.Lines())
		// The error carries the log tail, as a failed stdio handshake does.
		err = fmt.Errorf("%w (logs: %s)", err, stderrTail(hc.Logs.Lines()))
		cleanup()
		return dialResult{}, err
	}
	// version holds the negotiated protocol version.
	version, info, instructions, modern, changed := sessionFacts(sess)
	return dialResult{
		session:         sess,
		modern:          modern,
		era:             eraOf(version),
		protocolVersion: version,
		serverInfo:      info,
		instructions:    instructions,
		listChanged:     changed,
		containerID:     hc.ID,
		containerName:   hc.Name,
		logs:            hc.Logs,
		statuses:        statuses,
		done:            waitChan(sess),
		// The container stops first, as for stdio containers. Close runs in the
		// background: its session DELETE goes to a container that is gone and
		// can wait up to the SDK's 5 s limit.
		cleanup: func(ctx context.Context) {
			_ = hc.Stop(ctx)
			go func() { _ = sess.Close() }()
		},
	}, nil
}

// discoverGuard records whether the first request of one connection attempt,
// the server/discover POST, got no HTTP response.
type discoverGuard struct {
	// base sends the requests.
	base http.RoundTripper
	// mu guards seen and err.
	mu sync.Mutex
	// seen is true once the first request started.
	seen bool
	// err holds the transport error of the first request, nil when it got a response.
	err error
}

// RoundTrip sends one request and keeps the transport error of the first one.
func (g *discoverGuard) RoundTrip(req *http.Request) (*http.Response, error) {
	g.mu.Lock()
	// first reports that this request is the discover POST.
	first := !g.seen
	g.seen = true
	g.mu.Unlock()
	// resp and err hold the HTTP exchange.
	resp, err := g.base.RoundTrip(req)
	if first && err != nil {
		g.mu.Lock()
		g.err = err
		g.mu.Unlock()
	}
	return resp, err
}

// firstErr returns the transport error of the first request, nil when it got a response.
func (g *discoverGuard) firstErr() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.err
}

// connectDiscover runs one modern-first attempt against a container endpoint.
// The SDK falls back to initialize after any failed server/discover, also
// when the port was not open yet. A session from that fallback would pin a
// modern server to the legacy era, so it is closed and the attempt fails when
// the discover request got no HTTP response. base sends the requests.
func (m *Manager) connectDiscover(ctx context.Context, id, endpoint string, base http.RoundTripper) (*mcp.ClientSession, error) {
	// guard watches the discover request of this attempt.
	guard := &discoverGuard{base: base}
	// sess holds the session when the attempt connects.
	sess, err := m.newUpstreamClient(id).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   endpoint,
		HTTPClient: &http.Client{Transport: guard},
	}, nil)
	if err != nil {
		return nil, err
	}
	if ferr := guard.firstErr(); ferr != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("discover request failed before the legacy fallback: %w", ferr)
	}
	return sess, nil
}

// discoverLoop runs short discovery attempts until one connects, the
// parent context ends, the container exits, or the readiness window expires.
// A container that exited cannot become ready, so the loop stops at once
// instead of dialing it for the whole window. On window expiry it reports the
// last real (non-timeout) error when one exists, else the final attempt error.
// Timeouts and gaps are parameters for testing; exited closes when the
// container is gone and may be nil.
func discoverLoop(ctx, readyCtx context.Context, endpoint string, attemptTimeout, gap time.Duration, exited <-chan struct{}, connect func(context.Context) (*mcp.ClientSession, error)) (*mcp.ClientSession, error) {
	// attemptErr holds the last discovery failure for the timeout reason.
	var attemptErr error
	// realErr holds the last non-timeout discovery failure.
	var realErr error
	for {
		// attemptCtx bounds one discovery attempt.
		attemptCtx, cancel := context.WithTimeout(readyCtx, attemptTimeout)
		// sess holds the session when one attempt connects.
		sess, err := connect(attemptCtx)
		cancel()
		if err == nil {
			return sess, nil
		}
		attemptErr = err
		if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
			realErr = err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		select {
		case <-exited:
			return nil, fmt.Errorf("upstream: discover %q: %w: %w", endpoint, errContainerExited, attemptErr)
		default:
		}
		if readyCtx.Err() != nil {
			// report holds the last real error when one exists, else
			// the final attempt timeout.
			report := attemptErr
			if realErr != nil {
				report = realErr
			}
			return nil, fmt.Errorf("upstream: discover %q: %w", endpoint, report)
		}
		// gapCtx spaces attempts, bounded by the window.
		gapCtx, gcancel := context.WithTimeout(readyCtx, gap)
		<-gapCtx.Done()
		gcancel()
	}
}

// dialRemote connects to a remote MCP server with header auth or the stored
// OAuth token, modern first. An OAuth server uses Streamable HTTP only, because
// the legacy HTTP+SSE client cannot send the token.
func (m *Manager) dialRemote(ctx context.Context, row serverRow, sup *supervisor) (dialResult, error) {
	m.setConnState(ctx, sup, StateConnecting)
	row.probe.begin(stepConnect)
	// header holds the resolved headers; bearer holds the token value.
	header, bearer, err := resolveHeaders(ctx, row.spec.Remote, m.resolve)
	if err != nil {
		row.probe.end(stepConnect, err)
		return dialResult{}, err
	}
	// remoteURL holds the parsed endpoint whose origin receives the headers.
	remoteURL, err := url.Parse(row.spec.Remote.URL)
	if err != nil {
		row.probe.end(stepConnect, err)
		return dialResult{}, fmt.Errorf("upstream: remote url: %w", err)
	}
	// ht carries the resolved headers, sends them to the configured origin
	// only, and records HTTP 401 responses.
	ht := &headerTransport{
		header: header, bearer: bearer,
		origin: originKey(remoteURL),
	}
	// httpClient sends every upstream request with the resolved headers.
	httpClient := &http.Client{Transport: ht}
	// oauth reports a server that uses the stored OAuth token.
	oauth := row.spec.Remote.Auth.Type == AuthTypeOAuth
	// oauthHandler sends the stored token and never starts a sign-in; nil
	// for other auth types. A server test (no server ID) has no token.
	var oauthHandler *storedTokenHandler
	if oauth {
		oauthHandler = &storedTokenHandler{}
		if row.id != "" {
			// The stored token source stays nil without a sign-in.
			oauthHandler.ts, err = m.storedTokenSource(ctx, row.id, oauthClient(header, remoteURL))
			if err != nil {
				row.probe.end(stepConnect, err)
				return dialResult{}, err
			}
		}
	}
	// sseOpts starts the legacy SSE handshake with initialize: an SSE server
	// fails the connection on a rejected server/discover.
	sseOpts := &mcp.ClientSessionOptions{ProtocolVersion: legacyProtocolVersion}
	// connect runs one handshake over the transport with its own timeout.
	connect := func(transport mcp.Transport, opts *mcp.ClientSessionOptions) (*mcp.ClientSession, error) {
		// hsCtx bounds one remote handshake attempt.
		hsCtx, hsCancel := context.WithTimeout(ctx, defaultHandshakeTimeout)
		defer hsCancel()
		return m.newUpstreamClient(row.id).Connect(hsCtx, transport, opts)
	}
	// mode holds the configured transport mode.
	mode := row.spec.Remote.Transport
	// sess holds the connected session.
	var sess *mcp.ClientSession
	if mode == TransportSSE {
		sess, err = connect(&mcp.SSEClientTransport{Endpoint: row.spec.Remote.URL, HTTPClient: httpClient}, sseOpts)
	} else {
		// transport holds the Streamable HTTP client, with the token handler for OAuth.
		transport := &mcp.StreamableClientTransport{Endpoint: row.spec.Remote.URL, HTTPClient: httpClient}
		if oauthHandler != nil {
			transport.OAuthHandler = oauthHandler
		}
		sess, err = connect(transport, nil)
		if err != nil && mode == TransportAuto && !oauth && !ht.unauthorized() && ctx.Err() == nil {
			// streamErr holds the Streamable HTTP failure for the combined report.
			streamErr := err
			// Auto mode falls back to legacy HTTP+SSE for servers without Streamable HTTP.
			sess, err = connect(&mcp.SSEClientTransport{Endpoint: row.spec.Remote.URL, HTTPClient: httpClient}, sseOpts)
			if err != nil {
				err = fmt.Errorf("sse: %w (streamable-http: %w)", err, streamErr)
			}
		}
	}
	row.probe.end(stepConnect, err)
	if err != nil {
		if ht.unauthorized() {
			return dialResult{}, &errUnauthorized{url: row.spec.Remote.URL, signIn: oauth}
		}
		return dialResult{}, fmt.Errorf("upstream: connect %q: %w", row.spec.Remote.URL, ht.statuses.wrap(err))
	}
	// version holds the negotiated protocol version.
	version, info, instructions, modern, changed := sessionFacts(sess)
	return dialResult{
		session:         sess,
		modern:          modern,
		era:             eraOf(version),
		protocolVersion: version,
		serverInfo:      info,
		instructions:    instructions,
		listChanged:     changed,
		statuses:        &ht.statuses,
		done:            waitChan(sess),
		cleanup: func(ctx context.Context) {
			closeSession(ctx, sess)
		},
	}, nil
}

// sessionFacts reads the negotiated protocol version, server info, and server
// instructions from an established session. The SDK fills the initialize
// result from server/discover for modern sessions too. A session without it
// defaults to the modern era without list-changed knowledge or instructions.
func sessionFacts(sess *mcp.ClientSession) (version, info, instructions string, modern, changed bool) {
	// init holds the initialize or discover result of the session.
	init := sess.InitializeResult()
	if init == nil {
		return "2026-07-28", "{}", "", true, false
	}
	// raw holds the server info JSON.
	raw, err := json.Marshal(init.ServerInfo)
	if err != nil {
		raw = []byte("{}")
	}
	return init.ProtocolVersion, string(raw), init.Instructions, eraOf(init.ProtocolVersion) == EraModern, capsListChanged(init.Capabilities)
}

// capsListChanged reports whether every list the server declares notifies on
// change. One declared list that does not notify keeps the TTL refresh on,
// because the refresh covers all lists. A server that declares no list gets
// the TTL refresh too.
func capsListChanged(caps *mcp.ServerCapabilities) bool {
	if caps == nil {
		return false
	}
	// declared counts the declared lists; notifying counts those that notify.
	declared, notifying := 0, 0
	if caps.Tools != nil {
		declared++
		if caps.Tools.ListChanged {
			notifying++
		}
	}
	if caps.Prompts != nil {
		declared++
		if caps.Prompts.ListChanged {
			notifying++
		}
	}
	if caps.Resources != nil {
		declared++
		if caps.Resources.ListChanged {
			notifying++
		}
	}
	return declared > 0 && declared == notifying
}

// eraOf maps a negotiated protocol version to the modern or legacy era.
func eraOf(version string) string {
	if version >= "2026-07-28" {
		return EraModern
	}
	return EraLegacy
}

// waitChan closes when the session terminates.
func waitChan(sess *mcp.ClientSession) <-chan struct{} {
	// done closes when Wait returns.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = sess.Wait()
	}()
	return done
}

// revisionName renders a revision number for container names.
func revisionName(revision int64) string {
	return fmt.Sprintf("%d", revision)
}

// maxReasonBytes caps one container failure reason.
const maxReasonBytes = 4096

// stderrTail joins the last 50 stderr lines for failure reasons, capped at
// maxReasonBytes so one huge line cannot flood status rows and logs.
func stderrTail(lines []string) string {
	if len(lines) > 50 {
		lines = lines[len(lines)-50:]
	}
	// tail holds the joined stderr tail.
	tail := strings.Join(lines, "\n")
	if tail == "" {
		return "no stderr"
	}
	if len(tail) > maxReasonBytes {
		tail = tail[len(tail)-maxReasonBytes:]
	}
	return tail
}
