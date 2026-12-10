// Registry credential operations of the admin API: the user name and the
// secret that holds the password for one container registry.
package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/store"
	"signalbox/internal/store/db"
)

// RegistryCredential is one registry login. It references the password
// secret and never carries the password.
type RegistryCredential struct {
	// ID is the credential ID.
	ID string `json:"id"`
	// Registry is the registry host, with an optional port.
	Registry string `json:"registry"`
	// Username is the registry user name.
	Username string `json:"username"`
	// SecretID is the secret that holds the password.
	SecretID string `json:"secretId"`
	// SecretName is the name of that secret.
	SecretName string `json:"secretName"`
	// UpdatedAt is the last change time.
	UpdatedAt time.Time `json:"updatedAt"`
}

// RegistryCredentialBody is the writable part of a registry credential.
type RegistryCredentialBody struct {
	// Registry is the registry host, with an optional port, such as ghcr.io or registry.example.com:5000.
	Registry string `json:"registry" pattern:"^[a-z0-9.-]+(:[0-9]+)?$" maxLength:"255"`
	// Username is the registry user name.
	Username string `json:"username" minLength:"1" maxLength:"255"`
	// SecretID is the secret that holds the password.
	SecretID string `json:"secretId" minLength:"1"`
}

// RegistryCredentialOutput wraps one credential.
type RegistryCredentialOutput struct {
	// Body holds the credential.
	Body RegistryCredential
}

// RegistryCredentialListOutput wraps the credential list.
type RegistryCredentialListOutput struct {
	// Body holds the credentials ordered by registry.
	Body []RegistryCredential
}

// CreateRegistryCredentialInput is the create-registry-credential request.
type CreateRegistryCredentialInput struct {
	// Body holds the registry, user name, and password secret.
	Body RegistryCredentialBody
}

// UpdateRegistryCredentialInput is the update-registry-credential request.
type UpdateRegistryCredentialInput struct {
	// ID is the credential ID.
	ID string `path:"id"`
	// Body holds the new registry, user name, and password secret.
	Body RegistryCredentialBody
}

// registerRegistries registers the /registries operations.
func (s *service) registerRegistries(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-registry-credentials", Method: http.MethodGet, Path: "/registries",
		Summary: "List registry credentials", Tags: []string{"registries"}, Security: authed,
	}, s.listRegistryCredentials)
	huma.Register(api, huma.Operation{
		OperationID: "create-registry-credential", Method: http.MethodPost, Path: "/registries",
		Summary: "Create a registry credential", Tags: []string{"registries"}, Security: authed,
		DefaultStatus: http.StatusCreated, Errors: []int{http.StatusConflict, http.StatusUnprocessableEntity},
	}, s.createRegistryCredential)
	huma.Register(api, huma.Operation{
		OperationID: "update-registry-credential", Method: http.MethodPut, Path: "/registries/{id}",
		Summary: "Replace a registry credential", Tags: []string{"registries"}, Security: authed,
		Errors: []int{http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
	}, s.updateRegistryCredential)
	huma.Register(api, huma.Operation{
		OperationID: "delete-registry-credential", Method: http.MethodDelete, Path: "/registries/{id}",
		Summary: "Delete a registry credential", Tags: []string{"registries"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound},
	}, s.deleteRegistryCredential)
}

// registryOf converts a stored credential to the API type; names maps secret
// IDs to secret names.
func registryOf(row db.RegistryCredential, names map[string]string) RegistryCredential {
	return RegistryCredential{
		ID: row.ID, Registry: row.Registry, Username: row.Username,
		SecretID: row.SecretID, SecretName: names[row.SecretID], UpdatedAt: unixTime(row.UpdatedAt),
	}
}

// secretNames maps every secret ID to its name.
func (s *service) secretNames(ctx context.Context) (map[string]string, error) {
	// metas holds all secret metadata.
	metas, err := s.Store.ListSecrets(ctx)
	if err != nil {
		return nil, err
	}
	// names holds the ID to name map.
	names := make(map[string]string, len(metas))
	// m holds one secret metadata row.
	for _, m := range metas {
		names[m.ID] = m.Name
	}
	return names, nil
}

// registryByID returns one credential by ID, or a 404 problem.
func (s *service) registryByID(ctx context.Context, id string) (RegistryCredential, error) {
	// row holds the stored credential.
	row, err := s.Store.GetRegistryCredential(ctx, id)
	if err != nil {
		return RegistryCredential{}, notFound(err, "registry credential")
	}
	// names maps secret IDs to names.
	names, err := s.secretNames(ctx)
	if err != nil {
		return RegistryCredential{}, err
	}
	return registryOf(row, names), nil
}

// registryError maps credential write errors to problems.
func registryError(err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return huma.Error404NotFound("registry credential not found")
	case errors.Is(err, store.ErrRegistryTaken):
		return huma.Error409Conflict("registry credential already exists", &huma.ErrorDetail{Location: "body.registry", Message: "already has a credential"})
	case errors.Is(err, store.ErrRegistrySecretMissing):
		return fieldError("body.secretId", "secret not found")
	}
	return err
}

// listRegistryCredentials returns all credentials ordered by registry.
func (s *service) listRegistryCredentials(ctx context.Context, _ *struct{}) (*RegistryCredentialListOutput, error) {
	// rows holds the stored credentials.
	rows, err := s.Store.ListRegistryCredentials(ctx)
	if err != nil {
		return nil, err
	}
	// names maps secret IDs to names.
	names, err := s.secretNames(ctx)
	if err != nil {
		return nil, err
	}
	// out holds the response list, never nil.
	out := make([]RegistryCredential, 0, len(rows))
	// row holds one stored credential.
	for _, row := range rows {
		out = append(out, registryOf(row, names))
	}
	return &RegistryCredentialListOutput{Body: out}, nil
}

// createRegistryCredential stores a credential for one registry.
func (s *service) createRegistryCredential(ctx context.Context, in *CreateRegistryCredentialInput) (*RegistryCredentialOutput, error) {
	// id holds the new credential ID.
	id, err := s.Store.CreateRegistryCredential(ctx, store.RegistryCredentialParams(in.Body))
	if err != nil {
		return nil, registryError(err)
	}
	// cred holds the stored credential for the response.
	cred, err := s.registryByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.audit(ctx, "registry.created", "registry", id, "Registry credential for "+cred.Registry+" created")
	return &RegistryCredentialOutput{Body: cred}, nil
}

// updateRegistryCredential replaces the fields of one credential.
func (s *service) updateRegistryCredential(ctx context.Context, in *UpdateRegistryCredentialInput) (*RegistryCredentialOutput, error) {
	if err := s.Store.UpdateRegistryCredential(ctx, in.ID, store.RegistryCredentialParams(in.Body)); err != nil {
		return nil, registryError(err)
	}
	// cred holds the stored credential for the response.
	cred, err := s.registryByID(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	s.audit(ctx, "registry.updated", "registry", in.ID, "Registry credential for "+cred.Registry+" updated")
	return &RegistryCredentialOutput{Body: cred}, nil
}

// deleteRegistryCredential removes one credential.
func (s *service) deleteRegistryCredential(ctx context.Context, in *IDInput) (*struct{}, error) {
	// cred holds the credential for the 404 check and the audit summary.
	cred, err := s.registryByID(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if err := s.Store.DeleteRegistryCredential(ctx, in.ID); err != nil {
		return nil, registryError(err)
	}
	s.audit(ctx, "registry.deleted", "registry", in.ID, "Registry credential for "+cred.Registry+" deleted")
	return nil, nil
}
