// Package httpserver builds the gateway HTTP mux with health endpoints,
// the Host allow-list check, and cross-origin protection. Later slices
// mount /mcp, /api/v1, and the UI on the same mux.
package httpserver

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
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
	// UI holds the built web app served for every path that no route handles; nil serves none.
	UI fs.FS
}

// New returns the gateway HTTP handler.
func New(cfg Config, deps Deps) http.Handler {
	// mux routes health endpoints and later-slice mounts.
	mux := http.NewServeMux()
	// Register the liveness endpoint served while the process runs.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	// Register the readiness endpoint backed by the database ping.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		// Reject with 503 when the database ping fails.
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
	// Register the web app last so that it only answers paths without a route.
	if deps.UI != nil {
		// The pattern has no method because "GET /" conflicts with the method-less "/mcp" pattern; uiHandler allows GET and HEAD only.
		mux.Handle("/", uiHandler(deps.UI))
	}
	// allowed holds the lower-cased public host name.
	allowed := allowedHosts(cfg.PublicURL)
	// handler chains the Host check inside cross-origin protection.
	handler := hostCheck(mux, deps, allowed)
	// The trace wrapper sits outside the checks, so a refused request gets a
	// span with its 403 too. It is a no-op while tracing is off.
	return otelhttp.NewHandler(http.NewCrossOriginProtection().Handler(handler), "http",
		otelhttp.WithFilter(traced),
		otelhttp.WithSpanNameFormatter(spanName),
	)
}

// traced reports whether a request gets an HTTP server span: MCP posts and
// deletes and admin API requests. Health checks, metrics, UI files, MCP
// listen streams, and the long-lived admin SSE streams get none.
func traced(r *http.Request) bool {
	// path holds the request path without the query.
	path := r.URL.Path
	switch {
	case path == "/mcp":
		return r.Method != http.MethodGet
	case strings.HasPrefix(path, "/api/"):
		return r.Method != http.MethodGet || (path != "/api/v1/live" && !strings.HasSuffix(path, "/logs"))
	default:
		return false
	}
}

// spanName names an HTTP server span by its mux route, for example
// "GET /api/v1/servers/{id}", or by the method alone before routing.
func spanName(_ string, r *http.Request) string {
	if r.Pattern == "" {
		return r.Method
	}
	if strings.HasPrefix(r.Pattern, r.Method+" ") {
		return r.Pattern
	}
	return r.Method + " " + r.Pattern
}

// allowedHosts returns the lower-cased host name of the public URL.
func allowedHosts(publicURL string) []string {
	// u holds the parsed public URL.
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
		// host holds the normalized request host for the allow-list check.
		host := requestHost(r)
		if hostAllowed(host, allowed) {
			next.ServeHTTP(w, r)
			return
		}
		if deps.ExtraAllowedHosts != nil {
			// extra is one additional allowed host name from settings.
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
	// host holds the raw Host header value.
	host := r.Host
	// h is the host without its port suffix.
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	// An IPv6 literal without a port keeps its brackets after the split, so trim them.
	return strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
}

// hostAllowed reports whether host matches one of the allowed host names.
func hostAllowed(host string, allowed []string) bool {
	// a holds one candidate allowed host name.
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
	// hosts holds the decoded extra host names.
	var hosts []string
	// err reports whether the setting value is a JSON string array.
	if err := json.Unmarshal([]byte(raw), &hosts); err != nil {
		return nil
	}
	// out holds the normalized non-empty host names.
	out := make([]string, 0, len(hosts))
	// h holds one normalized candidate host name.
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			out = append(out, h)
		}
	}
	return out
}
