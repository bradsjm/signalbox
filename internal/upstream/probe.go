// One-off server test for the wizard: dials a spec without storing it,
// lists its capabilities, and always tears the connection down.
package upstream

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/docker"
)

// Step names and statuses of a wizard test, in the order they run.
const (
	// stepPull ensures the container image is present.
	stepPull = "pull"
	// stepStart starts the test container.
	stepStart = "start"
	// stepConnect runs the MCP handshake.
	stepConnect = "connect"
	// stepDiscover reads which capability lists the server declares.
	stepDiscover = "discover"
	// stepList fetches the declared tool, prompt, and resource lists.
	stepList = "list"
	// statusRunning marks a step that began.
	statusRunning = "running"
	// statusOK marks a step that finished.
	statusOK = "ok"
	// statusFailed marks a step that failed.
	statusFailed = "failed"
)

// ProbeHooks receives the progress of one test run. Both callbacks run on
// the goroutine that called Probe and may be nil.
type ProbeHooks struct {
	// Step reports a step name with running, ok, or failed.
	Step func(name, status string)
	// Pull reports one image pull progress update.
	Pull func(docker.PullProgress)
}

// ProbeTool is one tool that the tested server lists.
type ProbeTool struct {
	// Name is the tool name.
	Name string `json:"name"`
	// Description is the tool description.
	Description string `json:"description"`
}

// ProbeResult is what a successful test found out about the server.
type ProbeResult struct {
	// Era is modern or legacy.
	Era string
	// ProtocolVersion is the negotiated MCP version.
	ProtocolVersion string
	// ServerInfo is the server info JSON.
	ServerInfo json.RawMessage
	// Instructions is the instructions text of the server, empty when it sends none.
	Instructions string
	// Tools lists the tools of the server.
	Tools []ProbeTool
	// Prompts counts the prompts of the server.
	Prompts int
	// Resources counts the resources of the server.
	Resources int
}

// Failure kinds of a server test, from the most specific cause to the least.
const (
	// FailConfig is a missing or undecryptable secret.
	FailConfig = "config"
	// FailAuth is an HTTP 401 from a remote server.
	FailAuth = "auth"
	// FailMCP is a JSON-RPC error that the MCP server returned.
	FailMCP = "mcp"
	// FailHTTP is an HTTP error status from the server.
	FailHTTP = "http"
	// FailContainer is a Docker failure or a server process or container that ended.
	FailContainer = "container"
	// FailTimeout is a request or handshake that ran past its time limit.
	FailTimeout = "timeout"
	// FailNetwork is a DNS, TCP, or TLS failure, or a connection that closed.
	FailNetwork = "network"
	// FailOther is any other failure.
	FailOther = "other"
)

// errContainerExited marks a container that exited before it accepted a connection.
var errContainerExited = errors.New("container exited")

// ProbeError is a failed test with the step that failed.
type ProbeError struct {
	// Step is the step that failed.
	Step string
	// Kind is the failure class, one of the Fail constants.
	Kind string
	// Reason is the compacted failure text.
	Reason string
	// HTTPStatus is the HTTP error status of an auth or http failure, else zero.
	HTTPStatus int
	// MCPCode is the JSON-RPC error code of an mcp failure, else zero.
	MCPCode int64
	// MCPMessage is the JSON-RPC error message of an mcp failure.
	MCPMessage string
	// StderrTail holds the last container log lines, empty without a container.
	StderrTail string
}

// classify sets the failure kind and its structured details from the error
// chain of err. stdio reports a server that talks over stdin and stdout, where
// a closed stream means the process ended, not that the network failed.
func (e *ProbeError) classify(err error, stdio bool) {
	// ncfg, unauth, status hold the typed causes that errors.As finds.
	var (
		ncfg   *errNeedsConfig
		unauth *errUnauthorized
		status *errHTTPStatus
	)
	// rpc holds the JSON-RPC error that the server returned, if any.
	rpc := serverRPCError(err)
	switch {
	case errors.As(err, &ncfg):
		e.Kind = FailConfig
	case errors.As(err, &unauth):
		e.Kind, e.HTTPStatus = FailAuth, 401
	case rpc != nil:
		e.Kind, e.MCPCode, e.MCPMessage = FailMCP, rpc.Code, rpc.Message
	case isTimeout(err):
		e.Kind = FailTimeout
	case errors.As(err, &status):
		e.Kind, e.HTTPStatus = FailHTTP, status.status
	case errors.Is(err, errContainerExited), e.Step == stepPull, e.Step == stepStart:
		e.Kind = FailContainer
	case isClosed(err):
		e.Kind = FailNetwork
		if stdio {
			e.Kind = FailContainer
		}
	case !stdio && isNetwork(err):
		e.Kind = FailNetwork
	default:
		e.Kind = FailOther
	}
}

// serverRPCError returns the first JSON-RPC error in the error tree of err
// that came from the server. The SDK wraps transport failures in its own
// JSON-RPC sentinels, "rejected by transport" (-32005) and "connection is
// closing" (-32004); those are skipped so the real cause decides the kind.
func serverRPCError(err error) *jsonrpc.Error {
	switch e := err.(type) {
	case nil:
		return nil
	case *jsonrpc.Error:
		if e.Code != -32005 && e.Code != -32004 {
			return e
		}
		return nil
	case interface{ Unwrap() error }:
		return serverRPCError(e.Unwrap())
	case interface{ Unwrap() []error }:
		// inner holds one wrapped error.
		for _, inner := range e.Unwrap() {
			if rpc := serverRPCError(inner); rpc != nil {
				return rpc
			}
		}
	}
	return nil
}

// isTimeout reports a deadline or a network timeout in the error chain.
func isTimeout(err error) bool {
	// ne holds a network error that can report a timeout.
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

// isClosed reports a stream or connection that the peer closed.
func isClosed(err error) bool {
	return errors.Is(err, mcp.ErrConnectionClosed) || errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed)
}

// isNetwork reports a DNS, TCP, or TLS failure in the error chain.
func isNetwork(err error) bool {
	// The targets hold the network and certificate error types.
	var (
		op      *net.OpError
		dns     *net.DNSError
		verify  *tls.CertificateVerificationError
		record  tls.RecordHeaderError
		authErr x509.UnknownAuthorityError
		hostErr x509.HostnameError
		certErr x509.CertificateInvalidError
	)
	return errors.As(err, &op) || errors.As(err, &dns) || errors.As(err, &verify) ||
		errors.As(err, &record) || errors.As(err, &authErr) || errors.As(err, &hostErr) || errors.As(err, &certErr)
}

// Error returns the failure reason.
func (e *ProbeError) Error() string { return e.Step + ": " + e.Reason }

// probeRun holds the hooks and the failure facts of one test run. A nil
// probeRun is a normal supervised dial and every method is a no-op.
type probeRun struct {
	// hooks receives the step and pull events.
	hooks ProbeHooks
	// failedStep is the step that reported failed, empty before a failure.
	failedStep string
	// stderr holds the container log tail captured at the failure.
	stderr string
}

// begin reports a step as running.
func (p *probeRun) begin(name string) {
	if p != nil && p.hooks.Step != nil {
		p.hooks.Step(name, statusRunning)
	}
}

// end reports a step as ok, or as failed when err is set.
func (p *probeRun) end(name string, err error) {
	if p == nil {
		return
	}
	// status is the final status of the step.
	status := statusOK
	if err != nil {
		status = statusFailed
		p.failedStep = name
	}
	if p.hooks.Step != nil {
		p.hooks.Step(name, status)
	}
}

// pullFn returns the pull progress callback, a no-op without hooks.
func (p *probeRun) pullFn() func(docker.PullProgress) {
	if p == nil || p.hooks.Pull == nil {
		return func(docker.PullProgress) {}
	}
	return p.hooks.Pull
}

// setTail keeps the last container log lines for the failure report.
func (p *probeRun) setTail(lines []string) {
	if p == nil || len(lines) == 0 {
		return
	}
	p.stderr = stderrTail(lines)
}

// Probe tests one server spec without storing it: it dials the spec through
// the supervised dial path with a test-labeled container, reads the
// capability lists, and tears the connection down before it returns, also
// when ctx ends. slug names the test container; callTimeout bounds each
// discover and list request. Container secrets resolve through the vault
// like a normal start. A failure is a *ProbeError.
func (m *Manager) Probe(ctx context.Context, slug string, spec ServerSpec, callTimeout time.Duration, hooks ProbeHooks) (ProbeResult, error) {
	spec.ApplyDefaults()
	// run records the step failure for the error report.
	run := &probeRun{hooks: hooks}
	// logs holds the live container log ring once the dial succeeded, so a
	// later discover or list failure reports what the container printed.
	var logs *docker.LogRing
	// fail builds the error of the failed step; an early failure before any
	// step reported counts as the start step. After a successful dial the tail
	// comes from the live container logs, read before teardown stops it; stale
	// dial-time stderr of a discarded attempt is dropped.
	fail := func(err error) error {
		if run.failedStep == "" {
			run.failedStep = stepStart
			if hooks.Step != nil {
				hooks.Step(stepStart, statusFailed)
			}
		}
		// tail holds the stderr tail for the report.
		tail := run.stderr
		if logs != nil {
			tail = ""
			if lines := logs.Lines(); len(lines) > 0 {
				tail = stderrTail(lines)
			}
		}
		// pe holds the failure report.
		pe := &ProbeError{Step: run.failedStep, Reason: compactError(err), StderrTail: tail}
		pe.classify(err, spec.Kind == KindContainerStdio || spec.Kind == KindPackage)
		return pe
	}
	// dial holds the connection function, overridden by unit tests.
	dial := m.dialFn
	if dial == nil {
		dial = m.dialServer
	}
	// res holds the established connection; err holds the dial failure.
	res, err := dial(ctx, serverRow{slug: slug, enabled: true, spec: spec, probe: run}, nil)
	if err != nil {
		return ProbeResult{}, fail(err)
	}
	logs = res.logs
	defer m.teardownRes(res)
	// callCtx bounds the discover and list requests.
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	run.begin(stepDiscover)
	// wantTools, wantPrompts, and wantResources select the declared lists.
	wantTools, wantPrompts, wantResources := declaredLists(callCtx, res.session)
	run.end(stepDiscover, callCtx.Err())
	if callCtx.Err() != nil {
		return ProbeResult{}, fail(callCtx.Err())
	}
	run.begin(stepList)
	// out holds the result under construction.
	out := ProbeResult{Era: res.era, ProtocolVersion: res.protocolVersion, ServerInfo: json.RawMessage(res.serverInfo), Instructions: res.instructions, Tools: []ProbeTool{}}
	if wantTools {
		// tools holds every listed tool; err reports the list failure.
		tools, err := fetchAllTools(callCtx, res.session)
		if err != nil {
			run.end(stepList, err)
			return ProbeResult{}, fail(res.statuses.wrap(err))
		}
		// t holds one listed tool.
		for _, t := range tools {
			out.Tools = append(out.Tools, ProbeTool{Name: toolName(t), Description: strings.TrimSpace(t.Description)})
		}
	}
	if wantPrompts {
		// prompts holds every listed prompt; err reports the list failure.
		prompts, err := fetchAllPrompts(callCtx, res.session)
		if err != nil {
			run.end(stepList, err)
			return ProbeResult{}, fail(res.statuses.wrap(err))
		}
		out.Prompts = len(prompts)
	}
	if wantResources {
		// resources holds every listed resource; err reports the list failure.
		resources, err := fetchAllResources(callCtx, res.session)
		if err != nil {
			run.end(stepList, err)
			return ProbeResult{}, fail(res.statuses.wrap(err))
		}
		out.Resources = len(resources)
	}
	run.end(stepList, nil)
	return out, nil
}
