package docker

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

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
	// finishStop reports the stop outcome to the runtime.
	finishStop func(error)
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
		return nil, ErrNotConnected
	}
	// name holds the container name for create and force-remove.
	name := r.containerName(spec)
	// The orphan sweep skips this container until trackStdio ran.
	defer r.beginStart(name)()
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
	// A cancelled operation must not remove or create a container by name: a replacement may own the name.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	_, _ = cli.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	// The context can end during the remove; skip the create then.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	// created holds the new container ID.
	// createErr reports the daemon create failure.
	created, createErr := cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: name, Config: cfg, HostConfig: hostCfg,
	})
	if createErr != nil {
		// A create cancelled mid-call can still have made the container; its ID is unknown, so remove it by name.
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
		// A last stderr line without a newline still belongs in the ring.
		stderrW.flush()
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
	r.trackStdio(c)
	return c, nil
}

// trackStdio registers the stop callback before publishing c to StopAll.
func (r *Runtime) trackStdio(c *StdioContainer) {
	c.finishStop = func(err error) { r.finishStop(c.ID, err) }
	r.track(c.ID, c.Stop)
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
	stopErr := c.stop(ctx)
	// Release the attach stream even on failure. A sweep retries by ID
	// and cannot close the pipes on this handle.
	_ = c.Stdout.Close()
	_ = c.Stdin.Close()
	c.stopped = stopErr == nil
	if c.finishStop != nil {
		c.finishStop(stopErr)
	}
	return stopErr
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

// flush pushes a partial trailing line, which the stream ended without a
// newline for, into the ring.
func (w *logLineWriter) flush() {
	if w.buf.Len() == 0 {
		return
	}
	w.logs.Push(strings.TrimSuffix(w.buf.String(), "\r"))
	w.buf.Reset()
}

// maxLogLineBytes caps one ring line and the partial line buffer.
const maxLogLineBytes = 4096

// pushLines appends text to the partial line buffer and pushes completed lines.
// A line longer than maxLogLineBytes is split at rune starts into ring lines
// of at most maxLogLineBytes bytes, so buf never grows past that cap.
func pushLines(logs *LogRing, buf *strings.Builder, text string) {
	for len(text) > 0 {
		// nl holds the index of the next newline, or -1.
		nl := strings.IndexByte(text, '\n')
		// seg holds the text up to the newline, or all remaining text.
		seg := text
		if nl >= 0 {
			seg = text[:nl]
		}
		text = text[len(seg):]
		// Move seg into buf, flushing full lines at the cap.
		for len(seg) > 0 {
			// room holds the bytes that fit before the cap.
			room := maxLogLineBytes - buf.Len()
			if len(seg) <= room {
				buf.WriteString(seg)
				break
			}
			// cut holds the largest rune-aligned prefix of seg that fits.
			cut := room
			for cut > 0 && !utf8.RuneStart(seg[cut]) {
				cut--
			}
			if cut == 0 && buf.Len() == 0 {
				// Invalid UTF-8 without a rune start: cut at the cap to make progress.
				cut = room
			}
			buf.WriteString(seg[:cut])
			logs.Push(buf.String())
			buf.Reset()
			seg = seg[cut:]
		}
		if nl < 0 {
			return
		}
		text = text[1:]
		logs.Push(strings.TrimSuffix(buf.String(), "\r"))
		buf.Reset()
	}
}
