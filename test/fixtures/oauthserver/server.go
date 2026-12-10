// Package oauthserver is a test fixture: one HTTP server that is an OAuth
// protected MCP resource and its authorization server. It serves protected
// resource metadata, authorization server metadata, dynamic client
// registration, and a token endpoint, and records every registration and
// token request. Every token it issues contains a marker string, so tests can
// prove that no token reaches a log, an API response, or the database in
// plaintext.
package oauthserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// GoodCode is the only authorization code that the token endpoint accepts.
const GoodCode = "good-code"

// DCRClientID is the client ID that dynamic client registration returns.
const DCRClientID = "dcr-client"

// TokenRequest is one recorded token endpoint request.
type TokenRequest struct {
	// GrantType is authorization_code or refresh_token.
	GrantType string
	// ClientID is the client ID from basic auth or the form.
	ClientID string
	// ClientSecret is the client secret from basic auth or the form.
	ClientSecret string
}

// Server is the protected MCP resource and its authorization server.
type Server struct {
	// Server is the running HTTP server.
	*httptest.Server
	// marker is part of every issued token.
	marker string
	// mu guards the fields below.
	mu sync.Mutex
	// cimd advertises client ID metadata document support.
	cimd bool
	// expiresIn is the lifetime of issued access tokens in seconds.
	expiresIn int
	// refreshError is the OAuth error code that refresh requests get, empty to accept them.
	refreshError string
	// refreshStatus is the HTTP status of a non-OAuth refresh failure, such as
	// 503 from an outage; 0 accepts refresh requests.
	refreshStatus int
	// onChallenge runs before the MCP endpoint answers HTTP 401; nil runs nothing.
	onChallenge func()
	// registrations counts dynamic client registrations.
	registrations int
	// tokens holds every token request in order.
	tokens []TokenRequest
	// issued counts issued access tokens.
	issued int
	// access is the access token that the MCP endpoint accepts, empty before the first.
	access string
}

// New starts the fixture. Every token it issues contains marker.
func New(marker string) *Server {
	// s holds the fixture under construction.
	s := &Server{marker: marker, expiresIn: 3600}
	// mcpHandler serves an empty MCP server to requests with the valid token.
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return mcp.NewServer(&mcp.Implementation{Name: "oauth-target", Version: "1"}, nil)
	}, nil)
	// mux routes the resource and authorization server endpoints.
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		// ok reports a request with the current access token.
		ok := s.access != "" && r.Header.Get("Authorization") == "Bearer "+s.access
		// hook holds the challenge hook, called without the lock.
		hook := s.onChallenge
		s.mu.Unlock()
		if !ok {
			if hook != nil {
				hook()
			}
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource/mcp"`, s.URL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mcpHandler.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"resource": s.URL + "/mcp", "authorization_servers": []string{s.URL}})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		// cimd holds the advertised metadata document support.
		cimd := s.cimd
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer": s.URL, "authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token",
			"registration_endpoint": s.URL + "/register", "response_types_supported": []string{"code"},
			"code_challenge_methods_supported": []string{"S256"}, "client_id_metadata_document_supported": cimd,
			"token_endpoint_auth_methods_supported": []string{"client_secret_post", "none"},
		})
	})
	mux.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		// meta holds the requested registration metadata.
		var meta map[string]any
		_ = json.NewDecoder(r.Body).Decode(&meta)
		s.mu.Lock()
		s.registrations++
		s.mu.Unlock()
		meta["client_id"] = DCRClientID
		writeJSON(w, http.StatusCreated, meta)
	})
	mux.HandleFunc("POST /token", s.token)
	s.Server = httptest.NewServer(mux)
	return s
}

// token exchanges GoodCode or the issued refresh token for a new access token.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	// req holds the recorded request.
	req := TokenRequest{GrantType: r.PostForm.Get("grant_type"), ClientID: r.PostForm.Get("client_id"), ClientSecret: r.PostForm.Get("client_secret")}
	if id, secret, ok := r.BasicAuth(); ok {
		req.ClientID, req.ClientSecret = id, secret
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = append(s.tokens, req)
	// valid reports an accepted grant.
	valid := (req.GrantType == "authorization_code" && r.PostForm.Get("code") == GoodCode) ||
		(req.GrantType == "refresh_token" && r.PostForm.Get("refresh_token") == "rt-"+s.marker)
	if !valid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	if req.GrantType == "refresh_token" && s.refreshStatus != 0 {
		http.Error(w, "token endpoint unavailable", s.refreshStatus)
		return
	}
	if req.GrantType == "refresh_token" && s.refreshError != "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": s.refreshError})
		return
	}
	s.issued++
	s.access = fmt.Sprintf("at-%d-%s", s.issued, s.marker)
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": s.access, "token_type": "Bearer", "refresh_token": "rt-" + s.marker, "expires_in": s.expiresIn,
	})
}

// writeJSON writes one JSON response.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// SetCIMD sets whether the metadata advertises client ID metadata documents.
func (s *Server) SetCIMD(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cimd = on
}

// SetExpiresIn sets the lifetime of the access tokens issued next, in seconds.
func (s *Server) SetExpiresIn(seconds int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expiresIn = seconds
}

// SetRefreshError makes the token endpoint reject refresh requests with the
// OAuth error code, such as invalid_client; an empty code accepts them again.
func (s *Server) SetRefreshError(code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshError = code
}

// SetRefreshStatus makes the token endpoint fail refresh requests with an
// HTTP status and a plain text body, which carries no OAuth error code; 0
// accepts them again.
func (s *Server) SetRefreshStatus(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshStatus = status
}

// SetChallengeHook sets a function that runs before each HTTP 401 of the MCP
// endpoint, so a test can hold a challenge; nil removes it.
func (s *Server) SetChallengeHook(hook func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onChallenge = hook
}

// Registrations returns the number of dynamic client registrations.
func (s *Server) Registrations() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.registrations
}

// TokenRequests returns a copy of the recorded token requests.
func (s *Server) TokenRequests() []TokenRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]TokenRequest(nil), s.tokens...)
}

// Access returns the access token that the MCP endpoint accepts.
func (s *Server) Access() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.access
}
