// Contract: DetectMode maps DOCKER_HOST and DOCKER_TLS_VERIFY to the
// gateway Docker mode, and Validate rejects unsafe or out-of-policy specs.
// Defect: a wrong mode would route Docker traffic to the wrong daemon, and a
// missed socket mount would hand the container host root. No stronger test
// covers this: integration tests run against one fixed daemon and never vary
// the environment mapping or the policy bounds.
package docker

import (
	"errors"
	"testing"
)

// TestDetectMode checks the environment-to-mode mapping with literal modes.
func TestDetectMode(t *testing.T) {
	// cases maps an env setup to the expected mode literal.
	cases := []struct {
		name string
		host string
		tls  string
		want Mode
	}{
		{name: "unix socket", host: "unix:///var/run/docker.sock", want: ModeSocket},
		{name: "tcp without TLS is a proxy", host: "tcp://proxy:2375", want: ModeSocketProxy},
		{name: "tcp with TLS is dind", host: "tcp://dind:2376", tls: "1", want: ModeDind},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DOCKER_HOST", tc.host)
			t.Setenv("DOCKER_TLS_VERIFY", tc.tls)
			if got := DetectMode(); got != tc.want {
				t.Fatalf("DetectMode() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestValidate checks the container policy bounds with literal inputs.
func TestValidate(t *testing.T) {
	// base holds a valid spec that each case mutates.
	base := func() ContainerSpec {
		return ContainerSpec{Slug: "s", Revision: "1", Image: "img", CPUs: 1, MemoryMiB: 1024, Network: "network"}
	}
	// cases maps a spec mutation to the expected sentinel error.
	cases := []struct {
		name   string
		mutate func(*ContainerSpec)
		want   error
	}{
		{name: "valid spec", mutate: func(*ContainerSpec) {}, want: nil},
		{name: "socket mount var run", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/var/run/docker.sock", Target: "/sock"}}
		}, want: ErrSocketMount},
		{name: "socket mount dotdot", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/var/run/../run/docker.sock", Target: "/sock"}}
		}, want: ErrSocketMount},
		{name: "socket mount trailing slash", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/run/docker.sock/", Target: "/sock"}}
		}, want: ErrSocketMount},
		{name: "ordinary mount passes", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/data/files", Target: "/data"}}
		}, want: nil},
		{name: "cpus below bound", mutate: func(s *ContainerSpec) { s.CPUs = 0.24 }, want: ErrCPUsOutOfRange},
		{name: "cpus above bound", mutate: func(s *ContainerSpec) { s.CPUs = 8.01 }, want: ErrCPUsOutOfRange},
		{name: "cpus lower bound passes", mutate: func(s *ContainerSpec) { s.CPUs = 0.25 }, want: nil},
		{name: "cpus upper bound passes", mutate: func(s *ContainerSpec) { s.CPUs = 8 }, want: nil},
		{name: "memory below bound", mutate: func(s *ContainerSpec) { s.MemoryMiB = 127 }, want: ErrMemoryOutOfRange},
		{name: "memory above bound", mutate: func(s *ContainerSpec) { s.MemoryMiB = 16385 }, want: ErrMemoryOutOfRange},
		{name: "http with no network", mutate: func(s *ContainerSpec) {
			s.HTTPPort = 8080
			s.Network = "none"
		}, want: ErrHTTPNoNetwork},
		{name: "http with network passes", mutate: func(s *ContainerSpec) { s.HTTPPort = 8080 }, want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// spec holds the mutated input for this case.
			spec := base()
			tc.mutate(&spec)
			// err holds the validation outcome.
			err := Validate(spec)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("Validate() = %v, want sentinel %v", err, tc.want)
			}
		})
	}
}
