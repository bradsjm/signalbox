// Lookup operations of the admin API: autocomplete suggestions for package
// names, package versions, image names, and image tags (TDS section 5.9).
// They proxy public registries and store nothing. An image tag lookup sends
// the stored credential of the image registry, and no response or log line
// carries a credential.
package api

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/distribution/reference"

	"signalbox/internal/lookup"
)

// lookupTimeout bounds one lookup, including every outbound registry request.
const lookupTimeout = 8 * time.Second

// LookupItem is one suggestion of a lookup.
type LookupItem struct {
	// Value is the name, version, or tag to insert.
	Value string `json:"value"`
	// Detail is a description or the dist-tag names of a version; empty when none.
	Detail string `json:"detail"`
}

// LookupOutput wraps the suggestions of one lookup.
type LookupOutput struct {
	// Body holds the suggestions in display order; empty when nothing matches.
	Body []LookupItem
}

// LookupNPMPackagesInput is the lookup-npm-packages request.
type LookupNPMPackagesInput struct {
	// Query is the text to search for.
	Query string `query:"query" required:"true" minLength:"2" maxLength:"214"`
}

// LookupPackageVersionsInput is the lookup-package-versions request.
type LookupPackageVersionsInput struct {
	// Ecosystem is the package registry: npm or pypi.
	Ecosystem string `query:"ecosystem" required:"true" enum:"npm,pypi"`
	// Name is the exact package name.
	Name string `query:"name" required:"true" minLength:"1" maxLength:"214"`
	// Prefix keeps only the versions that start with it.
	Prefix string `query:"prefix" maxLength:"128"`
}

// LookupImagesInput is the lookup-images request.
type LookupImagesInput struct {
	// Query is the text to search for.
	Query string `query:"query" required:"true" minLength:"2" maxLength:"255"`
}

// LookupImageTagsInput is the lookup-image-tags request.
type LookupImageTagsInput struct {
	// Image is the image repository without a tag or digest, such as ghcr.io/acme/server.
	Image string `query:"image" required:"true" minLength:"1" maxLength:"255"`
	// Prefix keeps only the tags that start with it.
	Prefix string `query:"prefix" maxLength:"128"`
}

// registerLookup registers the /lookup operations.
func (s *service) registerLookup(api huma.API) {
	// errs lists the error statuses that every lookup can return.
	errs := []int{http.StatusUnprocessableEntity, http.StatusBadGateway}
	huma.Register(api, huma.Operation{
		OperationID: "lookup-npm-packages", Method: http.MethodGet, Path: "/lookup/npm-packages",
		Summary: "Search npm packages", Tags: []string{"lookup"}, Security: authed, Errors: errs,
	}, s.lookupNPMPackages)
	huma.Register(api, huma.Operation{
		OperationID: "lookup-package-versions", Method: http.MethodGet, Path: "/lookup/package-versions",
		Summary: "List the versions of a package", Tags: []string{"lookup"}, Security: authed, Errors: errs,
	}, s.lookupPackageVersions)
	huma.Register(api, huma.Operation{
		OperationID: "lookup-images", Method: http.MethodGet, Path: "/lookup/images",
		Summary: "Search Docker Hub images", Tags: []string{"lookup"}, Security: authed, Errors: errs,
	}, s.lookupImages)
	huma.Register(api, huma.Operation{
		OperationID: "lookup-image-tags", Method: http.MethodGet, Path: "/lookup/image-tags",
		Summary: "List the tags of an image", Tags: []string{"lookup"}, Security: authed, Errors: errs,
	}, s.lookupImageTags)
}

// lookupResult converts lookup items to the response, or maps a failure to a
// 502 problem. The log line names the lookup and registry only: an error from
// a registry request is never logged or returned.
func lookupResult(items []lookup.Item, err error, kind, registry string) (*LookupOutput, error) {
	if err != nil {
		slog.Debug("registry lookup failed", "lookup", kind, "registry", registry)
		return nil, huma.Error502BadGateway("registry lookup failed")
	}
	// out holds the suggestions; the slice is never nil so that the body is [].
	out := &LookupOutput{Body: make([]LookupItem, 0, len(items))}
	// it holds one suggestion.
	for _, it := range items {
		out.Body = append(out.Body, LookupItem{Value: it.Value, Detail: it.Detail})
	}
	return out, nil
}

// lookupNPMPackages searches npm for package names.
func (s *service) lookupNPMPackages(ctx context.Context, in *LookupNPMPackagesInput) (*LookupOutput, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	items, err := s.Lookup.NPMPackages(ctx, in.Query)
	return lookupResult(items, err, "npm-packages", "npm")
}

// lookupPackageVersions lists the versions of one npm or PyPI package.
func (s *service) lookupPackageVersions(ctx context.Context, in *LookupPackageVersionsInput) (*LookupOutput, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	items, err := s.Lookup.PackageVersions(ctx, in.Ecosystem, in.Name, in.Prefix)
	return lookupResult(items, err, "package-versions", in.Ecosystem)
}

// lookupImages searches Docker Hub for image names.
func (s *service) lookupImages(ctx context.Context, in *LookupImagesInput) (*LookupOutput, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	items, err := s.Lookup.Images(ctx, in.Query)
	return lookupResult(items, err, "images", "docker.io")
}

// lookupImageTags lists the tags of one image repository on its registry,
// with the stored credential of that registry when one exists and decrypts.
func (s *service) lookupImageTags(ctx context.Context, in *LookupImageTagsInput) (*LookupOutput, error) {
	// named holds the normalized repository; Docker Hub names get docker.io/library/.
	named, err := reference.ParseNormalizedNamed(in.Image)
	if err != nil || !reference.IsNameOnly(named) {
		return nil, fieldError("query.image", "must be an image repository without a tag or digest")
	}
	// host and path name the registry and the repository in it.
	host, path := reference.Domain(named), reference.Path(named)
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	// cred holds the stored login of the registry; nil sends no credential.
	var cred *lookup.Credential
	row, err := s.Store.GetRegistryCredentialByRegistry(ctx, host)
	switch {
	case err == nil:
		// password holds the decrypted secret; a failure falls back to no credential.
		if password, rerr := s.Store.RevealSecret(ctx, row.SecretID); rerr == nil {
			cred = &lookup.Credential{Username: row.Username, Password: password}
		}
	case !errors.Is(err, sql.ErrNoRows):
		slog.Debug("registry credential lookup failed", "registry", host)
	}
	items, err := s.Lookup.ImageTags(ctx, host, path, cred, in.Prefix)
	return lookupResult(items, err, "image-tags", host)
}
