// Package api serves the admin API from TDS section 5.9: Huma v2 operations
// on the standard library mux under /api/v1, session-cookie admin
// authentication, and the OpenAPI 3.1 document at /api/v1/openapi.json.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"signalbox/internal/docker"
	"signalbox/internal/gateway"
	"signalbox/internal/lookup"
	"signalbox/internal/policy"
	"signalbox/internal/store"
	"signalbox/internal/upstream"
)

// basePath is the URL prefix of every admin API route.
const basePath = "/api/v1"

// cookieName is the admin session cookie name.
const cookieName = "sb_session"

// sessionScheme names the cookie security scheme in the OpenAPI document.
const sessionScheme = "session"

// Deps holds the collaborators of the admin API. Registration for the
// openapi subcommand works with the zero value because handlers read the
// fields only when a request arrives.
type Deps struct {
	// Store holds all persistent state.
	Store *store.Store
	// Policy holds the client token cache that client changes reload.
	Policy *policy.Cache
	// Gateway re-syncs profile views and disconnects clients.
	Gateway *gateway.Gateway
	// Upstream supervises the server connections.
	Upstream *upstream.Manager
	// PublicURL is the configured public base URL, used until setup stores one.
	PublicURL string
	// Version is the gateway version that /system reports.
	Version string
	// StartedAt is the process start time that /system reports.
	StartedAt time.Time
	// OnSetup runs once after first-run setup creates the admin user.
	OnSetup func()
	// Live serves the live snapshot and deltas of the /live stream.
	Live LiveSource
	// Docker is the container runtime, nil when Docker mode is none.
	Docker *docker.Runtime
	// Lookup queries the public registries behind the /lookup operations; the
	// zero value uses the public registry URLs.
	Lookup lookup.Client
	// Done closes at shutdown and ends the open SSE streams; nil never ends them.
	Done <-chan struct{}
	// KeepAlive replaces the 15 s keep-alive ticker of SSE streams in tests;
	// nil gives every stream its own real ticker.
	KeepAlive <-chan time.Time
}

// service holds the handler methods with their dependencies.
type service struct {
	// Deps holds the collaborators of every handler.
	Deps
	// loginSlots caps concurrent password verifications, which use 19 MiB each.
	loginSlots chan struct{}
}

// sessionKey is the request context key of the verified session hash.
type sessionKey struct{}

// authed is the security requirement of every operation behind the session cookie.
var authed = []map[string][]string{{sessionScheme: {}}}

// Mount registers the admin API on mux under /api/v1 and returns the Huma
// API handle. It serves the OpenAPI document at /api/v1/openapi.json.
func Mount(mux *http.ServeMux, deps Deps) huma.API {
	// cfg describes the API for the OpenAPI document.
	cfg := huma.DefaultConfig("Signalbox Admin API", "1.0.0")
	cfg.OpenAPIPath = "/openapi"
	// Docs and schema links are not part of the admin API contract.
	cfg.DocsPath = ""
	cfg.SchemasPath = ""
	cfg.CreateHooks = nil
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		sessionScheme: {Type: "apiKey", In: "cookie", Name: cookieName},
	}
	// api is the Huma API bound to the mux under the base path.
	api := humago.NewWithPrefix(mux, basePath, cfg)
	// s holds the handlers over the dependencies.
	s := &service{Deps: deps, loginSlots: make(chan struct{}, 4)}
	api.UseMiddleware(s.requireSession(api))
	s.registerAuth(api)
	s.registerSecrets(api)
	s.registerSettings(api)
	s.registerSystem(api)
	s.registerProfiles(api)
	s.registerClients(api)
	s.registerServers(api)
	s.registerSnippet(api)
	s.registerOAuth(api)
	s.mountOAuthRoutes(mux)
	s.registerConsole(api)
	s.registerStreams(api)
	s.registerCalls(api)
	s.registerDocker(api)
	s.registerRegistries(api)
	s.registerLookup(api)
	s.registerConfig(api)
	return api
}

// OpenAPIJSON returns the OpenAPI 3.1 document without opening any
// dependency, for the openapi subcommand.
func OpenAPIJSON() ([]byte, error) {
	// api is the registered API used only for its document.
	api := Mount(http.NewServeMux(), Deps{})
	return json.MarshalIndent(api.OpenAPI(), "", "  ")
}

// requireSession rejects operations that declare the session security
// requirement unless the cookie names a live session.
func (s *service) requireSession(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if len(ctx.Operation().Security) == 0 {
			next(ctx)
			return
		}
		// cookie holds the session cookie of the request.
		cookie, err := huma.ReadCookie(ctx, cookieName)
		if err != nil {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "authentication required")
			return
		}
		// hash holds the stored form of the session ID.
		hash := sessionHash(cookie.Value)
		if _, err := s.Store.GetAdminSession(ctx.Context(), hash); err != nil {
			// A missing or expired session is 401; any other store error is a server fault.
			if errors.Is(err, sql.ErrNoRows) {
				_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "authentication required")
			} else {
				_ = huma.WriteErr(api, ctx, http.StatusInternalServerError, "session lookup failed")
			}
			return
		}
		next(huma.WithValue(huma.WithValue(ctx, sessionKey{}, hash), hostKey{}, ctx.Host()))
	}
}

// hostKey keys the raw Host header of an authenticated request in its context.
type hostKey struct{}

// requestHostOf returns the request host name without port, lower-cased, as
// the Host check compares it; empty when requireSession did not run.
func requestHostOf(ctx context.Context) string {
	// host holds the raw Host header value.
	host, _ := ctx.Value(hostKey{}).(string)
	// h is the host without its port suffix.
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
}

// sessionOf returns the verified session hash that requireSession stored.
func sessionOf(ctx context.Context) string {
	// hash holds the value stored by the middleware.
	hash, _ := ctx.Value(sessionKey{}).(string)
	return hash
}

// actorKey is the request context key of the client that runs a handler
// through a Signalbox tool.
type actorKey struct{}

// withClientActor returns ctx marked with the calling client name, so audit
// records the event with the actor client.
func withClientActor(ctx context.Context, clientName string) context.Context {
	return context.WithValue(ctx, actorKey{}, clientName)
}

// audit records one activity event through the live source, which stores it
// and streams it. The actor is admin, or client when a Signalbox tool runs
// the handler; then the summary ends with "(by <client name>)". A failed
// write is logged and does not fail the request, because the change itself
// already succeeded.
func (s *service) audit(ctx context.Context, typ, subjectType, subjectID, summary string) {
	// actor holds the event actor.
	actor := "admin"
	// client holds the calling client name of a Signalbox tool call.
	if client, ok := ctx.Value(actorKey{}).(string); ok {
		actor = "client"
		summary += " (by " + client + ")"
	}
	if err := s.Live.RecordActivity(context.WithoutCancel(ctx), store.ActivityEvent{
		Actor: actor, Type: typ, SubjectType: subjectType, SubjectID: subjectID, Summary: summary,
	}); err != nil {
		slog.Warn("write activity event", "type", typ, "error", err)
	}
}

// syncAll rebuilds every profile view after a policy or server change. A
// failure is logged because the committed change stays valid.
func (s *service) syncAll(ctx context.Context) {
	// syncCtx outlives a client that disconnects mid-request.
	syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := s.Gateway.SyncAll(syncCtx); err != nil {
		slog.Warn("gateway sync all", "error", err)
	}
}

// publicURL returns the stored public URL, or the configured one before setup.
func (s *service) publicURL(ctx context.Context) string {
	// raw holds the stored public URL setting.
	raw, err := s.Store.GetSetting(ctx, store.SettingPublicURL)
	if err != nil || raw == "" {
		return s.PublicURL
	}
	return raw
}

// validPublicURL reports whether raw is an absolute http or https URL with a host.
func validPublicURL(raw string) bool {
	// u holds the parsed URL.
	u, err := url.Parse(raw)
	return err == nil && u.IsAbs() && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

// isHTTPS reports whether the URL uses the https scheme.
func isHTTPS(raw string) bool {
	return strings.HasPrefix(strings.ToLower(raw), "https://")
}

// notFound maps sql.ErrNoRows to a 404 problem and passes other errors through.
func notFound(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return huma.Error404NotFound(what + " not found")
	}
	return err
}

// fieldError builds a 422 problem with one field location.
func fieldError(location, message string) error {
	return huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Location: location, Message: message})
}

// unixTime converts Unix milliseconds to a UTC time.
func unixTime(ms int64) time.Time {
	return time.UnixMilli(ms).UTC()
}

// optTime converts nullable Unix milliseconds to an optional UTC time.
func optTime(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	// t holds the converted time.
	t := unixTime(v.Int64)
	return &t
}
