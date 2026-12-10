// Contract: (1) registryHost maps an image reference to the registry host
// that a credential is stored under. (2) registryAuth builds the pull auth
// from the stored credential and the decrypted password, returns nothing for
// a registry without a credential, and reports an undecryptable password as
// NeedsConfig.
// Defects: (1) a reference such as "ghcr.io/o/i" or "localhost:5000/i" that
// maps to docker.io pulls with the wrong login, and "alpine@sha256:..."
// that maps to a host breaks Docker Hub pulls; (2) an anonymous pull for a
// private image, a password sent to another registry, or a wait in Failed
// backoff instead of NeedsConfig when the secret cannot be read.
// No stronger test covers this: the docker package tests only pass an
// opaque auth string, and the manager tests never pull.
package upstream

import (
	"context"
	"errors"
	"testing"

	"github.com/moby/moby/api/pkg/authconfig"

	"signalbox/internal/store"
)

func TestRegistryHost(t *testing.T) {
	// cases lists image references with the registry host of each.
	cases := []struct{ image, want string }{
		{"alpine", "docker.io"},
		{"alpine:3.20", "docker.io"},
		{"alpine@sha256:0123456789abcdef", "docker.io"},
		{"library/alpine", "docker.io"},
		{"myorg/app:1.0", "docker.io"},
		{"ghcr.io/owner/image:tag", "ghcr.io"},
		{"registry.example.com:5000/team/app", "registry.example.com:5000"},
		{"localhost/app", "localhost"},
		{"localhost:5000/app", "localhost:5000"},
		{"localhostile/app", "docker.io"},
	}
	for _, tc := range cases {
		if got := registryHost(tc.image); got != tc.want {
			t.Errorf("registryHost(%q) = %q, want %q", tc.image, got, tc.want)
		}
	}
}

func TestRegistryAuth(t *testing.T) {
	fx := newTestFixture(t)
	ctx := context.Background()
	// passwords maps secret IDs to the password the resolver returns.
	passwords := map[string]string{}
	fx.manager.resolve = func(_ context.Context, id string) (string, error) {
		if pw, ok := passwords[id]; ok {
			return pw, nil
		}
		return "", errors.New("unreadable")
	}
	// secretID holds the secret that stores the registry password.
	secretID, err := fx.store.CreateSecret(ctx, "ghcr password", "unused-here")
	if err != nil {
		t.Fatalf("CreateSecret() = %v", err)
	}
	if _, err := fx.store.CreateRegistryCredential(ctx, store.RegistryCredentialParams{Registry: "ghcr.io", Username: "octo", SecretID: secretID}); err != nil {
		t.Fatalf("CreateRegistryCredential() = %v", err)
	}

	// No credential for the host: an anonymous pull.
	if got, err := fx.manager.registryAuth(ctx, "docker.io/library/alpine"); err != nil || got != "" {
		t.Fatalf("registryAuth(no credential) = (%q, %v), want empty and no error", got, err)
	}

	// A credential whose password does not decrypt waits in NeedsConfig.
	var ncfg *errNeedsConfig
	if _, err := fx.manager.registryAuth(ctx, "ghcr.io/owner/image:1"); !errors.As(err, &ncfg) {
		t.Fatalf("registryAuth(unreadable password) error = %v, want *errNeedsConfig", err)
	}

	// A readable password reaches the pull auth with the login of the host.
	passwords[secretID] = "pw-MARKER-1"
	encoded, err := fx.manager.registryAuth(ctx, "ghcr.io/owner/image:1")
	if err != nil {
		t.Fatalf("registryAuth() = %v", err)
	}
	got, err := authconfig.Decode(encoded)
	if err != nil {
		t.Fatalf("Decode() = %v", err)
	}
	if got.Username != "octo" || got.Password != "pw-MARKER-1" || got.ServerAddress != "ghcr.io" {
		t.Fatalf("auth = {%q, %q, %q}, want octo / pw-MARKER-1 / ghcr.io", got.Username, got.Password, got.ServerAddress)
	}
}
