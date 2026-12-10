package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/upstream"
)

// OAuthStatus tells whether the gateway holds an OAuth token for a remote
// OAuth server (TDS 5.3.6). It never holds token data.
type OAuthStatus struct {
	// SignedIn is true when the gateway stores a token for the server.
	SignedIn bool `json:"signedIn"`
	// UpdatedAt is the time of the last sign-in or token refresh, absent without a token.
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// StartSignInOutput returns the authorization URL of a started sign-in.
type StartSignInOutput struct {
	// Body holds the authorization URL.
	Body struct {
		// AuthorizationURL is the URL that the admin opens to approve access.
		AuthorizationURL string `json:"authorizationUrl"`
	}
}

// CompleteSignInInput delivers the pasted redirect URL of a sign-in.
type CompleteSignInInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// Body holds the redirect URL.
	Body struct {
		// RedirectURL is the address that the browser showed after the approval.
		RedirectURL string `json:"redirectUrl" minLength:"1" maxLength:"8192"`
	}
}

// registerOAuth registers the upstream OAuth sign-in operations.
func (s *service) registerOAuth(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "start-server-sign-in", Method: http.MethodPost, Path: "/servers/{id}/oauth/start",
		Summary: "Start the OAuth sign-in of a remote server", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound, http.StatusConflict, http.StatusBadGateway},
	}, s.startSignIn)
	huma.Register(api, huma.Operation{
		OperationID: "complete-server-sign-in", Method: http.MethodPost, Path: "/servers/{id}/oauth/complete",
		Summary: "Complete an OAuth sign-in with the pasted redirect URL", Tags: []string{"servers"}, Security: authed,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusBadGateway},
	}, s.completeSignIn)
	huma.Register(api, huma.Operation{
		OperationID: "sign-out-server", Method: http.MethodDelete, Path: "/servers/{id}/oauth",
		Summary: "Delete the stored OAuth token of a server", Tags: []string{"servers"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound},
	}, s.signOutServer)
}

// startSignIn starts the sign-in and returns the authorization URL.
func (s *service) startSignIn(ctx context.Context, in *IDInput) (*StartSignInOutput, error) {
	// u holds the authorization URL.
	u, err := s.Upstream.BeginSignIn(ctx, in.ID, s.publicURL(ctx))
	switch {
	case err == nil:
	case errors.Is(err, sql.ErrNoRows):
		return nil, huma.Error404NotFound("server not found")
	case errors.Is(err, upstream.ErrNotOAuth):
		return nil, huma.Error409Conflict("The server does not use OAuth.")
	case errors.Is(err, upstream.ErrNoChallenge):
		return nil, huma.Error502BadGateway("The server did not ask for authorization.")
	default:
		slog.Warn("start server sign-in", "server", in.ID, "error", err)
		return nil, huma.Error502BadGateway("Sign-in could not start. The gateway log has the cause.")
	}
	// out holds the response.
	out := &StartSignInOutput{}
	out.Body.AuthorizationURL = u
	return out, nil
}

// completeSignIn parses code, state, and iss from the pasted redirect URL
// and completes the sign-in of the server.
func (s *service) completeSignIn(ctx context.Context, in *CompleteSignInInput) (*struct{}, error) {
	if _, err := s.Store.GetServer(ctx, in.ID); err != nil {
		return nil, notFound(err, "server")
	}
	// u holds the parsed redirect URL.
	u, err := url.Parse(strings.TrimSpace(in.Body.RedirectURL))
	if err != nil {
		return nil, fieldError("body.redirectUrl", "Paste the full address from the browser address bar.")
	}
	// q holds the query parameters of the redirect.
	q := u.Query()
	// state, code, and denied hold the authorization response.
	state, code, denied := q.Get("state"), q.Get("code"), q.Get("error")
	if state != "" && code == "" && denied != "" {
		// A denial ends the waiting flow, so it does not wait for its timeout.
		_, _ = s.Upstream.CompleteSignIn(in.ID, state, "", q.Get("iss"))
		return nil, fieldError("body.redirectUrl", "The authorization server returned "+oauthErrorCode(denied)+".")
	}
	if state == "" || code == "" {
		return nil, fieldError("body.redirectUrl", "The address has no code or state. Paste the address of the page after the approval.")
	}
	if _, err := s.Upstream.CompleteSignIn(in.ID, state, code, q.Get("iss")); err != nil {
		return nil, signInError(in.ID, err)
	}
	return nil, nil
}

// signInError maps a failed CompleteSignIn to an API error. The cause goes
// to the log only, because it can hold authorization server responses.
func signInError(serverID string, err error) error {
	if errors.Is(err, upstream.ErrUnknownSignIn) {
		return huma.Error404NotFound("The sign-in expired or is unknown. Start the sign-in again.")
	}
	slog.Warn("complete server sign-in", "server", serverID, "error", err)
	return huma.Error502BadGateway("The authorization server did not accept the sign-in. The gateway log has the cause.")
}

// signOutServer deletes the stored token and restarts the server.
func (s *service) signOutServer(ctx context.Context, in *IDInput) (*struct{}, error) {
	// row holds the stored server for the slug and the 404 check.
	row, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	if err := s.Upstream.SignOut(ctx, in.ID); err != nil {
		return nil, err
	}
	s.audit(ctx, "server.signed_out", "server", in.ID, "Server "+row.Slug+" signed out")
	return nil, nil
}

// oauthTargetChanged reports a spec change that makes the stored OAuth token
// invalid: the old spec used OAuth, and the new spec does not, or names
// another URL or client ID. An undecodable old spec counts as changed.
func oauthTargetChanged(oldRaw string, next upstream.ServerSpec) bool {
	// old holds the stored spec.
	var old upstream.ServerSpec
	if err := json.Unmarshal([]byte(oldRaw), &old); err != nil {
		return true
	}
	if old.Remote == nil || old.Remote.Auth.Type != upstream.AuthTypeOAuth {
		return false
	}
	return next.Remote == nil || next.Remote.Auth.Type != upstream.AuthTypeOAuth ||
		next.Remote.URL != old.Remote.URL || next.Remote.Auth.ClientID != old.Remote.Auth.ClientID
}

// oauthErrorCode keeps the characters of an OAuth error code (RFC 6749
// section 4.1.2.1) and at most 64 of them, so a crafted value cannot inject
// text into a message or a URL.
func oauthErrorCode(raw string) string {
	// b collects the kept characters.
	var b strings.Builder
	// r holds one character of the raw value.
	for _, r := range raw {
		if b.Len() >= 64 {
			break
		}
		if r == '_' || r == '-' || r == '.' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "an error"
	}
	return b.String()
}

// mountOAuthRoutes adds the unauthenticated OAuth client routes: the client
// ID metadata document and the redirect target of the authorization server.
func (s *service) mountOAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /oauth/client-metadata.json", s.clientMetadata)
	mux.HandleFunc("GET /oauth/callback", s.oauthCallback)
}

// clientMetadata serves the client ID metadata document of the gateway.
func (s *service) clientMetadata(w http.ResponseWriter, r *http.Request) {
	// base holds the public URL without a trailing slash.
	base := strings.TrimSuffix(s.publicURL(r.Context()), "/")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"client_id":                  base + "/oauth/client-metadata.json",
		"client_name":                "Signalbox",
		"redirect_uris":              []string{base + "/oauth/callback"},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

// oauthCallback completes a sign-in from the authorization server redirect
// and sends the browser to the server page with the outcome.
func (s *service) oauthCallback(w http.ResponseWriter, r *http.Request) {
	// q holds the authorization response.
	q := r.URL.Query()
	// code is empty when the authorization server denied access.
	code := q.Get("code")
	// serverID holds the server of the flow; err reports the outcome.
	serverID, err := s.Upstream.CompleteSignIn("", q.Get("state"), code, q.Get("iss"))
	if errors.Is(err, upstream.ErrUnknownSignIn) {
		http.Redirect(w, r, "/servers?signin=error", http.StatusFound)
		return
	}
	// target holds the server page.
	target := "/servers/" + url.PathEscape(serverID)
	if err == nil {
		http.Redirect(w, r, target+"?signin=ok", http.StatusFound)
		return
	}
	// message is the short failure text for the page.
	message := "The authorization server did not accept the sign-in."
	if code == "" {
		message = "The authorization server returned " + oauthErrorCode(q.Get("error")) + "."
	} else {
		slog.Warn("oauth callback sign-in", "server", serverID, "error", err)
	}
	http.Redirect(w, r, target+"?signin=error&message="+url.QueryEscape(message), http.StatusFound)
}
