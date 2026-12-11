// ServerSpec to runtime mapping: container specs for the three container
// kinds, HTTP transports for remote servers, and secret resolution.
package upstream

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	"signalbox/internal/docker"
)

// runnerImages maps each package runtime version to its ecosystem and slim
// runner image (TDS 5.3.1). npm packages run with npx, PyPI packages with
// uvx. The keys must equal the enum of PackageSource.RuntimeVersion. The
// full variant of each image is its tag without the "-slim" suffix.
var runnerImages = map[string]struct{ ecosystem, image string }{
	"node22":     {EcosystemNPM, "node:22-slim"},
	"node24":     {EcosystemNPM, "node:24-slim"},
	"node26":     {EcosystemNPM, "node:26-slim"},
	"python3.10": {EcosystemPyPI, "ghcr.io/astral-sh/uv:python3.10-bookworm-slim"},
	"python3.11": {EcosystemPyPI, "ghcr.io/astral-sh/uv:python3.11-bookworm-slim"},
	"python3.12": {EcosystemPyPI, "ghcr.io/astral-sh/uv:python3.12-bookworm-slim"},
	"python3.13": {EcosystemPyPI, "ghcr.io/astral-sh/uv:python3.13-bookworm-slim"},
	"python3.14": {EcosystemPyPI, "ghcr.io/astral-sh/uv:python3.14-bookworm-slim"},
}

// defaultRuntimeVersion maps each ecosystem to the runtime version that an
// empty PackageSource.RuntimeVersion uses.
var defaultRuntimeVersion = map[string]string{EcosystemNPM: "node26", EcosystemPyPI: "python3.13"}

// SupportsRuntimeVersion reports whether version is a runtime version of the
// ecosystem.
func SupportsRuntimeVersion(ecosystem, version string) bool {
	// runner holds the table row of the version.
	runner, ok := runnerImages[version]
	return ok && runner.ecosystem == ecosystem
}

// runnerImage returns the runner image of a package: the image of its runtime
// version, or of the ecosystem default when the version is empty, in the
// selected image variant.
func runnerImage(p PackageSource) string {
	// version holds the runtime version that selects the image.
	version := p.RuntimeVersion
	if version == "" {
		version = defaultRuntimeVersion[p.Ecosystem]
	}
	// image holds the slim image of the runtime version.
	image := runnerImages[version].image
	if p.ImageVariant == ImageVariantFull {
		return strings.TrimSuffix(image, "-slim")
	}
	return image
}

// npmRunScript installs an npm package, then runs it. npm hides the output of
// a failed install script at every log level unless scripts run in the
// foreground, and foreground scripts write to stdout, which carries the MCP
// stream. So the first step installs the package into the npx cache with
// foreground scripts and sends its stdout to stderr, and the second step runs
// the cached package. $0 is the package reference and "$@" its arguments.
const npmRunScript = `npm exec --yes --foreground-scripts --package="$0" -- true 1>&2 && exec npx --yes "$0" "$@"`

// SecretResolver decrypts one secret value by ID for container environment
// and remote headers. It is store.RevealSecret in production.
type SecretResolver func(ctx context.Context, id string) (string, error)

// errNeedsConfig marks a missing or undecryptable secret: the server waits
// in NeedsConfig instead of failing with backoff.
type errNeedsConfig struct {
	// err is the underlying resolver failure.
	err error
}

// Error returns the secret resolution failure message.
func (e *errNeedsConfig) Error() string { return "secret: " + e.err.Error() }

// Unwrap returns the underlying resolver failure.
func (e *errNeedsConfig) Unwrap() error { return e.err }

// resolveEnv maps EnvVars to KEY=value entries, resolving secret references.
// A missing or undecryptable secret returns an *errNeedsConfig.
func resolveEnv(ctx context.Context, env []EnvVar, resolve SecretResolver) ([]string, error) {
	// out holds the resolved KEY=value entries.
	out := make([]string, 0, len(env))
	// v holds one environment variable for resolution.
	for _, v := range env {
		if v.SecretID != "" {
			// value holds the decrypted secret value.
			value, err := resolve(ctx, v.SecretID)
			if err != nil {
				return nil, &errNeedsConfig{err: fmt.Errorf("env %q: %w", v.Name, err)}
			}
			out = append(out, v.Name+"="+value)
			continue
		}
		out = append(out, v.Name+"="+v.Literal)
	}
	return out, nil
}

// mapToContainer converts a validated ServerSpec to a docker.ContainerSpec.
// resolvedEnv carries the secret-resolved environment entries.
func mapToContainer(slug, revision string, spec ServerSpec, resolvedEnv []string) docker.ContainerSpec {
	// rt holds the effective runtime with defaults for a nil block.
	rt := spec.Runtime
	if rt == nil {
		rt = DefaultRuntime()
	}
	// cs holds the container spec under construction.
	cs := docker.ContainerSpec{
		Slug:                    slug,
		Revision:                revision,
		CPUs:                    rt.CPUs,
		MemoryMiB:               rt.MemoryMiB,
		Network:                 rt.Network,
		ReadOnlyRootFS:          rt.ReadOnlyRootFS,
		User:                    rt.User,
		KeepDefaultCapabilities: rt.KeepDefaultCapabilities,
		Env:                     resolvedEnv,
	}
	if cs.Network == "" {
		cs.Network = NetworkFull
	}
	// m holds one spec mount for conversion.
	for _, m := range rt.Mounts {
		cs.Mounts = append(cs.Mounts, docker.Mount{Type: m.Type, Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly})
	}
	switch spec.Kind {
	case KindContainerStdio, KindContainerHTTP:
		cs.Image = spec.Container.Image
		// A Command replaces the image entrypoint; without one the image entrypoint stays and Args are its arguments.
		if len(spec.Container.Command) > 0 {
			cs.Entrypoint = append([]string{}, spec.Container.Command...)
		}
		cs.Cmd = append([]string{}, spec.Container.Args...)
		if spec.Kind == KindContainerHTTP {
			cs.HTTPPort = spec.Container.Port
		}
	case KindPackage:
		cs.CacheVolume = "sb-cache-" + slug
		cs.Env = append(append([]string{}, cs.Env...), "HOME=/tmp")
		cs.Image = runnerImage(*spec.Package)
		if spec.Package.Ecosystem == EcosystemNPM {
			// ref holds the package reference with an optional version pin.
			ref := spec.Package.Name
			if spec.Package.Version != "" {
				ref += "@" + spec.Package.Version
			}
			cs.Cmd = append([]string{"sh", "-c", npmRunScript, ref}, spec.Package.Args...)
			cs.Env = append(cs.Env,
				"NPM_CONFIG_CACHE=/cache/npm",
				"NPM_CONFIG_UPDATE_NOTIFIER=false",
			)
		} else {
			// ref holds the package reference with an optional version pin.
			// "latest" is not a PEP 440 version, so it means no pin.
			ref := spec.Package.Name
			if v := spec.Package.Version; v != "" && !strings.EqualFold(v, "latest") {
				ref += "==" + v
			}
			cs.Cmd = append([]string{"uvx", ref}, spec.Package.Args...)
			cs.Env = append(cs.Env,
				"UV_CACHE_DIR=/cache/uv",
				"UV_TOOL_DIR=/cache/uv-tools",
				"UV_NO_PROGRESS=1",
			)
		}
	}
	return cs
}

// resolveHeaders maps HeaderVars and RemoteAuth to HTTP headers, resolving
// secret references. It returns the headers and the bearer secret value.
// A missing or undecryptable secret returns an *errNeedsConfig.
func resolveHeaders(ctx context.Context, remote *RemoteSource, resolve SecretResolver) (http.Header, string, error) {
	// header holds the resolved outgoing headers.
	header := make(http.Header)
	// bearer holds the bearer token value for RemoteAuth.
	bearer := ""
	if remote.Auth.Type == AuthTypeBearer {
		// value holds the decrypted bearer token.
		value, err := resolve(ctx, remote.Auth.SecretID)
		if err != nil {
			return nil, "", &errNeedsConfig{err: fmt.Errorf("auth: %w", err)}
		}
		bearer = value
	}
	// h holds one header variable for resolution.
	for _, h := range remote.Headers {
		if h.SecretID != "" {
			// value holds the decrypted header value.
			value, err := resolve(ctx, h.SecretID)
			if err != nil {
				return nil, "", &errNeedsConfig{err: fmt.Errorf("header %q: %w", h.Name, err)}
			}
			header.Set(h.Name, value)
			continue
		}
		header.Set(h.Name, h.Literal)
	}
	return header, bearer, nil
}

// errUnauthorized reports an HTTP 401 from a remote server: the server
// waits in NeedsAuth instead of failing with backoff.
type errUnauthorized struct {
	// url is the remote endpoint that refused credentials.
	url string
	// signIn marks an OAuth server, which needs an admin sign-in.
	signIn bool
}

// Error returns the unauthorized server message; an OAuth server asks for a sign-in.
func (e *errUnauthorized) Error() string {
	if e.signIn {
		return "Sign in required."
	}
	return "upstream: unauthorized at " + e.url
}

// errHTTPStatus marks a failed connection after the server returned an
// HTTP error status. Its text is the wrapped error, so state reasons stay
// the same; a server test reads the status to describe the failure.
type errHTTPStatus struct {
	// status is the first HTTP error status of the connection.
	status int
	// err is the connection failure.
	err error
}

// Error returns the text of the wrapped connection failure.
func (e *errHTTPStatus) Error() string { return e.err.Error() }

// Unwrap returns the connection failure.
func (e *errHTTPStatus) Unwrap() error { return e.err }

// statusRecorder keeps the HTTP error status of the latest request of one
// connection. Only the latest outcome counts: the SDK discards some planned
// rejections, such as a 400 to server/discover from a legacy server before
// its initialize fallback, so an earlier status says nothing about the
// failure that ends the connection.
type statusRecorder struct {
	// last holds the error status of the latest request, zero after a
	// success or a transport error.
	last atomic.Int32
}

// record keeps the outcome of one request: the status of an HTTP error
// response, else zero. Long-lived stream requests run beside the request
// that fails, so they never clear a status: a GET (standalone, SSE, or
// reconnect stream) and a subscriptions/listen POST record only an error
// status. A 405 to a GET is skipped too: Streamable HTTP clients probe the
// optional standalone stream with it, and servers without that stream
// return 405.
func (r *statusRecorder) record(req *http.Request, resp *http.Response, err error) {
	// stream reports a long-lived stream request.
	stream := req.Method == http.MethodGet || req.Header.Get("Mcp-Method") == "subscriptions/listen"
	if err != nil || resp == nil || resp.StatusCode < 400 {
		if !stream {
			r.last.Store(0)
		}
		return
	}
	if req.Method == http.MethodGet && resp.StatusCode == http.StatusMethodNotAllowed {
		return
	}
	r.last.Store(int32(resp.StatusCode))
}

// wrap adds the recorded status to a failure; without a recorder or a
// recorded status it returns err unchanged.
func (r *statusRecorder) wrap(err error) error {
	if r == nil {
		return err
	}
	if status := int(r.last.Load()); status != 0 {
		return &errHTTPStatus{status: status, err: err}
	}
	return err
}

// statusTransport sends requests through base and records their status.
type statusTransport struct {
	// base carries the wrapped round tripper.
	base http.RoundTripper
	// statuses receives the outcome of every request.
	statuses *statusRecorder
}

// RoundTrip sends one request and records its outcome.
func (t *statusTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// resp and err hold the HTTP exchange.
	resp, err := t.base.RoundTrip(req)
	t.statuses.record(req, resp, err)
	return resp, err
}

// headerTransport adds fixed headers and an optional bearer token to the
// upstream requests that go to the configured origin.
type headerTransport struct {
	// base carries the wrapped round tripper.
	base http.RoundTripper
	// origin holds the originKey of the endpoint that receives the headers
	// and the bearer token; requests to other origins get neither.
	origin string
	// header holds the fixed headers.
	header http.Header
	// bearer holds the optional bearer token value.
	bearer string
	// saw401 records whether any request received HTTP 401.
	saw401 atomic.Bool
	// statuses keeps the HTTP error status of the latest request for the failure report.
	statuses statusRecorder
}

// originKey returns the comparable origin of u: lower-case scheme and host
// with the default port of http and https made explicit, so :443 and no port
// name the same origin. An IPv6 host keeps its brackets.
func originKey(u *url.URL) string {
	// scheme holds the lower-case scheme.
	scheme := strings.ToLower(u.Scheme)
	// port holds the explicit port, or the scheme default.
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	// host holds the lower-case host name or IP without port.
	host := strings.ToLower(u.Hostname())
	if port == "" {
		// A bare IPv6 literal needs its brackets back.
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

// RoundTrip clones the request, adds the headers when the request goes to
// the configured origin, and sends it.
func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// out holds the cloned request with the added headers.
	out := req.Clone(req.Context())
	// sameOrigin reports whether the request targets the configured origin,
	// so a redirect to another origin never receives the secrets.
	sameOrigin := t.origin != "" && originKey(req.URL) == t.origin
	if sameOrigin {
		// name holds one header name for copying.
		for name, values := range t.header {
			out.Header[name] = append([]string{}, values...)
		}
		if t.bearer != "" && out.Header.Get("Authorization") == "" {
			out.Header.Set("Authorization", "Bearer "+t.bearer)
		}
	}
	// base holds the wrapped transport, defaulting to http.DefaultTransport.
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	// resp holds the upstream response for the 401 check.
	resp, err := base.RoundTrip(out)
	if err == nil && resp != nil && resp.StatusCode == http.StatusUnauthorized {
		t.saw401.Store(true)
	}
	t.statuses.record(req, resp, err)
	return resp, err
}

// unauthorized reports whether any request received HTTP 401.
func (t *headerTransport) unauthorized() bool {
	return t.saw401.Load()
}
