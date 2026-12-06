// Upstream dialing: stdio and HTTP container lifecycles, remote HTTP
// clients, era detection, and the list-changed client options.
package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/docker"
)

// newUpstreamClient builds the go-sdk client for one server: no declared
// elicitation, sampling, or roots capabilities in M1, disabled MRTR
// middleware, and list-changed handlers that trigger a debounced refresh.
func (m *Manager) newUpstreamClient(id string) *mcp.Client {
	return mcp.NewClient(
		&mcp.Implementation{Name: "signalbox", Version: "0.1.0"},
		&mcp.ClientOptions{
			// An explicit empty Capabilities avoids the roots the go-sdk
			// declares by default; M1 declares no client capabilities.
			Capabilities: &mcp.ClientCapabilities{},
			MultiRoundTrip: &mcp.MultiRoundTripOptions{
				Disabled: true,
			},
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
}

// dialServer establishes one upstream connection for a server row.
func (m *Manager) dialServer(ctx context.Context, row serverRow, sup *supervisor) (dialResult, error) {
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
// the container and connecting modern first when initialize fails.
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
	if err := m.rt.EnsureImage(ctx, spec.Image, func(docker.PullProgress) {}); err != nil {
		return dialResult{}, fmt.Errorf("upstream: pull %q: %w", spec.Image, err)
	}
	// sc holds the running stdio container.
	sc, err := m.rt.StartStdio(ctx, spec)
	if err != nil {
		return dialResult{}, fmt.Errorf("upstream: start %q: %w", spec.Image, err)
	}
	m.setConnState(sup, StateConnecting)
	// connect runs one handshake over the attach stream.
	connect := func(ctx context.Context, legacyFirst bool) (*mcp.ClientSession, error) {
		// opts selects the legacy-first handshake for older stdio servers.
		var opts *mcp.ClientSessionOptions
		if legacyFirst {
			opts = &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"}
		}
		return m.newUpstreamClient(row.id).Connect(ctx, &mcp.IOTransport{
			Reader:        sc.Stdout,
			Writer:        sc.Stdin,
			MaxLineLength: maxLineLength,
		}, opts)
	}
	// sess holds the connected session.
	sess, err := connect(ctx, true)
	if err != nil {
		// tail holds the last stderr lines for the failure reason.
		tail := lastLines(sc.Logs.Lines(), 50)
		_ = sc.Stop(context.Background())
		// retry holds the restarted container for the modern-first attempt.
		retry, rerr := m.rt.StartStdio(ctx, spec)
		if rerr != nil {
			return dialResult{}, fmt.Errorf("upstream: reconnect %q: %v (stderr: %s)", spec.Image, err, tail)
		}
		m.setConnState(sup, StateConnecting)
		// sess holds the modern-first session.
		sess, merr := func() (*mcp.ClientSession, error) {
			// Modern first uses default session options.
			return m.newUpstreamClient(row.id).Connect(ctx, &mcp.IOTransport{
				Reader:        retry.Stdout,
				Writer:        retry.Stdin,
				MaxLineLength: maxLineLength,
			}, nil)
		}()
		if merr != nil {
			// tail holds the restarted container stderr for the reason.
			tail := lastLines(retry.Logs.Lines(), 50)
			_ = retry.Stop(context.Background())
			return dialResult{}, fmt.Errorf("upstream: connect %q: %v (stderr: %s)", spec.Image, merr, tail)
		}
		return m.stdioResult(row, retry, sess), nil
	}
	return m.stdioResult(row, sc, sess), nil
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
	version, info, modern := sessionFacts(sess)
	return dialResult{
		session:         sess,
		modern:          modern,
		era:             eraOf(version),
		protocolVersion: version,
		serverInfo:      info,
		containerName:   sc.Name,
		done:            done,
		cleanup: func(ctx context.Context) {
			_ = sess.Close()
			_ = sc.Stop(ctx)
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
	if err := m.rt.EnsureImage(ctx, spec.Image, func(docker.PullProgress) {}); err != nil {
		return dialResult{}, fmt.Errorf("upstream: pull %q: %w", spec.Image, err)
	}
	// hc holds the running HTTP container.
	hc, err := m.rt.StartHTTP(ctx, spec)
	if err != nil {
		return dialResult{}, fmt.Errorf("upstream: start %q: %w", spec.Image, err)
	}
	m.setConnState(sup, StateConnecting)
	// cleanup stops the container on every failure path below.
	cleanup := func() {
		_ = hc.Stop(context.Background())
	}
	// endpoint holds the MCP endpoint URL for the readiness attempts.
	endpoint := strings.TrimSuffix(hc.URL, "/") + row.spec.Container.Path
	// deadline bounds the readiness window.
	deadline := time.Now().Add(httpReadinessWindow)
	// attemptErr holds the last discovery failure for the timeout reason.
	var attemptErr error
	for time.Now().Before(deadline) {
		// attemptCtx bounds one discovery attempt.
		attemptCtx, cancel := context.WithTimeout(ctx, httpAttemptTimeout)
		// sess holds the session when one attempt connects.
		sess, err := m.newUpstreamClient(row.id).Connect(attemptCtx, &mcp.StreamableClientTransport{Endpoint: endpoint}, nil)
		cancel()
		if err == nil {
			// version holds the negotiated protocol version.
			version, info, modern := sessionFacts(sess)
			return dialResult{
				session:         sess,
				modern:          modern,
				era:             eraOf(version),
				protocolVersion: version,
				serverInfo:      info,
				containerName:   hc.Name,
				done:            waitChan(sess),
				cleanup: func(ctx context.Context) {
					_ = sess.Close()
					_ = hc.Stop(ctx)
				},
			}, nil
		}
		attemptErr = err
		if ctx.Err() != nil {
			cleanup()
			return dialResult{}, ctx.Err()
		}
		// gap waits 500 ms between readiness attempts.
		gap, gcancel := context.WithTimeout(ctx, httpAttemptInterval)
		<-gap.Done()
		gcancel()
	}
	cleanup()
	return dialResult{}, fmt.Errorf("upstream: discover %q: %v", endpoint, attemptErr)
}

// dialRemote connects to a remote MCP server with header auth, modern first.
func (m *Manager) dialRemote(ctx context.Context, row serverRow, sup *supervisor) (dialResult, error) {
	m.setConnState(sup, StateConnecting)
	// header holds the resolved headers; bearer holds the token value.
	header, bearer, err := resolveHeaders(ctx, row.spec.Remote, m.resolve)
	if err != nil {
		return dialResult{}, err
	}
	// httpClient sends every upstream request with the resolved headers.
	httpClient := &http.Client{Transport: &headerTransport{header: header, bearer: bearer}}
	// transport holds the client transport for the configured mode.
	var transport mcp.Transport
	switch row.spec.Remote.Transport {
	case TransportSSE:
		transport = &mcp.SSEClientTransport{Endpoint: row.spec.Remote.URL, HTTPClient: httpClient}
	default:
		transport = &mcp.StreamableClientTransport{Endpoint: row.spec.Remote.URL, HTTPClient: httpClient}
	}
	// sess holds the connected session.
	sess, err := m.newUpstreamClient(row.id).Connect(ctx, transport, nil)
	if err != nil {
		return dialResult{}, fmt.Errorf("upstream: connect %q: %w", row.spec.Remote.URL, err)
	}
	// version holds the negotiated protocol version.
	version, info, modern := sessionFacts(sess)
	return dialResult{
		session:         sess,
		modern:          modern,
		era:             eraOf(version),
		protocolVersion: version,
		serverInfo:      info,
		done:            waitChan(sess),
		cleanup: func(context.Context) {
			_ = sess.Close()
		},
	}, nil
}

// sessionFacts reads the negotiated protocol version and server info from
// an established session. A modern discover-first session has no initialize
// result, so it defaults to the modern era.
func sessionFacts(sess *mcp.ClientSession) (version, info string, modern bool) {
	// init holds the initialize result for legacy-first sessions.
	init := sess.InitializeResult()
	if init == nil {
		return "2026-07-28", "{}", true
	}
	// raw holds the server info JSON.
	raw, err := json.Marshal(init.ServerInfo)
	if err != nil {
		raw = []byte("{}")
	}
	return init.ProtocolVersion, string(raw), eraOf(init.ProtocolVersion) == EraModern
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

// lastLines returns the last n lines joined for failure reasons.
func lastLines(lines []string, n int) string {
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	// tail holds the joined stderr tail.
	tail := strings.Join(lines, "\n")
	if tail == "" {
		return "no stderr"
	}
	return tail
}
