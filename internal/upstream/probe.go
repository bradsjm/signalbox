// One-off server test for the wizard: dials a spec without storing it,
// lists its capabilities, and always tears the connection down.
package upstream

import (
	"context"
	"encoding/json"
	"strings"
	"time"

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
	// Tools lists the tools of the server.
	Tools []ProbeTool
	// Prompts counts the prompts of the server.
	Prompts int
	// Resources counts the resources of the server.
	Resources int
}

// ProbeError is a failed test with the step that failed.
type ProbeError struct {
	// Step is the step that failed.
	Step string
	// Reason is the compacted failure text.
	Reason string
	// StderrTail holds the last container log lines, empty without a container.
	StderrTail string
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
		return &ProbeError{Step: run.failedStep, Reason: compactError(err), StderrTail: tail}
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
	out := ProbeResult{Era: res.era, ProtocolVersion: res.protocolVersion, ServerInfo: json.RawMessage(res.serverInfo), Tools: []ProbeTool{}}
	if wantTools {
		// tools holds every listed tool; err reports the list failure.
		tools, err := fetchAllTools(callCtx, res.session)
		if err != nil {
			run.end(stepList, err)
			return ProbeResult{}, fail(err)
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
			return ProbeResult{}, fail(err)
		}
		out.Prompts = len(prompts)
	}
	if wantResources {
		// resources holds every listed resource; err reports the list failure.
		resources, err := fetchAllResources(callCtx, res.session)
		if err != nil {
			run.end(stepList, err)
			return ProbeResult{}, fail(err)
		}
		out.Resources = len(resources)
	}
	run.end(stepList, nil)
	return out, nil
}
