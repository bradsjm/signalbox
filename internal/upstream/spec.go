// Package upstream owns the upstream manager: one supervised connection
// per enabled server, with era detection, a state machine, health checks,
// capability caching, and the ServerSpec contract from TDS section 5.7.
package upstream

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"signalbox/internal/docker"
)

// Server kinds from TDS section 5.3.1.
const (
	// KindContainerStdio runs a user image and speaks MCP over the attach stream.
	KindContainerStdio = "container-stdio"
	// KindContainerHTTP runs a user image that serves Streamable HTTP.
	KindContainerHTTP = "container-http"
	// KindPackage runs an npm or PyPI package in a runner image over the attach stream.
	KindPackage = "package"
	// KindRemote connects to a remote MCP server over HTTP.
	KindRemote = "remote"
)

// Package ecosystems from TDS section 5.3.1.
const (
	// EcosystemNPM runs the package with npx in the node runner image.
	EcosystemNPM = "npm"
	// EcosystemPyPI runs the package with uvx in the uv runner image.
	EcosystemPyPI = "pypi"
)

// Runner image variants from TDS section 5.3.1.
const (
	// ImageVariantSlim selects the small runner image without build tools.
	ImageVariantSlim = "slim"
	// ImageVariantFull selects the full Debian runner image with common tools such as xz and git.
	ImageVariantFull = "full"
)

// Remote transports from TDS section 5.7.
const (
	// TransportAuto negotiates Streamable HTTP first.
	TransportAuto = "auto"
	// TransportStreamableHTTP uses the Streamable HTTP client.
	TransportStreamableHTTP = "streamable-http"
	// TransportSSE uses the legacy HTTP+SSE client.
	TransportSSE = "sse"
)

// Remote auth types from TDS section 5.7.
const (
	// AuthTypeNone sends no credentials to the remote server.
	AuthTypeNone = "none"
	// AuthTypeBearer sends an Authorization: Bearer header from a secret.
	AuthTypeBearer = "bearer"
	// AuthTypeOAuth sends the access token that an admin sign-in stored (TDS 5.3.6).
	AuthTypeOAuth = "oauth"
)

// Container runtime networks from TDS section 5.7.
const (
	// NetworkFull gives the container network access.
	NetworkFull = "network"
	// NetworkNone isolates the container from the network.
	NetworkNone = "none"
)

// Defaults applied by ApplyDefaults.
const (
	// DefaultMCPPath is the default HTTP path of container-http servers.
	DefaultMCPPath = "/mcp"
	// DefaultCPUs is the default CPU limit.
	DefaultCPUs = 1.0
	// DefaultMemoryMiB is the default memory limit in MiB.
	DefaultMemoryMiB = 1024
)

// DefaultRuntime returns the runtime of a container or package server
// without a runtime block (TDS section 5.4.3). It keeps the default Linux
// capabilities, because packages that unpack binaries at install need
// CAP_CHOWN.
func DefaultRuntime() *ContainerRuntime {
	return &ContainerRuntime{
		CPUs:                    DefaultCPUs,
		MemoryMiB:               DefaultMemoryMiB,
		Network:                 NetworkFull,
		Mounts:                  []Mount{},
		KeepDefaultCapabilities: true,
	}
}

// Sentinel validation errors for ServerSpec.Validate, matched with errors.Is.
// Each is wrapped in a *PathError that names the offending field.
var (
	// ErrSpecKind reports an unknown server kind.
	ErrSpecKind = errors.New("upstream: unknown kind")
	// ErrSpecSource reports a source field that does not match the kind.
	ErrSpecSource = errors.New("upstream: source does not match kind")
	// ErrSpecRemoteOnly reports container-only fields set on a remote server.
	ErrSpecRemoteOnly = errors.New("upstream: env and runtime are empty for remote servers")
	// ErrSpecEnv reports an environment variable with zero or two value sources.
	ErrSpecEnv = errors.New("upstream: env var needs exactly one of literal or secretId")
	// ErrSpecEnvName reports an environment variable name outside the pattern.
	ErrSpecEnvName = errors.New("upstream: invalid env var name")
	// ErrSpecHeader reports a header with zero or two value sources.
	ErrSpecHeader = errors.New("upstream: header needs exactly one of literal or secretId")
	// ErrSpecHeaderName reports a header name outside the pattern or on the deny list.
	ErrSpecHeaderName = errors.New("upstream: invalid header name")
	// ErrSpecAuth reports a remote auth block without the required secret.
	ErrSpecAuth = errors.New("upstream: bearer auth needs a secretId")
	// ErrSpecAuthType reports an unknown remote auth type.
	ErrSpecAuthType = errors.New("upstream: unknown auth type")
	// ErrSpecOAuthTransport reports OAuth on the legacy HTTP+SSE transport, which has no OAuth support.
	ErrSpecOAuthTransport = errors.New("upstream: oauth needs the auto or streamable-http transport")
	// ErrSpecOAuthClient reports a client secret without a client ID, or client fields on a non-OAuth auth type.
	ErrSpecOAuthClient = errors.New("upstream: clientSecretId needs a clientId, and both apply to oauth only")
	// ErrSpecPort reports a container-http server without a valid port.
	ErrSpecPort = errors.New("upstream: container-http needs port 1-65535")
	// ErrSpecPortUnused reports a port or path on a non-HTTP container kind.
	ErrSpecPortUnused = errors.New("upstream: port and path apply to container-http only")
	// ErrSpecPath reports a container-http path that could redirect the request.
	ErrSpecPath = errors.New(`must start with "/" and contain no "?", "#", or "\"`)
	// ErrSpecNetwork reports a container-http server without network access.
	ErrSpecNetwork = errors.New("upstream: container-http requires network access")
	// ErrSpecPackage reports a package source without an ecosystem or name.
	ErrSpecPackage = errors.New("upstream: package needs an ecosystem and a name")
	// ErrSpecRuntimeVersion reports a runtime version that does not belong to the package ecosystem.
	ErrSpecRuntimeVersion = errors.New("upstream: runtime version does not match the ecosystem")
	// ErrSpecImageVariant reports an image variant other than slim or full.
	ErrSpecImageVariant = errors.New("upstream: image variant must be slim or full")
	// ErrSpecURL reports a remote URL that does not parse as http(s).
	ErrSpecURL = errors.New("upstream: remote url must be an http or https URL")
	// ErrSpecTransport reports an unknown remote transport.
	ErrSpecTransport = errors.New("upstream: unknown transport")
)

// PathError wraps a sentinel validation error with the offending field path.
type PathError struct {
	// Path is the field path, for example "env[2].name".
	Path string
	// Err is the wrapped sentinel error.
	Err error
}

// Error returns the field path and the wrapped error message.
func (e *PathError) Error() string { return e.Path + ": " + e.Err.Error() }

// Unwrap returns the wrapped sentinel error for errors.Is.
func (e *PathError) Unwrap() error { return e.Err }

// field returns a PathError for path wrapping sentinel.
func field(path string, sentinel error) *PathError {
	return &PathError{Path: path, Err: sentinel}
}

// ServerSpec defines one upstream server. Kind selects which source field is set.
type ServerSpec struct {
	// Kind selects the runtime: container-stdio, container-http, package, or remote.
	Kind string `json:"kind" enum:"container-stdio,container-http,package,remote"`
	// Container holds the user image for container-stdio and container-http.
	Container *ContainerSource `json:"container,omitempty"`
	// Package holds the npm or PyPI package for package servers.
	Package *PackageSource `json:"package,omitempty"`
	// Remote holds the URL and auth for remote servers.
	Remote *RemoteSource `json:"remote,omitempty"`
	// Env holds environment variables for container kinds.
	Env []EnvVar `json:"env"`
	// Runtime holds container limits and options for container kinds.
	Runtime *ContainerRuntime `json:"runtime,omitempty"`
}

// ContainerSource is a user image. Port and Path apply to container-http only.
type ContainerSource struct {
	// Image is the container image reference.
	Image string `json:"image"`
	// Command replaces the image entrypoint with an executable and its initial arguments; Args follow it.
	// Empty keeps the image entrypoint.
	Command []string `json:"command,omitempty"`
	// Args holds the container arguments.
	Args []string `json:"args"`
	// Port is the container HTTP port for container-http.
	Port int `json:"port,omitempty"`
	// Path is the MCP endpoint path for container-http.
	Path string `json:"path,omitempty"`
}

// PackageSource is an npm or PyPI package that a runner image starts.
type PackageSource struct {
	// Ecosystem is npm or pypi.
	Ecosystem string `json:"ecosystem" enum:"npm,pypi"`
	// Name is the package name.
	Name string `json:"name"`
	// Version is the package version, or empty for latest.
	Version string `json:"version"`
	// RuntimeVersion selects the Node.js or Python version of the runner image; empty uses the default.
	RuntimeVersion string `json:"runtimeVersion,omitempty" enum:"node22,node24,node26,python3.10,python3.11,python3.12,python3.13,python3.14"`
	// ImageVariant selects the slim or the full runner image; empty uses slim.
	ImageVariant string `json:"imageVariant,omitempty" enum:"slim,full"`
	// Args holds the package arguments.
	Args []string `json:"args"`
}

// RemoteSource is a remote MCP server.
type RemoteSource struct {
	// URL is the remote MCP endpoint URL.
	URL string `json:"url" format:"uri"`
	// Transport is auto, streamable-http, or sse.
	Transport string `json:"transport" enum:"auto,streamable-http,sse"`
	// Headers holds extra HTTP headers.
	Headers []HeaderVar `json:"headers"`
	// Auth selects how the gateway authenticates to the remote server.
	Auth RemoteAuth `json:"auth"`
}

// EnvVar is an environment variable with a literal value or a secret reference.
type EnvVar struct {
	// Name is the variable name.
	Name string `json:"name" pattern:"^[A-Za-z_][A-Za-z0-9_]*$"`
	// Literal is the literal value, exclusive with SecretID.
	Literal string `json:"literal,omitempty"`
	// SecretID references a secret in the vault, exclusive with Literal.
	SecretID string `json:"secretId,omitempty"`
}

// HeaderVar is an HTTP header with a literal value or a secret reference.
type HeaderVar struct {
	// Name is the header name.
	Name string `json:"name" pattern:"^[A-Za-z0-9-]+$"`
	// Literal is the literal value, exclusive with SecretID.
	Literal string `json:"literal,omitempty"`
	// SecretID references a secret in the vault, exclusive with Literal.
	SecretID string `json:"secretId,omitempty"`
}

// RemoteAuth selects how the gateway authenticates to a remote server.
type RemoteAuth struct {
	// Type is none, bearer, or oauth.
	Type string `json:"type" enum:"none,bearer,oauth"`
	// SecretID references the bearer token secret.
	SecretID string `json:"secretId,omitempty"`
	// ClientID is the optional pre-registered OAuth client ID; empty lets the
	// gateway register itself with the authorization server.
	ClientID string `json:"clientId,omitempty"`
	// ClientSecretID references the optional secret of the pre-registered OAuth client.
	ClientSecretID string `json:"clientSecretId,omitempty"`
}

// ContainerRuntime holds container limits and options (TDS section 5.4.3).
type ContainerRuntime struct {
	// CPUs is the CPU limit between 0.25 and 8.
	CPUs float64 `json:"cpus"`
	// MemoryMiB is the memory limit between 128 and 16384.
	MemoryMiB int `json:"memoryMiB"`
	// Network is network or none.
	Network string `json:"network" enum:"network,none"`
	// Mounts holds extra filesystem mounts.
	Mounts []Mount `json:"mounts"`
	// ReadOnlyRootFS mounts the root filesystem read-only with a tmpfs /tmp.
	ReadOnlyRootFS bool `json:"readOnlyRootFs"`
	// User is the container user, empty for the image default.
	User string `json:"user,omitempty"`
	// KeepDefaultCapabilities keeps default capabilities instead of dropping ALL.
	KeepDefaultCapabilities bool `json:"keepDefaultCapabilities"`
}

// Mount is a bind mount or a named volume. ReadOnly is true by default in the UI.
type Mount struct {
	// Type is bind or volume.
	Type string `json:"type" enum:"bind,volume"`
	// Source is the host path or volume name.
	Source string `json:"source"`
	// Target is the container path.
	Target string `json:"target"`
	// ReadOnly mounts the source read-only when true.
	ReadOnly bool `json:"readOnly"`
}

// envNamePattern matches the TDS env name rule.
var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// headerNamePattern matches the TDS header name rule.
var headerNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// deniedHeaders holds header names the gateway reserves, matched case-insensitively.
var deniedHeaders = []string{"host", "content-length", "transfer-encoding", "connection", "authorization"}

// ApplyDefaults fills Path and Runtime defaults on the spec pointer receiver.
func (s *ServerSpec) ApplyDefaults() {
	// container holds the user image source for the path default.
	if s.Container != nil && s.Kind == KindContainerHTTP && s.Container.Path == "" {
		s.Container.Path = DefaultMCPPath
	}
	if s.Runtime == nil && s.Kind != KindRemote {
		s.Runtime = DefaultRuntime()
	}
}

// Validate checks every Resolve cross-field rule from TDS section 5.7 plus
// the tag rules for names and enums. It treats a nil Runtime as the
// ApplyDefaults result, so callers may validate before or after defaults.
func (s ServerSpec) Validate() error {
	switch s.Kind {
	case KindContainerStdio, KindContainerHTTP, KindPackage, KindRemote:
	default:
		return field("kind", ErrSpecKind)
	}
	// isContainer reports whether the kind runs in a container.
	isContainer := s.Kind != KindRemote
	if !isContainer && (len(s.Env) > 0 || s.Runtime != nil) {
		return field("env", ErrSpecRemoteOnly)
	}
	if s.Kind == KindRemote && s.Remote == nil {
		return field("remote", ErrSpecSource)
	}
	if s.Kind == KindPackage && s.Package == nil {
		return field("package", ErrSpecSource)
	}
	if (s.Kind == KindContainerStdio || s.Kind == KindContainerHTTP) && s.Container == nil {
		return field("container", ErrSpecSource)
	}
	if s.Kind != KindRemote && s.Remote != nil {
		return field("remote", ErrSpecSource)
	}
	if s.Kind != KindPackage && s.Package != nil {
		return field("package", ErrSpecSource)
	}
	if s.Kind != KindContainerStdio && s.Kind != KindContainerHTTP && s.Container != nil {
		return field("container", ErrSpecSource)
	}
	// v holds one environment variable for the literal-or-secret check.
	for i, v := range s.Env {
		// p holds the field path of this entry.
		p := fmt.Sprintf("env[%d]", i)
		if !envNamePattern.MatchString(v.Name) {
			return field(p+".name", ErrSpecEnvName)
		}
		if (v.Literal == "" && v.SecretID == "") || (v.Literal != "" && v.SecretID != "") {
			return field(p, ErrSpecEnv)
		}
	}
	if s.Container != nil {
		if err := validateContainerSource(s.Kind, s.Container); err != nil {
			return err
		}
	}
	if s.Package != nil {
		if err := validatePackageSource(s.Package); err != nil {
			return err
		}
	}
	if s.Remote != nil {
		if err := validateRemoteSource(s.Remote); err != nil {
			return err
		}
	}
	if isContainer {
		if err := s.validateRuntime(); err != nil {
			return err
		}
	}
	return nil
}

// validateContainerSource checks the image reference and the HTTP-only fields.
func validateContainerSource(kind string, c *ContainerSource) error {
	if strings.TrimSpace(c.Image) == "" {
		return field("container.image", ErrSpecSource)
	}
	if kind == KindContainerHTTP {
		if c.Port < 1 || c.Port > 65535 {
			return field("container.port", ErrSpecPort)
		}
		if c.Path != "" && (!strings.HasPrefix(c.Path, "/") || strings.ContainsAny(c.Path, `?#\`)) {
			return field("container.path", ErrSpecPath)
		}
		return nil
	}
	if c.Port != 0 || c.Path != "" {
		return field("container.port", ErrSpecPortUnused)
	}
	return nil
}

// validatePackageSource checks the ecosystem, the package name, the runtime
// version, and the image variant.
func validatePackageSource(p *PackageSource) error {
	if p.Ecosystem != EcosystemNPM && p.Ecosystem != EcosystemPyPI {
		return field("package.ecosystem", ErrSpecPackage)
	}
	if strings.TrimSpace(p.Name) == "" {
		return field("package.name", ErrSpecPackage)
	}
	if p.RuntimeVersion != "" && !SupportsRuntimeVersion(p.Ecosystem, p.RuntimeVersion) {
		return field("package.runtimeVersion", ErrSpecRuntimeVersion)
	}
	if p.ImageVariant != "" && p.ImageVariant != ImageVariantSlim && p.ImageVariant != ImageVariantFull {
		return field("package.imageVariant", ErrSpecImageVariant)
	}
	return nil
}

// validateRemoteSource checks the URL, transport, headers, and auth block.
func validateRemoteSource(r *RemoteSource) error {
	// u holds the parsed remote URL.
	u, err := url.Parse(r.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return field("remote.url", ErrSpecURL)
	}
	switch r.Transport {
	case TransportAuto, TransportStreamableHTTP, TransportSSE:
	default:
		return field("remote.transport", ErrSpecTransport)
	}
	// h holds one header for the name and value-source checks.
	for i, h := range r.Headers {
		// p holds the field path of this entry.
		p := fmt.Sprintf("remote.headers[%d]", i)
		if !headerNamePattern.MatchString(h.Name) || isDeniedHeader(h.Name) {
			return field(p+".name", ErrSpecHeaderName)
		}
		if (h.Literal == "" && h.SecretID == "") || (h.Literal != "" && h.SecretID != "") {
			return field(p, ErrSpecHeader)
		}
	}
	switch r.Auth.Type {
	case AuthTypeNone:
		if r.Auth.SecretID != "" {
			return field("remote.auth", ErrSpecAuthType)
		}
	case AuthTypeBearer:
		if r.Auth.SecretID == "" {
			return field("remote.auth", ErrSpecAuth)
		}
	case AuthTypeOAuth:
		if r.Auth.SecretID != "" {
			return field("remote.auth", ErrSpecAuthType)
		}
		if r.Transport == TransportSSE {
			return field("remote.transport", ErrSpecOAuthTransport)
		}
		if r.Auth.ClientSecretID != "" && r.Auth.ClientID == "" {
			return field("remote.auth.clientId", ErrSpecOAuthClient)
		}
	default:
		return field("remote.auth.type", ErrSpecAuthType)
	}
	if r.Auth.Type != AuthTypeOAuth && (r.Auth.ClientID != "" || r.Auth.ClientSecretID != "") {
		return field("remote.auth.clientId", ErrSpecOAuthClient)
	}
	return nil
}

// isDeniedHeader reports reserved headers and the Mcp- prefix, case-insensitively.
func isDeniedHeader(name string) bool {
	// lowered holds the header name for case-insensitive comparison.
	lowered := strings.ToLower(name)
	// denied holds one reserved header name.
	for _, denied := range deniedHeaders {
		if lowered == denied {
			return true
		}
	}
	return strings.HasPrefix(lowered, "mcp-")
}

// validateRuntime checks CPU, memory, network, and mounts through the slice 2
// container policy, using defaults for a nil Runtime.
func (s ServerSpec) validateRuntime() error {
	// rt holds the effective runtime with defaults for a nil block.
	rt := s.Runtime
	if rt == nil {
		rt = DefaultRuntime()
	}
	if rt.Network != "" && rt.Network != NetworkFull && rt.Network != NetworkNone {
		return field("runtime.network", ErrSpecNetwork)
	}
	if s.Kind == KindContainerHTTP && rt.Network == NetworkNone {
		return field("runtime.network", ErrSpecNetwork)
	}
	// mounts holds the converted mounts for the container policy check.
	mounts := make([]docker.Mount, 0, len(rt.Mounts))
	// m holds one spec mount for conversion.
	for _, m := range rt.Mounts {
		mounts = append(mounts, docker.Mount{Type: m.Type, Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly})
	}
	// port holds the HTTP port for the policy check, 0 for stdio kinds.
	port := 0
	if s.Container != nil && s.Kind == KindContainerHTTP {
		port = s.Container.Port
	}
	// network holds the effective network for the policy check.
	network := rt.Network
	if network == "" {
		network = NetworkFull
	}
	if err := docker.Validate(docker.ContainerSpec{
		CPUs:      rt.CPUs,
		MemoryMiB: rt.MemoryMiB,
		Network:   network,
		Mounts:    mounts,
		HTTPPort:  port,
	}); err != nil {
		return &PathError{Path: "runtime", Err: err}
	}
	return nil
}
