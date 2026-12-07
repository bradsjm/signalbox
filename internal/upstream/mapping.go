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

// Runner images and environment from TDS section 5.3.1.
const (
	// runnerImageNPM runs npm packages with npx.
	runnerImageNPM = "node:26-slim"
	// runnerImagePyPI runs PyPI packages with uvx.
	runnerImagePyPI = "ghcr.io/astral-sh/uv:python3.13-bookworm-slim"
)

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
		rt = &ContainerRuntime{CPUs: DefaultCPUs, MemoryMiB: DefaultMemoryMiB, Network: NetworkFull}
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
		if spec.Package.Ecosystem == EcosystemNPM {
			cs.Image = runnerImageNPM
			// ref holds the package reference with an optional version pin.
			ref := spec.Package.Name
			if spec.Package.Version != "" {
				ref += "@" + spec.Package.Version
			}
			cs.Cmd = append([]string{"npx", "--yes", "--silent", ref}, spec.Package.Args...)
			cs.Env = append(cs.Env,
				"NPM_CONFIG_CACHE=/cache/npm",
				"NPM_CONFIG_LOGLEVEL=silent",
				"NPM_CONFIG_UPDATE_NOTIFIER=false",
			)
		} else {
			cs.Image = runnerImagePyPI
			// ref holds the package reference with an optional version pin.
			// "latest" is not a PEP 440 version, so it means no pin.
			ref := spec.Package.Name
			if v := spec.Package.Version; v != "" && !strings.EqualFold(v, "latest") {
				ref += "==" + v
			}
			cs.Cmd = append([]string{"uvx", "--quiet", ref}, spec.Package.Args...)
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
}

// Error returns the unauthorized server message.
func (e *errUnauthorized) Error() string { return "upstream: unauthorized at " + e.url }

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
	return resp, err
}

// unauthorized reports whether any request received HTTP 401.
func (t *headerTransport) unauthorized() bool {
	return t.saw401.Load()
}
