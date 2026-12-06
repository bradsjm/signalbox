package docker

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"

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
	// stopOnce makes Stop idempotent.
	stopOnce sync.Once
	// stopErr holds the first Stop outcome.
	stopErr error
}

// networkName returns the bridge network name for a server slug.
func networkName(slug string) string {
	return "sb-net-" + slug
}

// StartHTTP creates the server network, runs the container on it, and
// resolves the reachable base URL for the current Docker mode.
func (r *Runtime) StartHTTP(ctx context.Context, spec ContainerSpec) (*HTTPContainer, error) {
	if err := Validate(spec); err != nil {
		return nil, err
	}
	if spec.HTTPPort == 0 {
		return nil, fmt.Errorf("%w: stdio spec cannot start HTTP", ErrHTTPNoNetwork)
	}
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return nil, fmt.Errorf("docker: not connected")
	}
	// name holds the container name for create and force-remove.
	name := containerName(spec)
	// netName holds the dedicated bridge network for this server.
	netName := networkName(spec.Slug)
	if err := r.ensureNetwork(ctx, netName, spec); err != nil {
		return nil, err
	}
	// cfg, hostCfg hold the create arguments for an HTTP container.
	cfg, hostCfg, _, berr := r.buildCreate(spec, false, name)
	if berr != nil {
		return nil, berr
	}
	if r.mode == ModeDind {
		// port holds the container port published on an ephemeral host port.
		port, perr := network.ParsePort(fmt.Sprintf("%d/tcp", spec.HTTPPort))
		if perr != nil {
			return nil, fmt.Errorf("%w: port %d", ErrHTTPNoNetwork, spec.HTTPPort)
		}
		hostCfg.PortBindings = network.PortMap{port: {{HostPort: ""}}}
	}
	_, _ = cli.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	// created holds the new container ID.
	created, err := cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: name, Config: cfg, HostConfig: hostCfg,
		NetworkingConfig: &network.NetworkingConfig{
			EndpointsConfig: map[string]*network.EndpointSettings{netName: {}},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("docker: create %q: %w", name, err)
	}
	if r.preStartHook != nil {
		if err := r.preStartHook(ctx, cli, created.ID); err != nil {
			_, _ = cli.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
			return nil, err
		}
	}
	if _, err := cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		_, _ = cli.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
		return nil, fmt.Errorf("docker: start %q: %w", name, err)
	}
	// logs holds stdout and stderr lines from the log stream.
	logs := NewLogRing()
	// done closes when the log stream ends.
	done := make(chan struct{})
	go r.followLogs(ctx, created.ID, logs, done)
	// baseURL holds the reachable container URL for the current mode.
	baseURL, err := r.httpURL(ctx, created.ID, name, netName, spec.HTTPPort)
	if err != nil {
		_, _ = cli.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
		return nil, err
	}
	// c holds the running HTTP container handle.
	c := &HTTPContainer{
		ID: created.ID, Name: name, URL: baseURL,
		Logs: logs,
		Done: done,
		stop: func(stopCtx context.Context) error { return r.stopHTTP(stopCtx, created.ID, netName) },
	}
	c.untrack = r.track(created.ID, func(stopCtx context.Context) error { return c.Stop(stopCtx) })
	return c, nil
}

// Stop stops the container and removes its network when unused.
func (c *HTTPContainer) Stop(ctx context.Context) error {
	c.stopOnce.Do(func() {
		if c.stop != nil {
			c.stopErr = c.stop(ctx)
		}
		if c.untrack != nil {
			c.untrack()
		}
	})
	return c.stopErr
}

// ensureNetwork creates the bridge network when it is not present.
func (r *Runtime) ensureNetwork(ctx context.Context, netName string, spec ContainerSpec) error {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return fmt.Errorf("docker: not connected")
	}
	if _, err := cli.NetworkInspect(ctx, netName, client.NetworkInspectOptions{}); err == nil {
		return nil
	}
	_, err := cli.NetworkCreate(ctx, netName, client.NetworkCreateOptions{
		Driver: "bridge",
		Labels: map[string]string{
			LabelManaged: LabelValueTrue,
			LabelInstall: r.installID,
			LabelServer:  spec.Slug,
		},
	})
	if err != nil && !isConflict(err) {
		return fmt.Errorf("docker: create network %q: %w", netName, err)
	}
	return nil
}

// httpURL resolves the reachable base URL for an HTTP container.
func (r *Runtime) httpURL(ctx context.Context, id string, name string, netName string, port int) (string, error) {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return "", fmt.Errorf("docker: not connected")
	}
	if r.mode == ModeDind {
		// insp holds the container details with the published port mapping.
		insp, err := cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return "", fmt.Errorf("docker: inspect %q: %w", name, err)
		}
		// want holds the container port for the published port lookup.
		want, perr := network.ParsePort(fmt.Sprintf("%d/tcp", port))
		if perr != nil {
			return "", fmt.Errorf("%w: port %d", ErrHTTPNoNetwork, port)
		}
		// bindings holds the published host ports for the container port.
		bindings := insp.Container.NetworkSettings.Ports[want]
		if len(bindings) == 0 || bindings[0].HostPort == "" {
			return "", fmt.Errorf("docker: no published port for %q", name)
		}
		// host holds the dind daemon host from DOCKER_HOST.
		host, err := dockerHost()
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("http://%s:%s", host, bindings[0].HostPort), nil
	}
	// ownID is non-empty when the gateway itself runs in a container.
	if ownID, err := r.ownContainerID(ctx); err == nil && ownID != "" {
		if err := r.connectOnce(ctx, netName, ownID); err != nil {
			return "", err
		}
		return fmt.Sprintf("http://%s:%d", name, port), nil
	}
	// insp holds the container details with its network IP address.
	insp, err := cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return "", fmt.Errorf("docker: inspect %q: %w", name, err)
	}
	// ep holds the endpoint settings on the server network.
	ep := insp.Container.NetworkSettings.Networks[netName]
	if ep == nil || !ep.IPAddress.IsValid() {
		return "", fmt.Errorf("docker: no IP address for %q on %q", name, netName)
	}
	return fmt.Sprintf("http://%s:%d", ep.IPAddress.String(), port), nil
}

// ownContainerID returns the gateway container ID when running in a container.
func (r *Runtime) ownContainerID(ctx context.Context) (string, error) {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return "", fmt.Errorf("docker: not connected")
	}
	// hostname holds the gateway hostname, which is the short container ID.
	hostname, err := os.Hostname()
	if err != nil {
		return "", err
	}
	// insp holds the gateway container details when it runs in a container.
	insp, err := cli.ContainerInspect(ctx, hostname, client.ContainerInspectOptions{})
	if err != nil {
		return "", err
	}
	return insp.Container.ID, nil
}

// connectOnce attaches the gateway container to the server network once.
func (r *Runtime) connectOnce(ctx context.Context, netName string, ownID string) error {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return fmt.Errorf("docker: not connected")
	}
	// insp holds the network details for the membership check.
	insp, err := cli.NetworkInspect(ctx, netName, client.NetworkInspectOptions{})
	if err != nil {
		return fmt.Errorf("docker: inspect network %q: %w", netName, err)
	}
	for id := range insp.Network.Containers {
		if id == ownID {
			return nil
		}
	}
	if _, err := cli.NetworkConnect(ctx, netName, client.NetworkConnectOptions{Container: ownID}); err != nil && !isConflict(err) {
		return fmt.Errorf("docker: connect gateway to %q: %w", netName, err)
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
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("docker: invalid DOCKER_HOST %q", raw)
	}
	return u.Hostname(), nil
}

// followLogs streams container logs into the ring until ctx ends.
func (r *Runtime) followLogs(ctx context.Context, id string, logs *LogRing, done chan struct{}) {
	defer close(done)
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return
	}
	// body carries the multiplexed log stream.
	body, err := cli.ContainerLogs(ctx, id, client.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Follow: true, Tail: "100",
	})
	if err != nil {
		return
	}
	defer body.Close()
	// outW forwards stdout lines into the ring buffer.
	outW := &logLineWriter{logs: logs}
	// errW forwards stderr lines into the ring buffer.
	errW := &logLineWriter{logs: logs}
	_, _ = stdcopy.StdCopy(outW, errW, body)
}

// stopHTTP stops a container, removes it, and removes its network when empty.
func (r *Runtime) stopHTTP(ctx context.Context, id string, netName string) error {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return fmt.Errorf("docker: not connected")
	}
	if err := r.stopContainer(ctx, id); err != nil {
		return err
	}
	// insp holds the network details for the emptiness check.
	insp, err := cli.NetworkInspect(ctx, netName, client.NetworkInspectOptions{})
	if err != nil {
		if isNotFound(err) {
			return nil
		}
		return fmt.Errorf("docker: inspect network %q: %w", netName, err)
	}
	if len(insp.Network.Containers) == 0 {
		if _, err := cli.NetworkRemove(ctx, netName, client.NetworkRemoveOptions{}); err != nil && !isNotFound(err) {
			return fmt.Errorf("docker: remove network %q: %w", netName, err)
		}
	}
	return nil
}

// stopContainer stops one container with a 10 s grace period, then removes it.
func (r *Runtime) stopContainer(ctx context.Context, id string) error {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return fmt.Errorf("docker: not connected")
	}
	_, _ = cli.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: new(stopGraceSeconds)})
	if _, err := cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true}); err != nil {
		if isNotFound(err) {
			return nil
		}
		return fmt.Errorf("docker: remove %q: %w", id, err)
	}
	return nil
}

// isNotFound reports daemon 404 responses by message.
func isNotFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "No such")
}

// isConflict reports daemon 409 responses by message.
func isConflict(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "already connected"))
}
