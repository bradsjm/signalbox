package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/store"
	"signalbox/internal/upstream"
)

// Secret describes one stored secret. It never carries the value.
type Secret struct {
	// ID is the secret ID that server specs reference.
	ID string `json:"id"`
	// Name is the unique secret name.
	Name string `json:"name"`
	// CreatedAt is the creation time.
	CreatedAt time.Time `json:"createdAt"`
	// UpdatedAt is the last value or name change time.
	UpdatedAt time.Time `json:"updatedAt"`
	// UsedBy lists the slugs of the servers that reference the secret.
	UsedBy []string `json:"usedBy"`
	// UsedByRegistries lists the registry hosts whose credential uses the secret as its password.
	UsedByRegistries []string `json:"usedByRegistries"`
}

// SecretOutput wraps one secret.
type SecretOutput struct {
	// Body holds the secret metadata.
	Body Secret
}

// SecretListOutput wraps the secret list.
type SecretListOutput struct {
	// Body holds the secrets ordered by name.
	Body []Secret
}

// CreateSecretInput is the create-secret request.
type CreateSecretInput struct {
	// Body holds the name and the value to store.
	Body struct {
		// Name is the unique secret name.
		Name string `json:"name" minLength:"1" maxLength:"128"`
		// Value is the secret value; it is never returned.
		Value string `json:"value" minLength:"1"`
	}
}

// SecretValueInput is the update-value request.
type SecretValueInput struct {
	// ID is the secret ID.
	ID string `path:"id"`
	// Body holds the new value.
	Body struct {
		// Value is the new secret value; it is never returned.
		Value string `json:"value" minLength:"1"`
	}
}

// SecretRenameInput is the rename request.
type SecretRenameInput struct {
	// ID is the secret ID.
	ID string `path:"id"`
	// Body holds the new name.
	Body struct {
		// Name is the new unique secret name.
		Name string `json:"name" minLength:"1" maxLength:"128"`
	}
}

// IDInput selects one resource by ID.
type IDInput struct {
	// ID is the resource ID.
	ID string `path:"id"`
}

// registerSecrets registers the /secrets operations.
func (s *service) registerSecrets(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-secrets", Method: http.MethodGet, Path: "/secrets",
		Summary: "List secret metadata", Tags: []string{"secrets"}, Security: authed,
	}, s.listSecrets)
	huma.Register(api, huma.Operation{
		OperationID: "create-secret", Method: http.MethodPost, Path: "/secrets",
		Summary: "Create a secret", Tags: []string{"secrets"}, Security: authed,
		DefaultStatus: http.StatusCreated, Errors: []int{http.StatusConflict},
	}, s.createSecret)
	huma.Register(api, huma.Operation{
		OperationID: "update-secret-value", Method: http.MethodPut, Path: "/secrets/{id}/value",
		Summary: "Replace a secret value", Tags: []string{"secrets"}, Security: authed,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.updateSecretValue)
	huma.Register(api, huma.Operation{
		OperationID: "rename-secret", Method: http.MethodPatch, Path: "/secrets/{id}",
		Summary: "Rename a secret", Tags: []string{"secrets"}, Security: authed,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.renameSecret)
	huma.Register(api, huma.Operation{
		OperationID: "delete-secret", Method: http.MethodDelete, Path: "/secrets/{id}",
		Summary: "Delete a secret that no server or registry credential references", Tags: []string{"secrets"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.deleteSecret)
}

// specSecretIDs returns the secret IDs that a server spec JSON references in
// env, headers, remote auth, or the OAuth client secret; an undecodable spec
// references none.
func specSecretIDs(raw string) []string {
	// spec holds the decoded spec.
	var spec upstream.ServerSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return nil
	}
	// ids holds the secret IDs of this spec.
	var ids []string
	// v holds one env entry.
	for _, v := range spec.Env {
		ids = append(ids, v.SecretID)
	}
	if spec.Remote != nil {
		// h holds one header entry.
		for _, h := range spec.Remote.Headers {
			ids = append(ids, h.SecretID)
		}
		ids = append(ids, spec.Remote.Auth.SecretID, spec.Remote.Auth.ClientSecretID)
	}
	return ids
}

// secretRefs holds the users of each secret, by secret ID.
type secretRefs struct {
	// servers maps secret IDs to the sorted slugs of the servers that reference them.
	servers map[string][]string
	// registries maps secret IDs to the sorted hosts of the registry credentials that use them.
	registries map[string][]string
}

// secretUsers returns the users of each secret: the servers whose spec
// references it in env, headers, remote auth, or the OAuth client secret,
// and the registry credentials that use it as their password. Both block a
// delete of the secret.
func (s *service) secretUsers(ctx context.Context) (secretRefs, error) {
	// rows holds every server row.
	rows, err := s.Store.ListServers(ctx)
	if err != nil {
		return secretRefs{}, err
	}
	// creds holds every registry credential.
	creds, err := s.Store.ListRegistryCredentials(ctx)
	if err != nil {
		return secretRefs{}, err
	}
	// users maps secret IDs to referencing slugs.
	users := map[string][]string{}
	// row holds one server row for the reference scan.
	for _, row := range rows {
		// ids holds the secret IDs of this spec.
		ids := specSecretIDs(row.Spec)
		// seen avoids listing a slug twice for one secret.
		seen := map[string]bool{}
		// id holds one referenced secret ID.
		for _, id := range ids {
			if id != "" && !seen[id] {
				seen[id] = true
				users[id] = append(users[id], row.Slug)
			}
		}
	}
	// registries maps secret IDs to the hosts of the credentials that use them.
	registries := map[string][]string{}
	// c holds one registry credential.
	for _, c := range creds {
		registries[c.SecretID] = append(registries[c.SecretID], c.Registry)
	}
	// list holds the users of one secret for sorting.
	for _, list := range users {
		sort.Strings(list)
	}
	// list holds the registry hosts of one secret for sorting.
	for _, list := range registries {
		sort.Strings(list)
	}
	return secretRefs{servers: users, registries: registries}, nil
}

// secretOf converts vault metadata and its users to the response type. Both
// user lists stay JSON arrays when nothing uses the secret.
func secretOf(m store.SecretMeta, users secretRefs) Secret {
	// usedBy holds the server slugs.
	usedBy := users.servers[m.ID]
	if usedBy == nil {
		usedBy = []string{}
	}
	// registries holds the registry hosts.
	registries := users.registries[m.ID]
	if registries == nil {
		registries = []string{}
	}
	return Secret{ID: m.ID, Name: m.Name, CreatedAt: unixTime(m.CreatedAt), UpdatedAt: unixTime(m.UpdatedAt), UsedBy: usedBy, UsedByRegistries: registries}
}

// secretByID returns the metadata of one secret, or a 404 problem.
func (s *service) secretByID(ctx context.Context, id string) (Secret, error) {
	// metas holds all secret metadata.
	metas, err := s.Store.ListSecrets(ctx)
	if err != nil {
		return Secret{}, err
	}
	// users holds the users of each secret.
	users, err := s.secretUsers(ctx)
	if err != nil {
		return Secret{}, err
	}
	// m holds one secret metadata row.
	for _, m := range metas {
		if m.ID == id {
			return secretOf(m, users), nil
		}
	}
	return Secret{}, huma.Error404NotFound("secret not found")
}

// vaultError maps vault errors to problems.
func vaultError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return huma.Error404NotFound("secret not found")
	case errors.Is(err, store.ErrSecretInUse):
		return huma.Error409Conflict("secret is used by a server")
	case errors.Is(err, store.ErrSecretInRegistry):
		return huma.Error409Conflict("secret is used by a registry credential")
	case errors.Is(err, store.ErrSecretNameTaken):
		return huma.Error409Conflict("secret name already taken")
	case errors.Is(err, store.ErrKeyMismatch):
		return huma.Error409Conflict("master key does not match stored secrets")
	}
	return err
}

// listSecrets returns all secret metadata.
func (s *service) listSecrets(ctx context.Context, _ *struct{}) (*SecretListOutput, error) {
	// metas holds all secret metadata.
	metas, err := s.Store.ListSecrets(ctx)
	if err != nil {
		return nil, err
	}
	// users holds the users of each secret.
	users, err := s.secretUsers(ctx)
	if err != nil {
		return nil, err
	}
	// out holds the list response.
	out := &SecretListOutput{Body: make([]Secret, 0, len(metas))}
	// m holds one secret metadata row.
	for _, m := range metas {
		out.Body = append(out.Body, secretOf(m, users))
	}
	return out, nil
}

// createSecret stores a new secret and returns its metadata.
func (s *service) createSecret(ctx context.Context, in *CreateSecretInput) (*SecretOutput, error) {
	// id holds the new secret ID.
	id, err := s.Store.CreateSecret(ctx, in.Body.Name, in.Body.Value)
	if err != nil {
		return nil, vaultError(err)
	}
	// sec holds the stored metadata.
	sec, err := s.secretByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.audit(ctx, "secret.created", "secret", id, "Secret "+sec.Name+" created")
	return &SecretOutput{Body: sec}, nil
}

// updateSecretValue replaces the encrypted value of one secret.
func (s *service) updateSecretValue(ctx context.Context, in *SecretValueInput) (*SecretOutput, error) {
	if err := s.Store.UpdateSecretValue(ctx, in.ID, in.Body.Value); err != nil {
		return nil, vaultError(err)
	}
	// sec holds the updated metadata.
	sec, err := s.secretByID(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	s.audit(ctx, "secret.updated", "secret", in.ID, "Secret "+sec.Name+" value changed")
	return &SecretOutput{Body: sec}, nil
}

// renameSecret changes the name of one secret.
func (s *service) renameSecret(ctx context.Context, in *SecretRenameInput) (*SecretOutput, error) {
	if err := s.Store.RenameSecret(ctx, in.ID, in.Body.Name); err != nil {
		return nil, vaultError(err)
	}
	// sec holds the renamed metadata.
	sec, err := s.secretByID(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	s.audit(ctx, "secret.renamed", "secret", in.ID, "Secret renamed to "+sec.Name)
	return &SecretOutput{Body: sec}, nil
}

// deleteSecret removes a secret that no server references.
func (s *service) deleteSecret(ctx context.Context, in *IDInput) (*struct{}, error) {
	// sec holds the metadata for the 404 check and the audit summary.
	sec, err := s.secretByID(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	// The store scans the references and deletes in one write transaction.
	if err := s.Store.DeleteSecretUnused(ctx, in.ID, func(spec string) bool {
		return slices.Contains(specSecretIDs(spec), in.ID)
	}); err != nil {
		return nil, vaultError(err)
	}
	s.audit(ctx, "secret.deleted", "secret", in.ID, "Secret "+sec.Name+" deleted")
	return nil, nil
}
