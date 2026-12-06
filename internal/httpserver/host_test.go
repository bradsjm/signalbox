// Contract: the Host allow-list check gates every mounted route except
// /healthz and /readyz, allows any host before setup, and afterward allows
// only the public URL host plus extra_allowed_hosts (case-insensitive).
// Defect: a bypass (wrong host allowed) or a lockout (right host denied,
// health endpoints gated) would break DNS-rebinding protection or setup.
// No stronger test covers this: no other test sends requests with Hosts.
package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// errPingDown stands in for a database ping failure.
var errPingDown = errors.New("ping down")

// testHandler builds a handler whose Mount registers one dummy route,
// standing in for the real routes later slices mount on the same path.
func testHandler(setupDone *atomic.Bool, extras []string) http.Handler {
	return New(
		Config{PublicURL: "http://localhost:8080"},
		Deps{
			SetupDone:         setupDone.Load,
			ExtraAllowedHosts: func(context.Context) []string { return extras },
			Ping:              func(context.Context) error { return nil },
			Mount: func(mux *http.ServeMux) {
				mux.HandleFunc("/api/v1/test", func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				})
			},
		},
	)
}

func TestHostCheck(t *testing.T) {
	cases := []struct {
		name      string
		setupDone bool
		host      string
		path      string
		want      int
	}{
		{"before setup any host allowed", false, "evil.example", "/api/v1/test", 200},
		{"after setup public host with port", true, "localhost:8080", "/api/v1/test", 200},
		{"after setup public host uppercase", true, "LOCALHOST", "/api/v1/test", 200},
		{"after setup unknown host denied", true, "evil.example", "/api/v1/test", 403},
		{"after setup unknown host with port denied", true, "evil.example:8080", "/api/v1/test", 403},
		{"after setup extra host allowed", true, "proxy.local", "/api/v1/test", 200},
		{"after setup extra host uppercase allowed", true, "PROXY.LOCAL", "/api/v1/test", 200},
		{"after setup IPv6 extra host without port allowed", true, "[fe80::1]", "/api/v1/test", 200},
		{"after setup IPv6 extra host with port allowed", true, "[fe80::1]:8080", "/api/v1/test", 200},
		{"healthz open after setup", true, "evil.example", "/healthz", 200},
		{"readyz open after setup", true, "evil.example", "/readyz", 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var setupDone atomic.Bool
			setupDone.Store(tc.setupDone)
			handler := testHandler(&setupDone, []string{"proxy.local", "fe80::1"})
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Host = tc.host
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("GET %s with Host %q (setup=%v) = %d, want %d",
					tc.path, tc.host, tc.setupDone, rec.Code, tc.want)
			}
		})
	}
}

func TestReadyzPingFailure(t *testing.T) {
	var setupDone atomic.Bool
	handler := New(
		Config{PublicURL: "http://localhost:8080"},
		Deps{
			SetupDone: setupDone.Load,
			Ping:      func(context.Context) error { return errPingDown },
			Mount:     nil,
		},
	)
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz with failing ping = %d, want 503", rec.Code)
	}
}
