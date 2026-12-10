package upstream

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"
)

// defaultRegistry is the registry host of an image reference without one.
const defaultRegistry = "docker.io"

// registryHost returns the registry host of an image reference: the part
// before the first slash when it looks like a host (it contains a dot or a
// colon, or equals localhost), else docker.io.
func registryHost(image string) string {
	// first holds the part before the first slash.
	first, _, found := strings.Cut(image, "/")
	if found && (strings.ContainsAny(first, ".:") || first == "localhost") {
		return first
	}
	return defaultRegistry
}

// registryAuth returns the encoded X-Registry-Auth value for the registry of
// image, or an empty string when no credential names that registry. A
// password that does not decrypt returns an *errNeedsConfig.
func (m *Manager) registryAuth(ctx context.Context, image string) (string, error) {
	// host holds the registry host to look up.
	host := registryHost(image)
	// cred holds the stored credential of the host.
	cred, err := m.store.GetRegistryCredentialByRegistry(ctx, host)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("registry credential for %s: %w", host, err)
	}
	// password holds the decrypted registry password.
	password, err := m.resolve(ctx, cred.SecretID)
	if err != nil {
		return "", &errNeedsConfig{err: fmt.Errorf("registry %s: %w", host, err)}
	}
	// encoded holds the base64url auth value for the pull request.
	encoded, err := authconfig.Encode(registry.AuthConfig{Username: cred.Username, Password: password, ServerAddress: host})
	if err != nil {
		return "", fmt.Errorf("encode registry auth for %s: %w", host, err)
	}
	return encoded, nil
}
