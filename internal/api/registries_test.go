// Contract: registry credentials are managed through /registries without the
// password ever appearing in a response, a registry has one credential, a
// credential must name an existing secret, and a secret that a credential
// uses cannot be deleted until the credential is gone.
// Defect: a response that echoes the password, a duplicate registry that
// silently replaces a login, a dangling secret reference that fails a pull
// later, or a secret delete that breaks every private pull.
// No stronger test covers this: the store has no HTTP layer, and the secret
// tests only cover references from server specs.
package api

import (
	"net/http"
	"testing"
)

func TestRegistries_LifecycleAndSecretGuard(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// password is the value that no response may contain.
	const password = "ghp-REGISTRY-PASSWORD-4421"
	var sec struct {
		ID string `json:"id"`
	}
	if r := e.do(http.MethodPost, "/api/v1/secrets", map[string]string{"name": "ghcr password", "value": password}, cookie); r.status != http.StatusCreated {
		t.Fatalf("create secret status = %d: %s", r.status, r.body)
	} else {
		r.decode(t, &sec)
	}
	// create posts one credential body.
	create := func(registry, secretID string) resp {
		return e.do(http.MethodPost, "/api/v1/registries", map[string]string{"registry": registry, "username": "octo", "secretId": secretID}, cookie)
	}
	// cred holds the created credential.
	var cred struct {
		ID         string `json:"id"`
		Registry   string `json:"registry"`
		Username   string `json:"username"`
		SecretID   string `json:"secretId"`
		SecretName string `json:"secretName"`
	}
	if r := create("ghcr.io", sec.ID); r.status != http.StatusCreated {
		t.Fatalf("create status = %d: %s", r.status, r.body)
	} else {
		r.decode(t, &cred)
	}
	if cred.Registry != "ghcr.io" || cred.Username != "octo" || cred.SecretID != sec.ID || cred.SecretName != "ghcr password" {
		t.Fatalf("created credential = %+v", cred)
	}
	if r := create("ghcr.io", sec.ID); r.status != http.StatusConflict {
		t.Fatalf("duplicate registry status = %d, want 409", r.status)
	}
	if r := create("registry.example.com:5000", "no-such-secret"); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown secret status = %d, want 422", r.status)
	}
	if r := create("GHCR.io/path", sec.ID); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid registry status = %d, want 422", r.status)
	}

	// The credential protects its secret from deletion.
	if r := e.do(http.MethodDelete, "/api/v1/secrets/"+sec.ID, nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("delete used secret status = %d, want 409", r.status)
	}

	// A credential cannot move to a registry that another credential owns.
	var other struct {
		ID string `json:"id"`
	}
	if r := create("quay.io", sec.ID); r.status != http.StatusCreated {
		t.Fatalf("second create status = %d: %s", r.status, r.body)
	} else {
		r.decode(t, &other)
	}
	if r := e.do(http.MethodPut, "/api/v1/registries/"+other.ID, map[string]string{"registry": "ghcr.io", "username": "x", "secretId": sec.ID}, cookie); r.status != http.StatusConflict {
		t.Fatalf("update to a taken registry status = %d, want 409", r.status)
	}
	if r := e.do(http.MethodPut, "/api/v1/registries/"+other.ID, map[string]string{"registry": "registry.example.com:5000", "username": "renamed", "secretId": sec.ID}, cookie); r.status != http.StatusOK {
		t.Fatalf("update status = %d: %s", r.status, r.body)
	}
	if r := e.do(http.MethodPut, "/api/v1/registries/missing", map[string]string{"registry": "a.io", "username": "x", "secretId": sec.ID}, cookie); r.status != http.StatusNotFound {
		t.Fatalf("update unknown status = %d, want 404", r.status)
	}

	// list holds the credentials ordered by registry.
	var list []struct {
		Registry string `json:"registry"`
		Username string `json:"username"`
	}
	e.do(http.MethodGet, "/api/v1/registries", nil, cookie).decode(t, &list)
	if len(list) != 2 || list[0].Registry != "ghcr.io" || list[1].Registry != "registry.example.com:5000" || list[1].Username != "renamed" {
		t.Fatalf("list = %+v, want ghcr.io then registry.example.com:5000 (renamed)", list)
	}

	// Deleting both credentials frees the secret.
	for _, id := range []string{cred.ID, other.ID} {
		if r := e.do(http.MethodDelete, "/api/v1/registries/"+id, nil, cookie); r.status != http.StatusNoContent {
			t.Fatalf("delete credential status = %d", r.status)
		}
	}
	if r := e.do(http.MethodDelete, "/api/v1/registries/"+cred.ID, nil, cookie); r.status != http.StatusNotFound {
		t.Fatalf("delete twice status = %d, want 404", r.status)
	}
	if r := e.do(http.MethodDelete, "/api/v1/secrets/"+sec.ID, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete freed secret status = %d, want 204", r.status)
	}
	e.noneOf(password)
}
