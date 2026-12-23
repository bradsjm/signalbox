package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/oklog/ulid/v2"

	"signalbox/internal/store"
	"signalbox/internal/store/db"
)

// tokenPrefixLen is the number of leading token characters kept for display.
const tokenPrefixLen = 8

// anonymousClientID is the ID of the built-in client for auth mode none.
const anonymousClientID = "anonymous"

// Client is one downstream client without its token.
type Client struct {
	// ID is the client ID.
	ID string `json:"id"`
	// Name is the client name.
	Name string `json:"name"`
	// Description describes the client.
	Description string `json:"description"`
	// ProfileID is the profile that filters the client's tools.
	ProfileID string `json:"profileId"`
	// Exposure controls how the client sees profile tools: auto, direct, or deferred.
	Exposure string `json:"exposure" enum:"auto,direct,deferred"`
	// TokenPrefix is the first characters of the token, for recognition.
	TokenPrefix string `json:"tokenPrefix"`
	// LastSeenAt is the last authenticated request time, when known.
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty"`
	// RevokedAt is the revocation time, when revoked.
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
	// CreatedAt is the creation time.
	CreatedAt time.Time `json:"createdAt"`
}

// ClientWithToken is a client with its token, returned once at creation or rotation.
type ClientWithToken struct {
	// Client holds the client fields.
	Client
	// Token is the bearer token. It is shown once and cannot be read again.
	Token string `json:"token"`
}

// ClientBody is the editable part of a client.
type ClientBody struct {
	// Name is the client name.
	Name string `json:"name" minLength:"1" maxLength:"128"`
	// Description describes the client.
	Description string `json:"description,omitempty"`
	// ProfileID is the profile that filters the client's tools.
	ProfileID string `json:"profileId" minLength:"1"`
	// Exposure controls how the client sees profile tools: auto, direct, or deferred; omitted keeps the stored value.
	Exposure string `json:"exposure,omitempty" enum:"auto,direct,deferred"`
}

// ClientOutput wraps one client.
type ClientOutput struct {
	// Body holds the client.
	Body Client
}

// ClientTokenOutput wraps one client with its token.
type ClientTokenOutput struct {
	// Body holds the client and its one-time token.
	Body ClientWithToken
}

// ClientListOutput wraps the client list.
type ClientListOutput struct {
	// Body holds the clients ordered by name.
	Body []Client
}

// CreateClientInput is the create-client request.
type CreateClientInput struct {
	// Body holds the new client.
	Body ClientBody
}

// UpdateClientInput is the update-client request.
type UpdateClientInput struct {
	// ID is the client ID.
	ID string `path:"id"`
	// Body holds the new name, description, and profile.
	Body ClientBody
}

// registerClients registers the /clients operations.
func (s *service) registerClients(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-clients", Method: http.MethodGet, Path: "/clients",
		Summary: "List clients", Tags: []string{"clients"}, Security: authed,
	}, s.listClients)
	huma.Register(api, huma.Operation{
		OperationID: "create-client", Method: http.MethodPost, Path: "/clients",
		Summary: "Create a client and return its token once", Tags: []string{"clients"}, Security: authed,
		DefaultStatus: http.StatusCreated,
	}, s.createClient)
	huma.Register(api, huma.Operation{
		OperationID: "get-client", Method: http.MethodGet, Path: "/clients/{id}",
		Summary: "Get a client", Tags: []string{"clients"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.getClient)
	huma.Register(api, huma.Operation{
		OperationID: "update-client", Method: http.MethodPut, Path: "/clients/{id}",
		Summary: "Change the name, description, profile, or exposure of a client", Tags: []string{"clients"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.updateClient)
	huma.Register(api, huma.Operation{
		OperationID: "delete-client", Method: http.MethodDelete, Path: "/clients/{id}",
		Summary: "Delete a client and revoke its token", Tags: []string{"clients"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.deleteClient)
	huma.Register(api, huma.Operation{
		OperationID: "rotate-client-token", Method: http.MethodPost, Path: "/clients/{id}/rotate",
		Summary: "Replace the token of a client and return the new one once", Tags: []string{"clients"}, Security: authed,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.rotateClient)
}

// clientOf converts a client row to the response type.
func clientOf(row db.Client) Client {
	return Client{
		ID: row.ID, Name: row.Name, Description: row.Description, ProfileID: row.ProfileID, Exposure: row.Exposure,
		TokenPrefix: row.TokenPrefix, LastSeenAt: optTime(row.LastSeenAt), RevokedAt: optTime(row.RevokedAt),
		CreatedAt: unixTime(row.CreatedAt),
	}
}

// newToken returns a new client token "sb_" plus 32 random bytes in base64url,
// with its SHA-256 hash and display prefix.
func newToken() (token string, hash []byte, prefix string, err error) {
	// raw holds the random token bytes.
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return "", nil, "", err
	}
	token = "sb_" + base64.RawURLEncoding.EncodeToString(raw)
	// sum holds the digest that the store keeps instead of the token.
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], token[:tokenPrefixLen], nil
}

// requireProfile reports a 422 at body.profileId when the profile is unknown.
func (s *service) requireProfile(ctx context.Context, id string) error {
	if _, err := s.Store.GetProfile(ctx, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fieldError("body.profileId", "unknown profile")
		}
		return err
	}
	return nil
}

// postCommitTimeout bounds the work that follows a committed store write.
const postCommitTimeout = 30 * time.Second

// postCommitContext returns a bounded context that a client disconnect cannot
// cancel. The work that follows a committed write must finish, or a revoked
// token stays valid.
func postCommitContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), postCommitTimeout)
}

// reloadAndDisconnect refreshes the token cache and ends the sessions of one
// client. It runs after a committed write, so a cancelled request cannot skip it.
func (s *service) reloadAndDisconnect(ctx context.Context, clientID string) error {
	// reloadCtx outlives a request that is cancelled after the commit.
	reloadCtx, cancel := postCommitContext(ctx)
	defer cancel()
	if err := s.Policy.Reload(reloadCtx); err != nil {
		return err
	}
	s.Gateway.DisconnectClient(clientID)
	return nil
}

// listClients returns all clients.
func (s *service) listClients(ctx context.Context, _ *struct{}) (*ClientListOutput, error) {
	// rows holds every client row.
	rows, err := s.Store.ListClients(ctx)
	if err != nil {
		return nil, err
	}
	// out holds the list response.
	out := &ClientListOutput{Body: make([]Client, 0, len(rows))}
	// row holds one client row.
	for _, row := range rows {
		out.Body = append(out.Body, clientOf(row))
	}
	return out, nil
}

// getClient returns one client.
func (s *service) getClient(ctx context.Context, in *IDInput) (*ClientOutput, error) {
	// row holds the stored client.
	row, err := s.Store.GetClient(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "client")
	}
	return &ClientOutput{Body: clientOf(row)}, nil
}

// createClient stores a client with a new token and returns the token once.
func (s *service) createClient(ctx context.Context, in *CreateClientInput) (*ClientTokenOutput, error) {
	if err := s.requireProfile(ctx, in.Body.ProfileID); err != nil {
		return nil, err
	}
	// token, hash, and prefix hold the new credential.
	token, hash, prefix, err := newToken()
	if err != nil {
		return nil, err
	}
	// id holds the new client ID.
	id := ulid.Make().String()
	if err := s.Store.CreateClient(ctx, store.CreateClientParams{
		ID: id, Name: in.Body.Name, Description: in.Body.Description, ProfileID: in.Body.ProfileID, Exposure: in.Body.Exposure,
		TokenHash: hash, TokenPrefix: prefix,
	}); err != nil {
		return nil, err
	}
	if err := s.reloadAndDisconnect(ctx, id); err != nil {
		return nil, err
	}
	s.audit(ctx, "client.created", "client", id, "Client "+in.Body.Name+" created")
	// row holds the stored client for the response.
	row, err := s.Store.GetClient(ctx, id)
	if err != nil {
		return nil, err
	}
	return &ClientTokenOutput{Body: ClientWithToken{Client: clientOf(row), Token: token}}, nil
}

// updateClient changes a client and always reloads the token cache, so the
// cache never keeps a profile or exposure that the database no longer holds.
// It ends the client's sessions when the write changed the profile or exposure,
// or the cache served another route; a rename keeps them.
func (s *service) updateClient(ctx context.Context, in *UpdateClientInput) (*ClientOutput, error) {
	// An unknown client is 404 before the profile check can reject the body.
	if _, err := s.Store.GetClient(ctx, in.ID); err != nil {
		return nil, notFound(err, "client")
	}
	if err := s.requireProfile(ctx, in.Body.ProfileID); err != nil {
		return nil, err
	}
	// servedProfile, servedExposure, and cached hold the route that the token
	// cache serves to open sessions before this write.
	servedProfile, servedExposure, cached := s.Policy.ClientRoute(in.ID)
	// previousProfile and previousExposure hold the route that this write
	// replaced in the database.
	previousProfile, previousExposure, err := s.Store.UpdateClientWithExposure(ctx, in.ID, in.Body.Name, in.Body.Description, in.Body.ProfileID, in.Body.Exposure)
	if err != nil {
		return nil, notFound(err, "client")
	}
	// targetExposure holds the stored exposure after the write.
	targetExposure := in.Body.Exposure
	if targetExposure == "" {
		targetExposure = previousExposure
	}
	// reloadCtx outlives a request that is cancelled after the commit.
	reloadCtx, cancel := postCommitContext(ctx)
	defer cancel()
	if err := s.Policy.Reload(reloadCtx); err != nil {
		return nil, err
	}
	// A profile or exposure change in the database or a stale cache ends
	// sessions; a rename keeps them. Another reload between the write and this
	// one can refresh the cache, so the database comparison decides on its own.
	if previousProfile != in.Body.ProfileID || previousExposure != targetExposure || !cached ||
		servedProfile != in.Body.ProfileID || servedExposure != targetExposure {
		s.Gateway.DisconnectClient(in.ID)
	}
	s.audit(ctx, "client.updated", "client", in.ID, "Client "+in.Body.Name+" updated")
	return s.getClient(ctx, &IDInput{ID: in.ID})
}

// deleteClient removes a client and its token. The anonymous client stays.
func (s *service) deleteClient(ctx context.Context, in *IDInput) (*struct{}, error) {
	// old holds the stored client for the name.
	old, err := s.Store.GetClient(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "client")
	}
	if err := s.Store.DeleteClient(ctx, in.ID); err != nil {
		if errors.Is(err, store.ErrBuiltInClient) {
			return nil, huma.Error409Conflict("the anonymous client cannot be deleted")
		}
		return nil, notFound(err, "client")
	}
	if err := s.reloadAndDisconnect(ctx, in.ID); err != nil {
		return nil, err
	}
	s.Live.ForgetClient(in.ID)
	s.audit(ctx, "client.deleted", "client", in.ID, "Client "+old.Name+" deleted")
	return nil, nil
}

// rotateClient replaces the token; the old token stops working at once.
func (s *service) rotateClient(ctx context.Context, in *IDInput) (*ClientTokenOutput, error) {
	if in.ID == anonymousClientID {
		return nil, huma.Error409Conflict("the anonymous client has no token")
	}
	// token, hash, and prefix hold the new credential.
	token, hash, prefix, err := newToken()
	if err != nil {
		return nil, err
	}
	if err := s.Store.SetClientToken(ctx, in.ID, hash, prefix); err != nil {
		return nil, notFound(err, "client")
	}
	if err := s.reloadAndDisconnect(ctx, in.ID); err != nil {
		return nil, err
	}
	// row holds the stored client for the response and the name.
	row, err := s.Store.GetClient(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	s.audit(ctx, "client.rotated", "client", in.ID, "Token of client "+row.Name+" rotated")
	return &ClientTokenOutput{Body: ClientWithToken{Client: clientOf(row), Token: token}}, nil
}
