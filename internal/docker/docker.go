// Package docker owns the Signalbox container runtime: Docker mode
// detection, the engine client with retrying connect, the container spec
// and policy, stdio and HTTP container lifecycles, image pulls, the log
// ring buffer, and orphan reconciliation. It imports no other internal
// package.
package docker

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

// Label keys and values applied to every Docker object the gateway owns.
const (
	// LabelManaged marks objects owned by the gateway.
	LabelManaged = "dev.signalbox.managed"
	// LabelInstall holds the store install ID that owns the object.
	LabelInstall = "dev.signalbox.install"
	// LabelServer holds the server slug that owns a container.
	LabelServer = "dev.signalbox.server"
	// LabelRevision holds the server configuration revision of a container.
	LabelRevision = "dev.signalbox.revision"
	// LabelRole marks test containers for timed sweeping.
	LabelRole = "dev.signalbox.role"
	// LabelValueTrue is the managed label value.
	LabelValueTrue = "true"
	// LabelValueTest is the role label value for wizard test containers.
	LabelValueTest = "test"
)

// Mode selects how the gateway reaches the Docker daemon.
type Mode string

// Docker modes from TDS section 4.2.
const (
	// ModeNone means no Docker is configured; only remote servers run.
	ModeNone Mode = "none"
	// ModeSocket means a local unix socket with full daemon access.
	ModeSocket Mode = "socket"
	// ModeSocketProxy means a filtered TCP proxy without TLS.
	ModeSocketProxy Mode = "socket-proxy"
	// ModeDind means a Docker-in-Docker sidecar daemon over TLS TCP.
	ModeDind Mode = "dind"
)

// DetectMode reads the Docker mode from the environment.
func DetectMode() Mode {
	// host holds the raw DOCKER_HOST value for scheme inspection.
	host := strings.TrimSpace(os.Getenv("DOCKER_HOST"))
	if host == "" {
		// statErr reports whether the default socket path exists.
		if _, statErr := os.Stat("/var/run/docker.sock"); statErr == nil {
			return ModeSocket
		}
		return ModeNone
	}
	if strings.HasPrefix(host, "unix://") {
		return ModeSocket
	}
	if strings.TrimSpace(os.Getenv("DOCKER_TLS_VERIFY")) != "" {
		return ModeDind
	}
	return ModeSocketProxy
}

// Status is a point-in-time snapshot of the runtime connection state.
type Status struct {
	// Mode is the detected Docker mode.
	Mode Mode
	// EngineVersion is the daemon version, empty until connected.
	EngineVersion string
	// APIVersion is the negotiated API version, empty until connected.
	APIVersion string
	// Connected is true after a successful ping.
	Connected bool
	// LastErr is the most recent connection failure, if any.
	LastErr error
}

// Runtime owns the Docker engine client and every container it starts.
type Runtime struct {
	// installID scopes labels and reconciliation to this gateway.
	installID string
	// mode is the detected Docker mode.
	mode Mode
	// mu guards the client, status fields, and tracked containers.
	mu sync.Mutex
	// cli is the engine client, nil until Connect succeeds.
	cli *client.Client
	// engineVersion holds the daemon version after connect.
	engineVersion string
	// apiVersion holds the negotiated API version after connect.
	apiVersion string
	// connected is true after a successful ping.
	connected bool
	// lastErr holds the most recent connection failure.
	lastErr error
	// tracked holds containers started by this Runtime for StopAll.
	tracked map[string]*trackedContainer
	// bgCtx carries the runtime-owned context for background log pumps.
	bgCtx context.Context
	// bgCancel stops all runtime-owned background work.
	bgCancel context.CancelFunc
	// preStartHook copies fixture content into a container before start in tests.
	preStartHook func(ctx context.Context, cli *client.Client, containerID string) error
	// afterTrack runs right after a container is published to tracked; tests
	// use it to call StopAll at that boundary. Nil in production.
	afterTrack func()
}

// trackedContainer records a container Stop can remove from tracking.
type trackedContainer struct {
	// id is the container ID.
	id string
	// stop removes the container.
	stop func(ctx context.Context) error
}

// New creates a Runtime for one gateway installation.
func New(installID string) *Runtime {
	// bgCtx carries the runtime-owned context for background log pumps.
	// bgCancel stops all runtime-owned background work.
	bgCtx, bgCancel := context.WithCancel(context.Background())
	return &Runtime{
		installID: installID,
		mode:      DetectMode(),
		tracked:   map[string]*trackedContainer{},
		bgCtx:     bgCtx,
		bgCancel:  bgCancel,
	}
}

// Mode returns the detected Docker mode.
func (r *Runtime) Mode() Mode {
	return r.mode
}

// Status returns a snapshot of the runtime connection state.
func (r *Runtime) Status() Status {
	// mu guards the status field read.
	r.mu.Lock()
	defer r.mu.Unlock()
	return Status{
		Mode:          r.mode,
		EngineVersion: r.engineVersion,
		APIVersion:    r.apiVersion,
		Connected:     r.connected,
		LastErr:       r.lastErr,
	}
}

// Close releases the engine client resources and stops background work.
func (r *Runtime) Close() error {
	r.bgCancel()
	// mu guards the client pointer swap.
	r.mu.Lock()
	// cli holds the engine client to close outside the lock.
	cli := r.cli
	r.cli = nil
	r.connected = false
	r.mu.Unlock()
	if cli != nil {
		return cli.Close()
	}
	return nil
}

// Connect creates the engine client and retries _ping with backoff until it
// succeeds or ctx ends. Backoff starts at 1 s and doubles to a 30 s cap.
func (r *Runtime) Connect(ctx context.Context) error {
	// cli is the engine client configured from the environment.
	// cliErr reports a client construction failure.
	cli, cliErr := client.New(client.FromEnv)
	if cliErr != nil {
		// mu guards the first failure report.
		r.mu.Lock()
		r.lastErr = cliErr
		r.mu.Unlock()
		return cliErr
	}
	// backoff spaces connection retries between 1 s and 30 s.
	backoff := time.Second
	for {
		// ping carries the negotiated API version on success.
		// pingErr reports the ping failure for the backoff wait.
		ping, pingErr := cli.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true})
		if pingErr == nil {
			// ver holds daemon facts for the status bar.
			// verErr reports a version fetch failure after a good ping.
			ver, verErr := cli.ServerVersion(ctx, client.ServerVersionOptions{})
			// mu guards the connected state write.
			r.mu.Lock()
			r.cli = cli
			r.apiVersion = ping.APIVersion
			if verErr == nil {
				r.engineVersion = ver.Version
			}
			r.connected = true
			r.lastErr = nil
			r.mu.Unlock()
			return nil
		}
		// mu guards the failure state write.
		r.mu.Lock()
		r.lastErr = pingErr
		r.mu.Unlock()
		// timer bounds the wait before the next ping attempt.
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = cli.Close()
			return ctx.Err()
		case <-timer.C:
		}
		// backoff doubles toward the 30 s cap for the next attempt.
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

// ErrNotConnected reports a container operation before the runtime connected
// to the Docker daemon.
var ErrNotConnected = errors.New("docker: not connected")

// Unavailable reports whether err comes from a Docker daemon that is not
// connected or not reachable, rather than from the container or its image.
func Unavailable(err error) bool {
	return errors.Is(err, ErrNotConnected) || client.IsErrConnectionFailed(err)
}

// client returns the connected engine client or false when not connected.
func (r *Runtime) client() (*client.Client, bool) {
	// mu guards the client pointer read.
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cli == nil || !r.connected {
		return nil, false
	}
	return r.cli, true
}

// SetPreStartHook installs a test hook that copies fixture content into a
// container between create and start. Call it before Connect and Start;
// production code leaves the hook unset.
func (r *Runtime) SetPreStartHook(hook func(ctx context.Context, cli *client.Client, containerID string) error) {
	r.preStartHook = hook
}

// track records a container for StopAll. Callers set any per-container state
// StopAll reads, such as untrack, before calling it.
func (r *Runtime) track(id string, stop func(ctx context.Context) error) {
	// mu guards the tracked map write.
	r.mu.Lock()
	r.tracked[id] = &trackedContainer{id: id, stop: stop}
	// hook is the test hook captured under mu.
	hook := r.afterTrack
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
}

// untrack removes a container from StopAll tracking.
func (r *Runtime) untrack(id string) {
	// mu guards the tracked map delete.
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tracked, id)
}
