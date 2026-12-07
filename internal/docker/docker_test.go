// Contract: DetectMode maps DOCKER_HOST and DOCKER_TLS_VERIFY to the
// gateway Docker mode, Validate rejects unsafe or out-of-policy specs, and
// networkOnlySelf reports networks used only by the gateway itself, and
// StopAll stops and untracks a container published to tracking at any moment.
// Defect: a wrong mode would route Docker traffic to the wrong daemon, a
// missed socket mount would hand the container host root, a wrong
// self-only decision would strand server networks or remove shared ones,
// and a StopAll that ran between publication and untrack setup would leave
// the container tracked forever (and race on the untrack field).
// No stronger test covers this: integration tests run against one fixed
// daemon and never vary the environment mapping or the policy bounds, and
// none can run StopAll at the exact publication boundary.
package docker

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/moby/moby/api/types/network"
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
		host   string
		mutate func(*ContainerSpec)
		want   error
	}{
		{name: "valid spec", mutate: func(*ContainerSpec) {}, want: nil},
		{name: "socket mount var run", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/var/run/docker.sock", Target: "/sock"}}
		}, want: ErrSocketMount},
		// buildCreate turns any non-volume type into a bind, so other type strings must not skip the check.
		{name: "socket mount with tmpfs type", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "tmpfs", Source: "/var/run/docker.sock", Target: "/sock"}}
		}, want: ErrSocketMount},
		{name: "socket mount with empty type", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Source: "/var/run/docker.sock", Target: "/sock"}}
		}, want: ErrSocketMount},
		{name: "socket mount dotdot", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/var/run/../run/docker.sock", Target: "/sock"}}
		}, want: ErrSocketMount},
		{name: "socket mount trailing slash", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/run/docker.sock/", Target: "/sock"}}
		}, want: ErrSocketMount},
		{name: "mount root refused", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/", Target: "/host"}}
		}, want: ErrSocketMount},
		{name: "mount run refused", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/run", Target: "/host"}}
		}, want: ErrSocketMount},
		{name: "mount var refused", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/var", Target: "/host"}}
		}, want: ErrSocketMount},
		{name: "mount var run refused", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/var/run", Target: "/host"}}
		}, want: ErrSocketMount},
		{name: "mount run sibling allowed", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/run/other", Target: "/host"}}
		}, want: nil},
		{name: "mount var lib allowed", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/var/lib/data", Target: "/host"}}
		}, want: nil},
		{name: "mount var run sibling allowed", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/var/run/other", Target: "/host"}}
		}, want: nil},
		{name: "volume mount skips socket check", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "volume", Source: "data", Target: "/data"}}
		}, want: nil},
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
		{name: "docker host unix socket refused", host: "unix:///tmp/docker.sock", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/tmp/docker.sock", Target: "/sock"}}
		}, want: ErrSocketMount},
		{name: "docker host unix ancestor refused", host: "unix:///tmp/docker.sock", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/tmp", Target: "/host"}}
		}, want: ErrSocketMount},
		{name: "docker host unix sibling allowed", host: "unix:///tmp/docker.sock", mutate: func(s *ContainerSpec) {
			s.Mounts = []Mount{{Type: "bind", Source: "/tmp/other", Target: "/host"}}
		}, want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DOCKER_HOST", tc.host)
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

// TestNetworkOnlySelf checks the self-only network decision with literals.
func TestNetworkOnlySelf(t *testing.T) {
	// cases maps a member set to the expected self-only verdict.
	cases := []struct {
		name       string
		members    map[string]network.EndpointResource
		selfID     string
		wantUnused bool
	}{
		{name: "empty network", members: map[string]network.EndpointResource{}, selfID: "", wantUnused: true},
		{name: "only self", members: map[string]network.EndpointResource{"gw": {}}, selfID: "gw", wantUnused: true},
		{name: "self plus server", members: map[string]network.EndpointResource{"gw": {}, "srv": {}}, selfID: "gw", wantUnused: false},
		{name: "only another", members: map[string]network.EndpointResource{"srv": {}}, selfID: "gw", wantUnused: false},
		{name: "only another no self", members: map[string]network.EndpointResource{"srv": {}}, selfID: "", wantUnused: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := networkOnlySelf(tc.members, tc.selfID); got != tc.wantUnused {
				t.Fatalf("networkOnlySelf() = %v, want %v", got, tc.wantUnused)
			}
		})
	}
}

// TestTrackStopAllNoRaceOrLeak runs StopAll at the publication boundary and
// checks the container is stopped once and no longer tracked afterward.
func TestTrackStopAllNoRaceOrLeak(t *testing.T) {
	// kinds maps a container kind to a function that tracks one container
	// with the given stop callback and returns its Stop method.
	kinds := map[string]func(r *Runtime, stop func(context.Context) error) func(context.Context) error{
		"stdio": func(r *Runtime, stop func(context.Context) error) func(context.Context) error {
			pr, pw := io.Pipe()
			c := &StdioContainer{ID: "c1", Stdout: pr, Stdin: pw, stop: stop}
			r.trackStdio(c)
			return c.Stop
		},
		"http": func(r *Runtime, stop func(context.Context) error) func(context.Context) error {
			c := &HTTPContainer{ID: "c1", stop: stop}
			r.trackHTTP(c)
			return c.Stop
		},
	}
	// trackedCount reads the tracked map size under the runtime lock.
	trackedCount := func(r *Runtime) int {
		r.mu.Lock()
		defer r.mu.Unlock()
		return len(r.tracked)
	}
	for name, track := range kinds {
		t.Run(name+" stop all at publication", func(t *testing.T) {
			r := New("track-test")
			// stopCalls counts successful daemon stops; StopAll runs in-line.
			stopCalls := 0
			// stopAllErr holds the StopAll result from inside the hook.
			var stopAllErr error
			r.afterTrack = func() { stopAllErr = r.StopAll(context.Background()) }
			stop := track(r, func(context.Context) error { stopCalls++; return nil })
			if stopAllErr != nil || stopCalls != 1 {
				t.Fatalf("StopAll err = %v, stopCalls = %d, want nil and 1", stopAllErr, stopCalls)
			}
			if n := trackedCount(r); n != 0 {
				t.Fatalf("tracked = %d after StopAll, want 0", n)
			}
			if err := stop(context.Background()); err != nil || stopCalls != 1 {
				t.Fatalf("repeat Stop err = %v, stopCalls = %d, want nil and 1", err, stopCalls)
			}
		})
		t.Run(name+" failed stop stays tracked", func(t *testing.T) {
			r := New("track-test")
			// failNext makes the first stop call fail.
			failNext := true
			stop := track(r, func(context.Context) error {
				if failNext {
					failNext = false
					return errors.New("daemon down")
				}
				return nil
			})
			if err := stop(context.Background()); err == nil {
				t.Fatal("first Stop = nil, want error")
			}
			if n := trackedCount(r); n != 1 {
				t.Fatalf("tracked = %d after failed Stop, want 1", n)
			}
			if err := stop(context.Background()); err != nil {
				t.Fatalf("second Stop = %v, want nil", err)
			}
			if n := trackedCount(r); n != 0 {
				t.Fatalf("tracked = %d after retry, want 0", n)
			}
		})
	}
}
