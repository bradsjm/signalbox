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
	// stopOnce makes Stop idempotent.
	stopOnce sync.Once
	// stopErr holds the first Stop outcome.
	stopErr error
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
	if err := Validate(spec); err != nil {
		return nil, err
	}
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return nil, fmt.Errorf("docker: not connected")
	}
	// name holds the container name for create and force-remove.
	name := containerName(spec)
	// cfg, hostCfg hold the create arguments for a stdio container.
	cfg, hostCfg, _, err := r.buildCreate(spec, true, name)
	if err != nil {
		return nil, err
	}
	_, _ = cli.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	// created holds the new container ID.
	created, cerr := cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: name, Config: cfg, HostConfig: hostCfg,
	})
	if cerr != nil {
		return nil, fmt.Errorf("docker: create %q: %w", name, cerr)
	}
	if r.preStartHook != nil {
		if err := r.preStartHook(ctx, cli, created.ID); err != nil {
			_, _ = cli.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
			return nil, err
		}
	}
	// att is the hijacked attach connection opened before start.
	att, err := cli.ContainerAttach(ctx, created.ID, client.ContainerAttachOptions{
		Stream: true, Stdin: true, Stdout: true, Stderr: true,
	})
	if err != nil {
		_, _ = cli.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
		return nil, fmt.Errorf("docker: attach %q: %w", name, err)
	}
	if _, err := cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		att.HijackedResponse.Close()
		_, _ = cli.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
		return nil, fmt.Errorf("docker: start %q: %w", name, err)
	}
	// logs holds demultiplexed stderr lines.
	logs := NewLogRing()
	// stdoutR carries demultiplexed stdout to the MCP client.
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
func (c *StdioContainer) Stop(ctx context.Context) error {
	c.stopOnce.Do(func() {
		if c.stop != nil {
			c.stopErr = c.stop(ctx)
		}
		_ = c.Stdout.Close()
		_ = c.Stdin.Close()
		if c.untrack != nil {
			c.untrack()
		}
	})
	return c.stopErr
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
	for _, line := range lines[:len(lines)-1] {
		logs.Push(strings.TrimSuffix(line, "\r"))
	}
	buf.WriteString(lines[len(lines)-1])
}
