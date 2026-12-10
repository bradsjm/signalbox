// Contract: (1) EnsureImage sends the registry auth value to the daemon pull
// request and sends none for an anonymous pull; it resolves the credential
// only when the image is missing locally. (2) ContainerStats reports
// memory without the inactive file cache, floored at 0. (3) CPUPercent
// follows (container delta / host delta) x CPUs x 100 and reports no value
// when the counters did not advance.
// Defects: (1) a pull without the header fails for a private registry; a
// header sent for an anonymous pull leaks credentials to the wrong flow; a
// credential resolved for a local image blocks a server start on an
// undecryptable password although no pull is needed;
// (2) page cache inflates the memory bar, and an unsigned underflow shows an
// absurd value; (3) a restarted container, whose counters restart at 0,
// would show a huge or negative percentage.
// No stronger test covers this: the integration test only checks that a real
// daemon yields a sample, not the arithmetic or the header.
package docker

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestEnsureImageSendsRegistryAuth(t *testing.T) {
	// cases lists the auth value passed in and the header the daemon must see.
	cases := []struct{ name, auth string }{
		{"private registry", "eyJ1c2VybmFtZSI6InUifQ=="},
		{"anonymous", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// got receives the X-Registry-Auth value of the pull request.
			got := make(chan string, 1)
			cli := newFakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/images/create"):
					got <- r.Header.Get("X-Registry-Auth")
					_, _ = w.Write([]byte(`{"status":"done"}` + "\n"))
				default:
					// The image is missing locally, so the runtime pulls it.
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"message":"No such image"}`))
				}
			})
			r := New("auth-test")
			r.cli, r.connected = cli, true
			// auth returns the case credential to the pull.
			auth := func(context.Context) (string, error) { return tc.auth, nil }
			if err := r.EnsureImage(context.Background(), "registry.example.com/team/app:1", auth, nil); err != nil {
				t.Fatalf("EnsureImage() = %v", err)
			}
			if header := <-got; header != tc.auth {
				t.Fatalf("X-Registry-Auth = %q, want %q", header, tc.auth)
			}
		})
	}
}

func TestEnsureImageLocalImageSkipsCredential(t *testing.T) {
	cli := newFakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			t.Errorf("unexpected pull request %s", r.URL.Path)
		}
		// The image exists locally, so inspect succeeds.
		_, _ = w.Write([]byte(`{"Id":"sha256:abc"}`))
	})
	r := New("auth-test")
	r.cli, r.connected = cli, true
	// auth fails like a credential whose password does not decrypt.
	auth := func(context.Context) (string, error) { return "", errors.New("master key mismatch") }
	if err := r.EnsureImage(context.Background(), "registry.example.com/team/app:1", auth, nil); err != nil {
		t.Fatalf("EnsureImage() = %v, want nil for a local image", err)
	}
}

func TestContainerStatsMemoryWithoutCache(t *testing.T) {
	// cases lists daemon records with the expected sample.
	cases := []struct {
		name string
		body string
		want Stats
	}{
		{
			"cache is subtracted",
			`{"cpu_stats":{"cpu_usage":{"total_usage":500},"system_cpu_usage":9000,"online_cpus":4},"memory_stats":{"usage":1000,"limit":4096,"stats":{"inactive_file":300}}}`,
			Stats{CPUTotal: 500, SystemTotal: 9000, OnlineCPUs: 4, MemoryUsage: 700, MemoryLimit: 4096},
		},
		{
			"cache above usage floors at zero",
			`{"cpu_stats":{"cpu_usage":{"total_usage":1},"system_cpu_usage":2,"online_cpus":1},"memory_stats":{"usage":100,"limit":4096,"stats":{"inactive_file":300}}}`,
			Stats{CPUTotal: 1, SystemTotal: 2, OnlineCPUs: 1, MemoryUsage: 0, MemoryLimit: 4096},
		},
		{
			"no cache entry",
			`{"cpu_stats":{"cpu_usage":{"total_usage":1},"system_cpu_usage":2,"online_cpus":1},"memory_stats":{"usage":100,"limit":200}}`,
			Stats{CPUTotal: 1, SystemTotal: 2, OnlineCPUs: 1, MemoryUsage: 100, MemoryLimit: 200},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cli := newFakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/containers/c1/stats") || r.URL.Query().Get("stream") != "false" {
					t.Errorf("request = %s?%s, want one non-stream stats request for c1", r.URL.Path, r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(tc.body))
			})
			r := New("stats-test")
			r.cli, r.connected = cli, true
			got, err := r.ContainerStats(context.Background(), "c1")
			if err != nil {
				t.Fatalf("ContainerStats() = %v", err)
			}
			if got != tc.want {
				t.Fatalf("ContainerStats() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCPUPercent(t *testing.T) {
	// cases lists two samples with the expected percentage; ok false means no value.
	cases := []struct {
		name      string
		prev, cur Stats
		want      float64
		ok        bool
	}{
		{"half of one of four CPUs", Stats{CPUTotal: 1000, SystemTotal: 10000, OnlineCPUs: 4}, Stats{CPUTotal: 1500, SystemTotal: 14000, OnlineCPUs: 4}, 50, true},
		{"missing CPU count counts as one", Stats{CPUTotal: 0, SystemTotal: 100}, Stats{CPUTotal: 25, SystemTotal: 200}, 25, true},
		{"host counter did not advance", Stats{CPUTotal: 1, SystemTotal: 100, OnlineCPUs: 2}, Stats{CPUTotal: 2, SystemTotal: 100, OnlineCPUs: 2}, 0, false},
		{"container counter restarted", Stats{CPUTotal: 900, SystemTotal: 100, OnlineCPUs: 2}, Stats{CPUTotal: 5, SystemTotal: 200, OnlineCPUs: 2}, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := CPUPercent(tc.prev, tc.cur)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("CPUPercent() = (%v, %v), want (%v, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}
