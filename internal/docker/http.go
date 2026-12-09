package docker

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// HTTPContainer is a running HTTP MCP container on its own bridge network.
type HTTPContainer struct {
	// ID is the container ID.
	ID string
	// Name is the container name.
	Name string
	// URL is the base URL without path for the MCP endpoint.
	URL string
	// Logs holds stdout and stderr lines from the container log stream.
	Logs *LogRing
	// Done closes when the log stream ends.
	Done <-chan struct{}
	// stop removes the container and its network from the daemon.
	stop func(ctx context.Context) error
	// untrack removes the container from StopAll tracking.
	untrack func()
	// logsCancel stops the runtime-owned log pump for this container.
	logsCancel context.CancelFunc
	// stopMu serializes Stop and records success for idempotence.
	stopMu sync.Mutex
	// stopped is true after a successful Stop.
	stopped bool
}

// networkName returns the bridge network name for a server slug. It carries
// the install tag, so another installation on the daemon has its own network.
func (r *Runtime) networkName(slug string) string {
	return "sb-net-" + r.installTag() + "-" + slug
}

// baseURL builds the http base URL of host and port; JoinHostPort brackets an
// IPv6 host.
func baseURL(host, port string) string {
	return "http://" + net.JoinHostPort(host, port)
}

// StartHTTP creates the server network, runs the container on it, and
// resolves the reachable base URL for the current Docker mode.
func (r *Runtime) StartHTTP(ctx context.Context, spec ContainerSpec) (*HTTPContainer, error) {
	// specErr reports a policy validation failure for the input spec.
	if specErr := Validate(spec); specErr != nil {
		return nil, specErr
	}
	if spec.HTTPPort == 0 {
		return nil, fmt.Errorf("%w: stdio spec cannot start HTTP", ErrHTTPNoNetwork)
	}
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return nil, ErrNotConnected
	}
	// name holds the container name for create and force-remove.
	name := r.containerName(spec)
	// netName holds the dedicated bridge network for this server.
	netName := r.networkName(spec.Slug)
	// The sweeps skip this container and network until trackHTTP ran.
	defer r.beginStart(name, netName)()
	// netErr reports the bridge network setup failure.
	if netErr := r.ensureNetwork(ctx, netName, spec); netErr != nil {
		return nil, netErr
	}
	// cfg, hostCfg hold the create arguments for an HTTP container.
	// buildErr reports a spec translation failure.
	cfg, hostCfg, buildErr := r.buildCreate(spec, false)
	if buildErr != nil {
		return nil, buildErr
	}
	// volErr reports the labeled cache volume create failure.
	if volErr := r.ensureCacheVolume(ctx, cli, spec); volErr != nil {
		return nil, volErr
	}
	if r.mode == ModeDind {
		// port holds the container port published on an ephemeral host port.
		// portErr reports an unparsable validated port, unreachable in practice.
		port, portErr := network.ParsePort(fmt.Sprintf("%d/tcp", spec.HTTPPort))
		if portErr != nil {
			return nil, fmt.Errorf("%w: port %d", ErrHTTPNoNetwork, spec.HTTPPort)
		}
		hostCfg.PortBindings = network.PortMap{port: {{HostPort: ""}}}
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
		NetworkingConfig: &network.NetworkingConfig{
			EndpointsConfig: map[string]*network.EndpointSettings{netName: {}},
		},
	})
	if createErr != nil {
		// A create cancelled mid-call can still have made the container; its ID is unknown, so remove it by name.
		r.discardContainer(ctx, cli, name, netName)
		return nil, fmt.Errorf("docker: create %q: %w", name, createErr)
	}
	if r.preStartHook != nil {
		// hookErr reports the test hook failure before start.
		if hookErr := r.preStartHook(ctx, cli, created.ID); hookErr != nil {
			r.discardContainer(ctx, cli, created.ID, netName)
			return nil, hookErr
		}
	}
	// startErr reports the daemon start failure.
	if _, startErr := cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); startErr != nil {
		r.discardContainer(ctx, cli, created.ID, netName)
		return nil, fmt.Errorf("docker: start %q: %w", name, startErr)
	}
	// logs holds stdout and stderr lines from the log stream.
	logs := NewLogRing()
	// done closes when the log stream ends.
	done := make(chan struct{})
	// logCtx carries the runtime-owned log pump context for this container.
	// logsCancel stops the log pump when this container stops.
	logCtx, logsCancel := context.WithCancel(r.bgCtx)
	go r.followLogs(logCtx, created.ID, logs, done)
	// baseURL holds the reachable container URL for the current mode.
	// urlErr reports the URL resolution failure for the current mode.
	baseURL, urlErr := r.httpURL(ctx, created.ID, name, netName, spec.HTTPPort)
	if urlErr != nil {
		logsCancel()
		r.discardContainer(ctx, cli, created.ID, netName)
		return nil, urlErr
	}
	// c holds the running HTTP container handle.
	c := &HTTPContainer{
		ID: created.ID, Name: name, URL: baseURL,
		Logs:       logs,
		Done:       done,
		stop:       func(stopCtx context.Context) error { return r.stopHTTP(stopCtx, created.ID, netName) },
		logsCancel: logsCancel,
	}
	r.trackHTTP(c)
	return c, nil
}

// trackHTTP sets c.untrack, then publishes c to StopAll tracking, so StopAll
// never sees a tracked container with a nil untrack.
func (r *Runtime) trackHTTP(c *HTTPContainer) {
	c.untrack = func() { r.untrack(c.ID) }
	r.track(c.ID, c.Stop)
}

// Stop stops the container and removes its network when unused.
// A failed Stop leaves tracking in place so a later Stop retries.
func (c *HTTPContainer) Stop(ctx context.Context) error {
	// stopMu serializes Stop and records success for idempotence.
	c.stopMu.Lock()
	defer c.stopMu.Unlock()
	if c.stopped {
		return nil
	}
	if c.logsCancel != nil {
		c.logsCancel()
	}
	// stopErr reports the daemon stop and network cleanup outcome.
	if stopErr := c.stop(ctx); stopErr != nil {
		return stopErr
	}
	c.stopped = true
	if c.untrack != nil {
		c.untrack()
		c.untrack = nil
	}
	return nil
}

// ensureNetwork creates the bridge network when it is not present.
func (r *Runtime) ensureNetwork(ctx context.Context, netName string, spec ContainerSpec) error {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return ErrNotConnected
	}
	// inspectErr reports whether the network is already present.
	if _, inspectErr := cli.NetworkInspect(ctx, netName, client.NetworkInspectOptions{}); inspectErr == nil {
		return nil
	}
	// createErr reports the daemon network create failure.
	_, createErr := cli.NetworkCreate(ctx, netName, client.NetworkCreateOptions{
		Driver: "bridge",
		Labels: map[string]string{
			LabelManaged: LabelValueTrue,
			LabelInstall: r.installID,
			LabelServer:  spec.Slug,
		},
	})
	if createErr != nil && !errdefs.IsConflict(createErr) {
		return fmt.Errorf("docker: create network %q: %w", netName, createErr)
	}
	return nil
}

// httpURL resolves the reachable base URL for an HTTP container.
func (r *Runtime) httpURL(ctx context.Context, id string, name string, netName string, port int) (string, error) {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return "", ErrNotConnected
	}
	if r.mode == ModeDind {
		// insp holds the container details with the published port mapping.
		// inspectErr reports the daemon inspect failure for the port lookup.
		insp, inspectErr := cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if inspectErr != nil {
			return "", fmt.Errorf("docker: inspect %q: %w", name, inspectErr)
		}
		// want holds the container port for the published port lookup.
		// portErr reports an unparsable validated port, unreachable in practice.
		want, portErr := network.ParsePort(fmt.Sprintf("%d/tcp", port))
		if portErr != nil {
			return "", fmt.Errorf("%w: port %d", ErrHTTPNoNetwork, port)
		}
		// bindings holds the published host ports for the container port.
		bindings := insp.Container.NetworkSettings.Ports[want]
		if len(bindings) == 0 || bindings[0].HostPort == "" {
			return "", fmt.Errorf("docker: no published port for %q", name)
		}
		// host holds the dind daemon host from DOCKER_HOST.
		// hostErr reports a missing or malformed DOCKER_HOST value.
		host, hostErr := dockerHost()
		if hostErr != nil {
			return "", hostErr
		}
		return baseURL(host, bindings[0].HostPort), nil
	}
	// ownID holds the gateway container ID when it runs in a container.
	// ownErr reports the gateway self-inspect failure outside a container.
	ownID, ownErr := r.ownContainerID(ctx)
	if ownErr == nil && ownID != "" {
		// connectErr reports the gateway network attachment failure.
		if connectErr := r.connectOnce(ctx, netName, ownID); connectErr != nil {
			return "", connectErr
		}
		return baseURL(name, strconv.Itoa(port)), nil
	}
	// insp holds the container details with its network IP address.
	// inspectErr reports the daemon inspect failure for the IP lookup.
	insp, inspectErr := cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if inspectErr != nil {
		return "", fmt.Errorf("docker: inspect %q: %w", name, inspectErr)
	}
	// ep holds the endpoint settings on the server network.
	ep := insp.Container.NetworkSettings.Networks[netName]
	if ep == nil || !ep.IPAddress.IsValid() {
		return "", fmt.Errorf("docker: no IP address for %q on %q", name, netName)
	}
	return baseURL(ep.IPAddress.String(), strconv.Itoa(port)), nil
}

// ownContainerID returns the gateway container ID when running in a container.
func (r *Runtime) ownContainerID(ctx context.Context) (string, error) {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return "", ErrNotConnected
	}
	// hostname holds the gateway hostname, which is the short container ID.
	// hostnameErr reports the hostname lookup failure.
	hostname, hostnameErr := os.Hostname()
	if hostnameErr != nil {
		return "", hostnameErr
	}
	// insp holds the gateway container details when it runs in a container.
	// inspectErr reports the daemon inspect failure outside a container.
	insp, inspectErr := cli.ContainerInspect(ctx, hostname, client.ContainerInspectOptions{})
	if inspectErr != nil {
		return "", inspectErr
	}
	return insp.Container.ID, nil
}

// connectOnce attaches the gateway container to the server network once.
func (r *Runtime) connectOnce(ctx context.Context, netName string, ownID string) error {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return ErrNotConnected
	}
	// insp holds the network details for the membership check.
	// inspectErr reports the daemon network inspect failure.
	insp, inspectErr := cli.NetworkInspect(ctx, netName, client.NetworkInspectOptions{})
	if inspectErr != nil {
		return fmt.Errorf("docker: inspect network %q: %w", netName, inspectErr)
	}
	// id holds one attached container ID for the membership check.
	for id := range insp.Network.Containers {
		if id == ownID {
			return nil
		}
	}
	// connectErr reports the gateway network attachment failure.
	if _, connectErr := cli.NetworkConnect(ctx, netName, client.NetworkConnectOptions{Container: ownID}); connectErr != nil && !errdefs.IsConflict(connectErr) {
		return fmt.Errorf("docker: connect gateway to %q: %w", netName, connectErr)
	}
	return nil
}

// dockerHost returns the DOCKER_HOST hostname for dind URL building.
func dockerHost() (string, error) {
	// raw holds the raw DOCKER_HOST value.
	raw := strings.TrimSpace(os.Getenv("DOCKER_HOST"))
	if raw == "" {
		return "", fmt.Errorf("docker: DOCKER_HOST is not set for dind mode")
	}
	// u holds the parsed daemon address.
	// urlErr reports a malformed DOCKER_HOST value.
	u, urlErr := url.Parse(raw)
	if urlErr != nil || u.Hostname() == "" {
		return "", fmt.Errorf("docker: invalid DOCKER_HOST %q", raw)
	}
	return u.Hostname(), nil
}

// logReconnectDelay spaces log stream reopen attempts after a stream ends
// while the container still runs. Tests shorten it.
var logReconnectDelay = time.Second

// followLogs streams container logs into the ring until ctx ends or the
// container stops running. A TCP proxy in front of the daemon can cut idle streams,
// so a stream that ends while the container runs is reopened from the
// disconnect time. The context is runtime-owned per container and cancelled
// by Stop.
func (r *Runtime) followLogs(ctx context.Context, id string, logs *LogRing, done chan struct{}) {
	defer close(done)
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return
	}
	// opts holds the log stream options; the first open replays recent lines.
	opts := client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Follow: true, Tail: "100"}
	for {
		copyLogs(ctx, cli, id, logs, opts)
		if ctx.Err() != nil {
			return
		}
		// now marks the disconnect time: the next stream starts here with every later line.
		now := time.Now()
		opts.Since = fmt.Sprintf("%d.%09d", now.Unix(), now.Nanosecond())
		opts.Tail = "all"
		// info holds the container state; a removed or stopped container ends the pump.
		info, inspectErr := cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if inspectErr != nil || !info.Container.State.Running {
			return
		}
		// timer spaces reconnect attempts and ends with ctx.
		timer := time.NewTimer(logReconnectDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// copyLogs opens one log stream and copies it into the ring until it ends.
// A failure to open the stream ends the call like a stream that ended.
func copyLogs(ctx context.Context, cli *client.Client, id string, logs *LogRing, opts client.ContainerLogsOptions) {
	// body carries the multiplexed log stream.
	// logsErr reports the daemon log stream failure.
	body, logsErr := cli.ContainerLogs(ctx, id, opts)
	if logsErr != nil {
		return
	}
	defer body.Close()
	// outW forwards stdout lines into the ring buffer.
	outW := &logLineWriter{logs: logs}
	// errW forwards stderr lines into the ring buffer.
	errW := &logLineWriter{logs: logs}
	_, _ = stdcopy.StdCopy(outW, errW, body)
	// A last line without a newline still belongs in the ring.
	outW.flush()
	errW.flush()
}

// discardTimeout bounds the cleanup of one container that failed to start.
const discardTimeout = 10 * time.Second

// discardContainer force-removes a container that failed to start and, for
// an HTTP container, removes its network when nothing else uses it. It runs
// on a context detached from ctx, because the failure is often the
// cancellation of ctx itself and a cancelled context would leave the
// container behind. A cleanup failure is dropped: the periodic sweep retries.
func (r *Runtime) discardContainer(ctx context.Context, cli *client.Client, idOrName, netName string) {
	// cleanCtx outlives a cancelled ctx and is bounded by discardTimeout.
	cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), discardTimeout)
	defer cancel()
	_, _ = cli.ContainerRemove(cleanCtx, idOrName, client.ContainerRemoveOptions{Force: true})
	if netName != "" {
		// ownID holds the gateway container ID, empty outside a container.
		ownID, _ := r.ownContainerID(cleanCtx)
		_, _ = removeNetworkIfOnlySelf(cleanCtx, cli, netName, ownID)
	}
}

// stopHTTP stops a container, disconnects the gateway, and removes the
// network when no container besides the gateway uses it.
func (r *Runtime) stopHTTP(ctx context.Context, id string, netName string) error {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return ErrNotConnected
	}
	// stopErr reports the container stop and remove failure.
	if stopErr := r.stopContainer(ctx, id); stopErr != nil {
		return stopErr
	}
	// ownID holds the gateway container ID, empty outside a container.
	ownID, _ := r.ownContainerID(ctx)
	// netErr reports the network removal failure; the removed flag is unused here.
	_, netErr := removeNetworkIfOnlySelf(ctx, cli, netName, ownID)
	return netErr
}

// removeNetworkIfOnlySelf removes a network when no container other than the
// gateway uses it. It inspects first, so a live server that shares the network
// keeps its gateway connection, and it disconnects the gateway before removal,
// because Docker refuses to remove a network that still has a member.
// It reports whether it removed the network.
func removeNetworkIfOnlySelf(ctx context.Context, cli *client.Client, netName, ownID string) (bool, error) {
	// insp holds the network details for the membership check.
	// inspectErr reports the daemon network inspect failure.
	insp, inspectErr := cli.NetworkInspect(ctx, netName, client.NetworkInspectOptions{})
	if inspectErr != nil {
		if errdefs.IsNotFound(inspectErr) {
			return false, nil
		}
		return false, fmt.Errorf("docker: inspect network %q: %w", netName, inspectErr)
	}
	if !networkOnlySelf(insp.Network.Containers, ownID) {
		return false, nil
	}
	// selfMember reports whether the gateway container is still attached.
	_, selfMember := insp.Network.Containers[ownID]
	if ownID != "" && selfMember {
		// disconnectErr reports the gateway self-disconnect failure.
		if _, disconnectErr := cli.NetworkDisconnect(ctx, netName, client.NetworkDisconnectOptions{Container: ownID, Force: true}); disconnectErr != nil && !errdefs.IsNotFound(disconnectErr) {
			return false, fmt.Errorf("docker: disconnect gateway from %q: %w", netName, disconnectErr)
		}
	}
	// removeErr reports the empty network removal failure.
	if _, removeErr := cli.NetworkRemove(ctx, netName, client.NetworkRemoveOptions{}); removeErr != nil && !errdefs.IsNotFound(removeErr) {
		return false, fmt.Errorf("docker: remove network %q: %w", netName, removeErr)
	}
	return true, nil
}

// stopContainer stops one container with a 10 s grace period, then removes it.
func (r *Runtime) stopContainer(ctx context.Context, id string) error {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return ErrNotConnected
	}
	_, _ = cli.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: new(stopGraceSeconds)})
	// removeCtx gives the remove its own budget, as the stop may have used up ctx.
	removeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), discardTimeout)
	defer cancel()
	// removeErr reports the force-remove failure after the stop attempt.
	if _, removeErr := cli.ContainerRemove(removeCtx, id, client.ContainerRemoveOptions{Force: true}); removeErr != nil {
		if errdefs.IsNotFound(removeErr) {
			return nil
		}
		return fmt.Errorf("docker: remove %q: %w", id, removeErr)
	}
	return nil
}

// networkOnlySelf reports whether no container besides selfID uses the network.
// An empty network counts as self-only so plain emptiness checks stay simple.
func networkOnlySelf(containers map[string]network.EndpointResource, selfID string) bool {
	// id holds one attached container ID for the membership check.
	for id := range containers {
		if id != selfID {
			return false
		}
	}
	return true
}
