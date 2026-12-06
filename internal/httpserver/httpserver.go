// Package httpserver builds the gateway HTTP mux with health endpoints,
// the Host allow-list check, and cross-origin protection. Later slices
// mount /mcp, /api/v1, and the UI on the same mux.
package httpserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Config holds the static HTTP server settings.
type Config struct {
	// PublicURL is the public base URL; its host is always allowed.
	PublicURL string
}

// Deps holds the dynamic dependencies of the HTTP server as plain
// function fields, so no interface is needed.
type Deps struct {
	// SetupDone reports whether the first-run setup completed.
	SetupDone func() bool
	// ExtraAllowedHosts returns extra allowed host names from settings.
	ExtraAllowedHosts func(ctx context.Context) []string
	// Ping checks database readiness for /readyz.
	Ping func(ctx context.Context) error
	// Mount registers slice routes on the mux through the same middleware path.
	Mount func(mux *http.ServeMux)
}

// New returns the gateway HTTP handler.
func New(cfg Config, deps Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if deps.Ping != nil {
			if err := deps.Ping(r.Context()); err != nil {
				http.Error(w, "not ready", http.StatusServiceUnavailable)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	if deps.Mount != nil {
		deps.Mount(mux)
	}
	allowed := allowedHosts(cfg.PublicURL)
	handler := hostCheck(mux, deps, allowed)
	return http.NewCrossOriginProtection().Handler(handler)
}

// allowedHosts returns the lower-cased host name of the public URL.
func allowedHosts(publicURL string) []string {
	u, err := url.Parse(publicURL)
	if err != nil {
		return nil
	}
	if u.Hostname() == "" {
		return nil
	}
	return []string{strings.ToLower(u.Hostname())}
}

// hostCheck rejects requests with a host outside the allow list, except
// /healthz and /readyz. Before setup completes every host is allowed, so
// the first-run browser address is never locked out.
func hostCheck(next http.Handler, deps Deps, allowed []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		if deps.SetupDone != nil && !deps.SetupDone() {
			next.ServeHTTP(w, r)
			return
		}
		host := requestHost(r)
		if hostAllowed(host, allowed) {
			next.ServeHTTP(w, r)
			return
		}
		if deps.ExtraAllowedHosts != nil {
			for _, extra := range deps.ExtraAllowedHosts(r.Context()) {
				if host == strings.ToLower(strings.TrimSpace(extra)) {
					next.ServeHTTP(w, r)
					return
				}
			}
		}
		http.Error(w, "forbidden", http.StatusForbidden)
	})
}

// requestHost returns the request host name without port, lower-cased.
func requestHost(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSpace(host))
}

// hostAllowed reports whether host matches one of the allowed host names.
func hostAllowed(host string, allowed []string) bool {
	for _, a := range allowed {
		if host == a {
			return true
		}
	}
	return false
}

// ParseExtraHosts decodes the extra_allowed_hosts setting value, a JSON
// array of host names, into a lower-cased list. Absent or invalid values
// allow no extra hosts.
func ParseExtraHosts(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var hosts []string
	if err := json.Unmarshal([]byte(raw), &hosts); err != nil {
		return nil
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			out = append(out, h)
		}
	}
	return out
}
