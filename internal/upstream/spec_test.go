// Contract: ServerSpec.Validate enforces every Resolve cross-field rule
// from TDS section 5.7 plus the tag rules, and ApplyDefaults fills the path
// and runtime defaults.
// Defect: a missing or inverted rule lets an invalid server reach the
// container runtime or the remote dial (for example a remote server with
// env, or a container-http server without a port).
// No stronger test covers this: no earlier test exercises ServerSpec.
//
// Contract (defaults): a container or package server without a runtime keeps
// the default Linux capabilities, and an image variant is slim or full.
// Defect: dropping ALL capabilities by default broke npm packages whose
// install script unpacks a tar archive as root (no CAP_CHOWN).
//
// Contract (container path): a container-http path is empty or starts with
// "/" and has no "?", "#", or "\".
// Defect: a path such as "@169.254.169.254/x" moved the request to another host.
package upstream

import (
	"errors"
	"testing"

	"signalbox/internal/docker"
)

// baseSpecs returns one valid spec per kind for mutation in the table.
func baseSpecs() map[string]ServerSpec {
	return map[string]ServerSpec{
		"stdio": {
			Kind:      KindContainerStdio,
			Container: &ContainerSource{Image: "example.com/mcp:1"},
			Env:       []EnvVar{{Name: "KEY", Literal: "v"}},
			Runtime:   &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull},
		},
		"http": {
			Kind:      KindContainerHTTP,
			Container: &ContainerSource{Image: "example.com/mcp:1", Port: 8080},
			Runtime:   &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull},
		},
		"package": {
			Kind:    KindPackage,
			Package: &PackageSource{Ecosystem: EcosystemNPM, Name: "pkg"},
			Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull},
		},
		"remote": {
			Kind:   KindRemote,
			Remote: &RemoteSource{URL: "https://mcp.example.com/mcp", Transport: TransportAuto, Auth: RemoteAuth{Type: AuthTypeNone}},
		},
	}
}

func TestServerSpecValidate(t *testing.T) {
	// mutate clones one base spec and breaks exactly one rule.
	type mutate struct {
		// base selects the valid base spec.
		base string
		// breakRule mutates the clone.
		breakRule func(*ServerSpec)
	}
	// cases holds name, mutation, and the expected sentinel error.
	cases := []struct {
		// name identifies the rule under test.
		name string
		// m holds the base and mutation.
		m mutate
		// want is the expected sentinel, nil for valid specs.
		want error
		// wantDocker marks cases enforced by the slice 2 container policy.
		// wantDockerErr is the docker sentinel the case expects.
		wantDockerErr error
		// wantPath is the expected PathError path, empty to skip the check.
		wantPath string
	}{
		{name: "valid stdio", m: mutate{base: "stdio"}, want: nil},
		{name: "valid http", m: mutate{base: "http"}, want: nil},
		{name: "valid package", m: mutate{base: "package"}, want: nil},
		{name: "valid remote", m: mutate{base: "remote"}, want: nil},
		{name: "unknown kind", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Kind = "nope" }}, want: ErrSpecKind},
		{name: "stdio missing container", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Container = nil }}, want: ErrSpecSource},
		{name: "http missing container", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container = nil }}, want: ErrSpecSource},
		{name: "package missing package", m: mutate{base: "package", breakRule: func(s *ServerSpec) { s.Package = nil }}, want: ErrSpecSource},
		{name: "remote missing remote", m: mutate{base: "remote", breakRule: func(s *ServerSpec) { s.Remote = nil }}, want: ErrSpecSource},
		{name: "stdio with remote", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) {
			s.Remote = &RemoteSource{URL: "https://x.example/m", Transport: TransportAuto, Auth: RemoteAuth{Type: AuthTypeNone}}
		}}, want: ErrSpecSource},
		{name: "remote with container", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Container = &ContainerSource{Image: "x"}
		}}, want: ErrSpecSource},
		{name: "package with container", m: mutate{base: "package", breakRule: func(s *ServerSpec) {
			s.Container = &ContainerSource{Image: "x"}
		}}, want: ErrSpecSource},
		{name: "remote with env", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Env = []EnvVar{{Name: "A", Literal: "b"}}
		}}, want: ErrSpecRemoteOnly},
		{name: "remote with runtime", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Runtime = &ContainerRuntime{CPUs: 1, MemoryMiB: 512, Network: NetworkFull}
		}}, want: ErrSpecRemoteOnly},
		{name: "env bad name digit", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Env[0].Name = "1ABC" }}, want: ErrSpecEnvName},
		{name: "env bad name dash", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Env[0].Name = "HAS-DASH" }}, want: ErrSpecEnvName},
		{name: "env empty name", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Env[0].Name = "" }}, want: ErrSpecEnvName},
		{name: "env both sources", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Env[0].SecretID = "s" }}, want: ErrSpecEnv},
		{name: "env neither source", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Env[0].Literal = "" }}, want: ErrSpecEnv},
		{name: "header bad name space", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "Bad Name", Literal: "v"}}
		}}, want: ErrSpecHeaderName},
		{name: "header host", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "Host", Literal: "v"}}
		}}, want: ErrSpecHeaderName},
		{name: "header host lowercase", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "host", Literal: "v"}}
		}}, want: ErrSpecHeaderName},
		{name: "header content-length mixed case", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "Content-LENGTH", Literal: "v"}}
		}}, want: ErrSpecHeaderName},
		{name: "header authorization suggests auth", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "Authorization", Literal: "v"}}
		}}, want: ErrSpecHeaderName},
		{name: "header mcp prefix", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "Mcp-Session-Id", Literal: "v"}}
		}}, want: ErrSpecHeaderName},
		{name: "header mcp prefix lowercase", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "mcp-foo", Literal: "v"}}
		}}, want: ErrSpecHeaderName},
		{name: "header both sources", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "X-A", Literal: "v", SecretID: "s"}}
		}}, want: ErrSpecHeader},
		{name: "header neither source", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Headers = []HeaderVar{{Name: "X-A"}}
		}}, want: ErrSpecHeader},
		{name: "bearer without secret", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Auth = RemoteAuth{Type: AuthTypeBearer}
		}}, want: ErrSpecAuth},
		{name: "none with secret", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Auth = RemoteAuth{Type: AuthTypeNone, SecretID: "s"}
		}}, want: ErrSpecAuthType},
		{name: "unknown auth type", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Auth = RemoteAuth{Type: "basic"}
		}}, want: ErrSpecAuthType},
		{name: "oauth auto ok", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Auth = RemoteAuth{Type: AuthTypeOAuth}
		}}, want: nil},
		{name: "oauth streamable with client ok", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Transport = TransportStreamableHTTP
			s.Remote.Auth = RemoteAuth{Type: AuthTypeOAuth, ClientID: "c", ClientSecretID: "s"}
		}}, want: nil},
		{name: "oauth over sse", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Transport = TransportSSE
			s.Remote.Auth = RemoteAuth{Type: AuthTypeOAuth}
		}}, want: ErrSpecOAuthTransport, wantPath: "remote.transport"},
		{name: "oauth client secret without client id", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Auth = RemoteAuth{Type: AuthTypeOAuth, ClientSecretID: "s"}
		}}, want: ErrSpecOAuthClient, wantPath: "remote.auth.clientId"},
		{name: "oauth with bearer secret", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Auth = RemoteAuth{Type: AuthTypeOAuth, SecretID: "s"}
		}}, want: ErrSpecAuthType},
		{name: "client id on bearer", m: mutate{base: "remote", breakRule: func(s *ServerSpec) {
			s.Remote.Auth = RemoteAuth{Type: AuthTypeBearer, SecretID: "s", ClientID: "c"}
		}}, want: ErrSpecOAuthClient},
		{name: "http port zero", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Port = 0 }}, want: ErrSpecPort},
		{name: "http port too big", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Port = 65536 }}, want: ErrSpecPort},
		{name: "http port one ok", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Port = 1 }}, want: nil},
		{name: "http port max ok", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Port = 65535 }}, want: nil},
		{name: "http network none", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Runtime.Network = NetworkNone }}, want: ErrSpecNetwork},
		{name: "http bad network", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Runtime.Network = "mesh" }}, want: ErrSpecNetwork},
		{name: "http path without slash", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Path = "mcp" }}, want: ErrSpecPath, wantPath: "container.path"},
		{name: "http path host injection", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Path = "@169.254.169.254/x" }}, want: ErrSpecPath, wantPath: "container.path"},
		{name: "http path query", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Path = "/mcp?x" }}, want: ErrSpecPath, wantPath: "container.path"},
		{name: "http path fragment", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Path = "/mcp#x" }}, want: ErrSpecPath, wantPath: "container.path"},
		{name: "http path backslash", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Path = `/mcp\x` }}, want: ErrSpecPath, wantPath: "container.path"},
		{name: "http path slash ok", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Path = "/mcp" }}, want: nil},
		{name: "http path empty ok", m: mutate{base: "http", breakRule: func(s *ServerSpec) { s.Container.Path = "" }}, want: nil},
		{name: "stdio with port", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Container.Port = 8080 }}, want: ErrSpecPortUnused},
		{name: "stdio with path", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Container.Path = "/mcp" }}, want: ErrSpecPortUnused},
		{name: "package bad ecosystem", m: mutate{base: "package", breakRule: func(s *ServerSpec) { s.Package.Ecosystem = "cargo" }}, want: ErrSpecPackage},
		{name: "package empty name", m: mutate{base: "package", breakRule: func(s *ServerSpec) { s.Package.Name = "" }}, want: ErrSpecPackage},
		{name: "npm with python runtime", m: mutate{base: "package", breakRule: func(s *ServerSpec) { s.Package.RuntimeVersion = "python3.12" }}, want: ErrSpecRuntimeVersion, wantPath: "package.runtimeVersion"},
		{name: "pypi with node runtime", m: mutate{base: "package", breakRule: func(s *ServerSpec) {
			s.Package.Ecosystem = EcosystemPyPI
			s.Package.RuntimeVersion = "node24"
		}}, want: ErrSpecRuntimeVersion, wantPath: "package.runtimeVersion"},
		{name: "unknown runtime", m: mutate{base: "package", breakRule: func(s *ServerSpec) { s.Package.RuntimeVersion = "node20" }}, want: ErrSpecRuntimeVersion, wantPath: "package.runtimeVersion"},
		{name: "unknown image variant", m: mutate{base: "package", breakRule: func(s *ServerSpec) { s.Package.ImageVariant = "alpine" }}, want: ErrSpecImageVariant, wantPath: "package.imageVariant"},
		{name: "full image variant ok", m: mutate{base: "package", breakRule: func(s *ServerSpec) { s.Package.ImageVariant = "full" }}, want: nil},
		{name: "npm runtime ok", m: mutate{base: "package", breakRule: func(s *ServerSpec) { s.Package.RuntimeVersion = "node22" }}, want: nil},
		{name: "pypi runtime ok", m: mutate{base: "package", breakRule: func(s *ServerSpec) {
			s.Package.Ecosystem = EcosystemPyPI
			s.Package.RuntimeVersion = "python3.10"
		}}, want: nil},
		{name: "remote bad url scheme", m: mutate{base: "remote", breakRule: func(s *ServerSpec) { s.Remote.URL = "ftp://x.example/m" }}, want: ErrSpecURL},
		{name: "remote empty url", m: mutate{base: "remote", breakRule: func(s *ServerSpec) { s.Remote.URL = "" }}, want: ErrSpecURL},
		{name: "remote no host", m: mutate{base: "remote", breakRule: func(s *ServerSpec) { s.Remote.URL = "http://" }}, want: ErrSpecURL},
		{name: "remote bad transport", m: mutate{base: "remote", breakRule: func(s *ServerSpec) { s.Remote.Transport = "ws" }}, want: ErrSpecTransport},
		{name: "cpus low bound ok", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Runtime.CPUs = 0.25 }}, want: nil},
		{name: "cpus high bound ok", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Runtime.CPUs = 8 }}, want: nil},
		{name: "cpus below bound", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Runtime.CPUs = 0.24 }}, wantDockerErr: docker.ErrCPUsOutOfRange},
		{name: "cpus above bound", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Runtime.CPUs = 8.01 }}, wantDockerErr: docker.ErrCPUsOutOfRange},
		{name: "memory low bound ok", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Runtime.MemoryMiB = 128 }}, want: nil},
		{name: "memory high bound ok", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Runtime.MemoryMiB = 16384 }}, want: nil},
		{name: "memory below bound", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Runtime.MemoryMiB = 127 }}, wantDockerErr: docker.ErrMemoryOutOfRange},
		{name: "memory above bound", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Runtime.MemoryMiB = 16385 }}, wantDockerErr: docker.ErrMemoryOutOfRange},
		{name: "socket bind mount", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) {
			s.Runtime.Mounts = []Mount{{Type: "bind", Source: "/var/run/docker.sock", Target: "/sock"}}
		}}, wantDockerErr: docker.ErrSocketMount},
		{name: "socket parent mount", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) {
			s.Runtime.Mounts = []Mount{{Type: "bind", Source: "/var/run", Target: "/sock"}}
		}}, wantDockerErr: docker.ErrSocketMount},
		{name: "plain bind mount ok", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) {
			s.Runtime.Mounts = []Mount{{Type: "bind", Source: "/tmp/data", Target: "/data"}}
		}}, want: nil},
		{name: "empty image", m: mutate{base: "stdio", breakRule: func(s *ServerSpec) { s.Container.Image = "  " }}, want: ErrSpecSource},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// spec holds the mutated clone under test.
			spec := baseSpecs()[tc.m.base]
			if tc.m.breakRule != nil {
				tc.m.breakRule(&spec)
			}
			// err holds the validation outcome.
			err := spec.Validate()
			if tc.wantDockerErr != nil {
				if !errors.Is(err, tc.wantDockerErr) {
					t.Fatalf("Validate() = %v, want %v", err, tc.wantDockerErr)
				}
				// perr holds the wrapped field path, which must name runtime.
				var perr *PathError
				if !errors.As(err, &perr) || perr.Path == "" {
					t.Fatalf("Validate() = %v, want a *PathError with a path", err)
				}
				return
			}
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("Validate() = %v, want %v", err, tc.want)
			}
			// perr holds the field path wrapper.
			var perr *PathError
			if !errors.As(err, &perr) || perr.Path == "" {
				t.Fatalf("Validate() = %v, want a *PathError with a path", err)
			}
			if tc.wantPath != "" && perr.Path != tc.wantPath {
				t.Fatalf("Validate() path = %q, want %q", perr.Path, tc.wantPath)
			}
		})
	}
}

func TestServerSpecApplyDefaults(t *testing.T) {
	// http holds a container-http server without a path.
	http := baseSpecs()["http"]
	http.Container.Path = ""
	http.Runtime = nil
	http.ApplyDefaults()
	if http.Container.Path != "/mcp" {
		t.Fatalf("Path = %q, want /mcp", http.Container.Path)
	}
	if http.Runtime == nil || http.Runtime.CPUs != 1 || http.Runtime.MemoryMiB != 1024 || http.Runtime.Network != "network" {
		t.Fatalf("Runtime = %+v, want 1.0 CPU, 1024 MiB, network", http.Runtime)
	}
	// remote holds a remote server, which takes no runtime default.
	remote := baseSpecs()["remote"]
	remote.ApplyDefaults()
	if remote.Runtime != nil {
		t.Fatalf("remote Runtime = %+v, want nil", remote.Runtime)
	}
	// pkg holds a package server, which takes the container runtime default.
	pkg := baseSpecs()["package"]
	pkg.Runtime = nil
	pkg.ApplyDefaults()
	if pkg.Runtime == nil || pkg.Runtime.CPUs != 1 || pkg.Runtime.MemoryMiB != 1024 || !pkg.Runtime.KeepDefaultCapabilities {
		t.Fatalf("package Runtime = %+v, want defaults with default capabilities kept", pkg.Runtime)
	}
}
