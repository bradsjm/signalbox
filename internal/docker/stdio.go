package docker

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

// StdioContainer is a running stdio MCP container on the attach stream.
type StdioContainer struct {
	// ID is the container ID.
	ID string
	// Name is the container name.
	Name string
	// Stdout carries demultiplexed container stdout.
	Stdout io.ReadCloser
	// Stdin carries container stdin; Close half-closes it.
	Stdin io.WriteCloser
	// Logs holds demultiplexed container stderr lines.
	Logs *LogRing
	// Done closes when the attach stream ends.
	Done <-chan struct{}
	// stop removes the container from the daemon.
	stop func(ctx context.Context) error
	// untrack removes the container from StopAll tracking.
	untrack func()
	// stopMu serializes Stop and records success for idempotence.
	stopMu sync.Mutex
	// stopped is true after a successful Stop.
	stopped bool
}

// stdinHalfCloser adapts the hijacked attach connection so Close ends stdin.
type stdinHalfCloser struct {
	// hr is the hijacked attach response.
	hr client.HijackedResponse
}

// Write sends bytes to the container stdin.
func (h stdinHalfCloser) Write(p []byte) (int, error) { return h.hr.Conn.Write(p) }

// Close half-closes the connection, which signals EOF on container stdin.
func (h stdinHalfCloser) Close() error { return h.hr.CloseWrite() }

// StartStdio runs the spike-1 flow: remove, create, attach, start, demux.
func (r *Runtime) StartStdio(ctx context.Context, spec ContainerSpec) (*StdioContainer, error) {
	// specErr reports a policy validation failure for the input spec.
	if specErr := Validate(spec); specErr != nil {
		return nil, specErr
	}
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return nil, fmt.Errorf("docker: not connected")
	}
	// name holds the container name for create and force-remove.
	name := containerName(spec)
	// cfg, hostCfg hold the create arguments for a stdio container.
	// buildErr reports a spec translation failure.
	cfg, hostCfg, buildErr := r.buildCreate(spec, true)
	if buildErr != nil {
		return nil, buildErr
	}
	// volErr reports the labeled cache volume create failure.
	if volErr := r.ensureCacheVolume(ctx, cli, spec); volErr != nil {
		return nil, volErr
	}
	_, _ = cli.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	// created holds the new container ID.
	// createErr reports the daemon create failure.
	created, createErr := cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: name, Config: cfg, HostConfig: hostCfg,
	})
	if createErr != nil {
		// A cancelled create can still have made the container on the daemon.
		r.discardContainer(ctx, cli, name, "")
		return nil, fmt.Errorf("docker: create %q: %w", name, createErr)
	}
	if r.preStartHook != nil {
		// hookErr reports the test hook failure before attach.
		if hookErr := r.preStartHook(ctx, cli, created.ID); hookErr != nil {
			r.discardContainer(ctx, cli, created.ID, "")
			return nil, hookErr
		}
	}
	// att is the hijacked attach connection opened before start.
	// attachErr reports the daemon attach failure.
	att, attachErr := cli.ContainerAttach(ctx, created.ID, client.ContainerAttachOptions{
		Stream: true, Stdin: true, Stdout: true, Stderr: true,
	})
	if attachErr != nil {
		r.discardContainer(ctx, cli, created.ID, "")
		return nil, fmt.Errorf("docker: attach %q: %w", name, attachErr)
	}
	// startErr reports the daemon start failure.
	if _, startErr := cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); startErr != nil {
		att.HijackedResponse.Close()
		r.discardContainer(ctx, cli, created.ID, "")
		return nil, fmt.Errorf("docker: start %q: %w", name, startErr)
	}
	// logs holds demultiplexed stderr lines.
	logs := NewLogRing()
	// stdoutR carries demultiplexed stdout to the MCP client.
	// stdoutW receives demultiplexed stdout from the attach stream.
	stdoutR, stdoutW := io.Pipe()
	// done closes when the attach stream ends.
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer stdoutW.Close()
		defer att.HijackedResponse.Close()
		// stderrW forwards stderr lines into the ring buffer.
		stderrW := &logLineWriter{logs: logs}
		_, _ = stdcopy.StdCopy(stdoutW, stderrW, att.HijackedResponse.Reader)
	}()
	// c holds the running stdio container handle.
	c := &StdioContainer{
		ID: created.ID, Name: name,
		Stdout: stdoutR,
		Stdin:  stdinHalfCloser{hr: att.HijackedResponse},
		Logs:   logs,
		Done:   done,
		stop:   func(stopCtx context.Context) error { return r.stopContainer(stopCtx, created.ID) },
	}
	c.untrack = r.track(created.ID, func(stopCtx context.Context) error { return c.Stop(stopCtx) })
	return c, nil
}

// Stop stops the container with a 10 s grace period, then removes it.
// A failed Stop leaves tracking in place so a later Stop retries.
func (c *StdioContainer) Stop(ctx context.Context) error {
	// stopMu serializes Stop and records success for idempotence.
	c.stopMu.Lock()
	defer c.stopMu.Unlock()
	if c.stopped {
		return nil
	}
	// stopErr reports the daemon stop and remove outcome.
	if stopErr := c.stop(ctx); stopErr != nil {
		return stopErr
	}
	_ = c.Stdout.Close()
	_ = c.Stdin.Close()
	c.stopped = true
	if c.untrack != nil {
		c.untrack()
		c.untrack = nil
	}
	return nil
}

// logLineWriter splits a byte stream into lines for the ring buffer.
type logLineWriter struct {
	// logs receives completed lines.
	logs *LogRing
	// buf holds a partial trailing line.
	buf strings.Builder
}

// Write buffers p and pushes completed lines into the ring.
func (w *logLineWriter) Write(p []byte) (int, error) {
	pushLines(w.logs, &w.buf, string(p))
	return len(p), nil
}

// pushLines appends text to the partial line buffer and pushes completed lines.
func pushLines(logs *LogRing, buf *strings.Builder, text string) {
	// chunk holds the new text joined with any partial line.
	chunk := buf.String() + text
	buf.Reset()
	// lines holds the split lines; the last may be partial.
	lines := strings.Split(chunk, "\n")
	// line holds one complete line for the ring buffer.
	for _, line := range lines[:len(lines)-1] {
		logs.Push(strings.TrimSuffix(line, "\r"))
	}
	buf.WriteString(lines[len(lines)-1])
}
