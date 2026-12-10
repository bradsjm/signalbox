package docker

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

// Container policy bounds from TDS section 5.4.3.
const (
	// MinCPUs is the smallest allowed CPU limit.
	MinCPUs = 0.25
	// MaxCPUs is the largest allowed CPU limit.
	MaxCPUs = 8
	// MinMemoryMiB is the smallest allowed memory limit in MiB.
	MinMemoryMiB = 128
	// MaxMemoryMiB is the largest allowed memory limit in MiB.
	MaxMemoryMiB = 16384
	// stopGraceSeconds is the SIGTERM grace period before SIGKILL.
	stopGraceSeconds = 10
)

// Sentinel validation errors usable with errors.Is.
var (
	// ErrSocketMount reports a mount source that exposes the Docker socket.
	ErrSocketMount = errors.New("docker: mount source must not be the docker socket")
	// ErrCPUsOutOfRange reports a CPU limit outside 0.25-8.
	ErrCPUsOutOfRange = errors.New("docker: cpus outside 0.25-8")
	// ErrMemoryOutOfRange reports a memory limit outside 128-16384 MiB.
	ErrMemoryOutOfRange = errors.New("docker: memory_mib outside 128-16384")
	// ErrHTTPNoNetwork reports an HTTP port combined with no network.
	ErrHTTPNoNetwork = errors.New("docker: http_port requires network access")
)

// Mount is one container filesystem mount in runtime input terms.
type Mount struct {
	// Type is bind or volume.
	Type string
	// Source is the host path or volume name.
	Source string
	// Target is the container path.
	Target string
	// ReadOnly mounts the source read-only when true.
	ReadOnly bool
}

// ContainerSpec is the runtime's own container input; slice 3 maps ServerSpec onto it.
type ContainerSpec struct {
	// Slug identifies the server that owns the container.
	Slug string
	// Revision is the server configuration revision.
	Revision string
	// Image is the container image reference.
	Image string
	// Entrypoint overrides the image entrypoint when non-empty.
	Entrypoint []string
	// Cmd is the container command line, or the entrypoint arguments.
	Cmd []string
	// Env holds resolved K=V environment entries.
	Env []string
	// CPUs is the CPU limit between 0.25 and 8.
	CPUs float64
	// MemoryMiB is the memory limit between 128 and 16384.
	MemoryMiB int
	// Network is network or none.
	Network string
	// Mounts holds extra filesystem mounts.
	Mounts []Mount
	// ReadOnlyRootFS mounts the root filesystem read-only with a tmpfs /tmp.
	ReadOnlyRootFS bool
	// User is the container user, empty for the image default.
	User string
	// KeepDefaultCapabilities keeps default capabilities instead of dropping ALL.
	KeepDefaultCapabilities bool
	// HTTPPort is the container HTTP port, 0 for stdio kinds.
	HTTPPort int
	// CacheVolume is an optional volume mounted at /cache.
	CacheVolume string
	// Test marks wizard test containers for timed sweeping.
	Test bool
}

// socketGuardPaths returns daemon socket paths that mounts must avoid,
// plus the DOCKER_HOST unix socket path when DOCKER_HOST is a unix:// URL.
func socketGuardPaths() []string {
	// guarded holds the known daemon socket paths.
	guarded := []string{"/var/run/docker.sock", "/run/docker.sock"}
	// raw holds the raw DOCKER_HOST value for unix socket extraction.
	raw := strings.TrimSpace(os.Getenv("DOCKER_HOST"))
	if strings.HasPrefix(raw, "unix://") {
		// sockPath holds the DOCKER_HOST socket path when present.
		sockPath := strings.TrimPrefix(raw, "unix://")
		if sockPath != "" {
			guarded = append(guarded, path.Clean(sockPath))
		}
	}
	return guarded
}

// isSocketMount reports a bind source equal to a socket path or one of its
// ancestors, after path cleaning. Mounting an ancestor exposes the socket.
func isSocketMount(source string) bool {
	// cleaned holds the mount source without . and .. elements.
	cleaned := path.Clean(source)
	if cleaned == "/" {
		return true
	}
	// sock holds one guarded socket path for the ancestor check.
	for _, sock := range socketGuardPaths() {
		if cleaned == sock || strings.HasPrefix(sock, cleaned+"/") {
			return true
		}
	}
	return false
}

// Validate checks the spec against the container policy.
func Validate(spec ContainerSpec) error {
	// m holds one mount entry for the socket and policy checks.
	for _, m := range spec.Mounts {
		// Only named volumes skip the socket check, because buildCreate turns every other type into a bind mount.
		if strings.EqualFold(m.Type, "volume") {
			continue
		}
		if isSocketMount(m.Source) {
			return fmt.Errorf("%w: %q", ErrSocketMount, m.Source)
		}
	}
	if spec.CPUs < MinCPUs || spec.CPUs > MaxCPUs {
		return fmt.Errorf("%w: got %v", ErrCPUsOutOfRange, spec.CPUs)
	}
	if spec.MemoryMiB < MinMemoryMiB || spec.MemoryMiB > MaxMemoryMiB {
		return fmt.Errorf("%w: got %d", ErrMemoryOutOfRange, spec.MemoryMiB)
	}
	if spec.HTTPPort < 0 || spec.HTTPPort > 65535 || (spec.HTTPPort != 0 && spec.Network == "none") {
		return fmt.Errorf("%w: port %d with network %q", ErrHTTPNoNetwork, spec.HTTPPort, spec.Network)
	}
	return nil
}

// installTagLen is the length of the install ID suffix that names carry.
const installTagLen = 6

// installTag returns the short install component of container and network
// names: the lower-case tail of the install ID, the random part of a ULID.
// Two installations on one daemon get different names, so one cannot remove
// the objects of the other by name.
func (r *Runtime) installTag() string {
	return InstallTag(r.installID)
}

// InstallTag returns the short install component of the names of one
// installation: the lower-case tail of its install ID. The Signalbox tools
// use it for the namespace of the named volumes that they create.
func InstallTag(installID string) string {
	// id holds the install ID, whose tail is the tag.
	id := installID
	if len(id) > installTagLen {
		id = id[len(id)-installTagLen:]
	}
	return strings.ToLower(id)
}

// containerName returns the container name for a spec.
func (r *Runtime) containerName(spec ContainerSpec) string {
	if spec.Test {
		// raw holds random bytes for wizard test container names.
		raw := [4]byte{}
		_, _ = rand.Read(raw[:])
		return "sb-test-" + spec.Slug + "-" + hex.EncodeToString(raw[:])
	}
	return "sb-" + r.installTag() + "-" + spec.Slug + "-" + spec.Revision
}

// containerLabels returns the gateway labels for a container or network.
func (r *Runtime) containerLabels(spec ContainerSpec) map[string]string {
	// labels holds the managed, install, server, and revision labels.
	labels := map[string]string{
		LabelManaged:  LabelValueTrue,
		LabelInstall:  r.installID,
		LabelServer:   spec.Slug,
		LabelRevision: spec.Revision,
	}
	if spec.Test {
		labels[LabelRole] = LabelValueTest
	}
	return labels
}

// buildCreate converts a spec into Docker create arguments.
func (r *Runtime) buildCreate(spec ContainerSpec, stdio bool) (*container.Config, *container.HostConfig, error) {
	// cfg holds the portable container configuration.
	cfg := &container.Config{
		Image:      spec.Image,
		Entrypoint: spec.Entrypoint,
		Cmd:        spec.Cmd,
		Env:        spec.Env,
		User:       spec.User,
		Labels:     r.containerLabels(spec),
	}
	// hostCfg holds the host-specific container configuration.
	hostCfg := &container.HostConfig{
		Init:        new(true),
		SecurityOpt: []string{"no-new-privileges"},
		RestartPolicy: container.RestartPolicy{
			Name: container.RestartPolicyDisabled,
		},
		LogConfig: container.LogConfig{
			Type:   "json-file",
			Config: map[string]string{"max-size": "10m", "max-file": "3"},
		},
		Privileged: false,
	}
	if !spec.KeepDefaultCapabilities {
		hostCfg.CapDrop = []string{"ALL"}
	}
	if spec.ReadOnlyRootFS {
		hostCfg.ReadonlyRootfs = true
		hostCfg.Tmpfs = map[string]string{"/tmp": "rw,noexec,nosuid,size=100m"}
	}
	// m holds one mount entry for conversion to daemon mounts.
	for _, m := range spec.Mounts {
		// mnt holds one converted mount entry.
		mnt := mount.Mount{Target: m.Target, ReadOnly: m.ReadOnly}
		switch strings.ToLower(m.Type) {
		case "volume":
			mnt.Type = mount.TypeVolume
		default:
			mnt.Type = mount.TypeBind
		}
		mnt.Source = m.Source
		hostCfg.Mounts = append(hostCfg.Mounts, mnt)
	}
	if spec.CacheVolume != "" {
		hostCfg.Mounts = append(hostCfg.Mounts, mount.Mount{
			Type:   mount.TypeVolume,
			Source: spec.CacheVolume,
			Target: "/cache",
		})
	}
	if stdio {
		cfg.OpenStdin = true
		cfg.StdinOnce = false
		cfg.AttachStdin = true
		cfg.AttachStdout = true
		cfg.AttachStderr = true
		cfg.Tty = false
	}
	hostCfg.PidsLimit = new(int64(512))
	hostCfg.NanoCPUs = int64(spec.CPUs * 1e9)
	hostCfg.Memory = int64(spec.MemoryMiB) * 1024 * 1024
	if spec.HTTPPort > 0 {
		// port holds the exposed container port for HTTP servers.
		// portErr reports an unparsable validated port, unreachable in practice.
		port, portErr := network.ParsePort(fmt.Sprintf("%d/tcp", spec.HTTPPort))
		if portErr != nil {
			return nil, nil, fmt.Errorf("%w: port %d", ErrHTTPNoNetwork, spec.HTTPPort)
		}
		cfg.ExposedPorts = network.PortSet{port: {}}
	}
	if spec.Network == "none" {
		hostCfg.NetworkMode = "none"
	} else {
		hostCfg.NetworkMode = "default"
	}
	return cfg, hostCfg, nil
}
