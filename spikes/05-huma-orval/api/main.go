// Command huma-orval is M0 spike 5: it proves that the ServerSpec Go type
// from TDS section 5.7 validates through Huma and serializes to an
// OpenAPI 3.1 document that Orval can turn into TypeScript and Zod.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

// envNamePattern matches the wizard environment-variable name rule from
// TDS section 6.4.5.
var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ServerSpec defines one upstream server. Kind selects which source field is set.
type ServerSpec struct {
	// Kind selects the server kind and the required source field.
	Kind string `json:"kind" enum:"container-stdio,container-http,package,remote"`
	// Container holds the user image for container-stdio and container-http.
	Container *ContainerSource `json:"container,omitempty"`
	// Package holds the npm or PyPI package for package servers.
	Package *PackageSource `json:"package,omitempty"`
	// Remote holds the URL and auth for remote servers.
	Remote *RemoteSource `json:"remote,omitempty"`
	// Env holds environment entries for container kinds.
	Env []EnvVar `json:"env"`
	// Runtime holds container limits and options for container kinds.
	Runtime *ContainerRuntime `json:"runtime,omitempty"`
}

// ContainerSource is a user image. Port and Path apply to container-http only.
type ContainerSource struct {
	// Image is the container image reference, for example "postgres:16".
	Image string `json:"image" minLength:"1"`
	// Command overrides the image entrypoint.
	Command []string `json:"command,omitempty"`
	// Args holds extra arguments appended to the command.
	Args []string `json:"args,omitempty"`
	// Port is the container port for container-http.
	Port int `json:"port,omitempty" minimum:"1" maximum:"65535"`
	// Path is the MCP HTTP path for container-http.
	Path string `json:"path,omitempty"`
}

// PackageSource is an npm or PyPI package that a runner image starts.
type PackageSource struct {
	// Ecosystem selects the package registry.
	Ecosystem string `json:"ecosystem" enum:"npm,pypi"`
	// Name is the package name, for example "@modelcontextprotocol/server-fetch".
	Name string `json:"name" minLength:"1"`
	// Version is the package version, defaulting to latest in the wizard.
	Version string `json:"version" minLength:"1"`
	// Args holds arguments passed to the package runner.
	Args []string `json:"args"`
}

// RemoteSource is a remote MCP server. Auth type "oauth" is M2.
type RemoteSource struct {
	// URL is the remote server endpoint.
	URL string `json:"url" format:"uri" minLength:"1"`
	// Transport selects the MCP HTTP transport.
	Transport string `json:"transport" enum:"auto,streamable-http,sse"`
	// Headers holds custom headers sent with remote requests.
	Headers []EnvVar `json:"headers"`
	// Auth selects how the gateway authenticates to the remote server.
	Auth RemoteAuth `json:"auth"`
}

// EnvVar is a name with a literal value or a secret reference. Headers use the same type.
type EnvVar struct {
	// Name is the variable name. The pattern tag carries the wizard name rule into OpenAPI and Zod.
	Name string `json:"name" pattern:"^[A-Za-z_][A-Za-z0-9_]*$"`
	// Literal holds an inline value, mutually exclusive with SecretID.
	Literal string `json:"literal,omitempty"`
	// SecretID references a stored secret, mutually exclusive with Literal.
	SecretID string `json:"secretId,omitempty"`
}

// RemoteAuth selects how the gateway authenticates to a remote server.
type RemoteAuth struct {
	// Type selects the authentication mechanism.
	Type string `json:"type" enum:"none,bearer,oauth"`
	// SecretID references the bearer token secret for bearer auth.
	SecretID string `json:"secretId,omitempty"`
	// ClientID holds the OAuth client identifier for oauth auth.
	ClientID string `json:"clientId,omitempty"`
}

// ContainerRuntime holds container limits and options (section 5.4.3).
type ContainerRuntime struct {
	// CPUs caps the container CPU shares.
	CPUs float64 `json:"cpus" minimum:"0"`
	// MemoryMiB caps container memory in mebibytes.
	MemoryMiB int `json:"memoryMiB" minimum:"0"`
	// Network selects container network access.
	Network string `json:"network" enum:"network,none"`
	// Mounts holds bind mounts and named volumes.
	Mounts []Mount `json:"mounts"`
	// ReadOnlyRootFS makes the container root filesystem read-only.
	ReadOnlyRootFS bool `json:"readOnlyRootFs"`
	// User overrides the container user.
	User string `json:"user,omitempty"`
	// KeepDefaultCapabilities keeps Docker default capabilities.
	KeepDefaultCapabilities bool `json:"keepDefaultCapabilities"`
}

// Mount is a bind mount or a named volume. ReadOnly is true by default in the UI.
type Mount struct {
	// Type selects a bind mount or a named volume.
	Type string `json:"type" enum:"bind,volume"`
	// Source is the host path or volume name.
	Source string `json:"source" minLength:"1"`
	// Target is the container path.
	Target string `json:"target" minLength:"1"`
	// ReadOnly mounts the source read-only.
	ReadOnly bool `json:"readOnly"`
}

// Resolve implements huma.ResolverWithPath for cross-field rules that Huma
// struct tags cannot express: the source field must match Kind, each EnvVar
// (and header) must set exactly one of Literal and SecretID, and each name
// must match the wizard name rule.
func (s *ServerSpec) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	// errs collects the validation failures for this spec.
	var errs []error
	// fail appends one field error at the given location.
	fail := func(location, message string, value any) {
		errs = append(errs, &huma.ErrorDetail{Location: location, Message: message, Value: value})
	}
	switch s.Kind {
	case "container-stdio", "container-http":
		// Container is required for the container kinds.
		if s.Container == nil {
			fail(prefix.With("container"), "container source is required for kind "+s.Kind, nil)
		}
		// Package must be absent for the container kinds.
		if s.Package != nil {
			fail(prefix.With("package"), "package source must be absent for kind "+s.Kind, nil)
		}
		// Remote must be absent for the container kinds.
		if s.Remote != nil {
			fail(prefix.With("remote"), "remote source must be absent for kind "+s.Kind, nil)
		}
	case "package":
		// Container must be absent for the package kind.
		if s.Container != nil {
			fail(prefix.With("container"), "container source must be absent for kind package", nil)
		}
		// Package is required for the package kind.
		if s.Package == nil {
			fail(prefix.With("package"), "package source is required for kind package", nil)
		}
		// Remote must be absent for the package kind.
		if s.Remote != nil {
			fail(prefix.With("remote"), "remote source must be absent for kind package", nil)
		}
	case "remote":
		// Container must be absent for the remote kind.
		if s.Container != nil {
			fail(prefix.With("container"), "container source must be absent for kind remote", nil)
		}
		// Package must be absent for the remote kind.
		if s.Package != nil {
			fail(prefix.With("package"), "package source must be absent for kind remote", nil)
		}
		// Remote is required for the remote kind.
		if s.Remote == nil {
			fail(prefix.With("remote"), "remote source is required for kind remote", nil)
		}
	}
	// checkVars validates one EnvVar (or header) entry at index i.
	checkVars := func(vars []EnvVar, field string) {
		// fieldLoc points at the array field, for example body.env.
		prefix.Push(field)
		for i := range vars {
			// entry is the variable under validation.
			entry := &vars[i]
			prefix.PushIndex(i)
			// nameLoc points at the entry name, for example body.env[0].name.
			nameLoc := prefix.With("name")
			if !envNamePattern.MatchString(entry.Name) {
				fail(nameLoc, "name must match ^[A-Za-z_][A-Za-z0-9_]*$", entry.Name)
			}
			// valueLoc points at the whole entry for the exactly-one rule.
			valueLoc := prefix.String()
			if entry.Literal != "" && entry.SecretID != "" {
				fail(valueLoc, "exactly one of literal and secretId must be set", entry)
			}
			if entry.Literal == "" && entry.SecretID == "" {
				fail(valueLoc, "exactly one of literal and secretId must be set", entry)
			}
			prefix.Pop()
		}
		prefix.Pop()
	}
	checkVars(s.Env, "env")
	if s.Remote != nil {
		// headers reuse the EnvVar exactly-one rule.
		checkVars(s.Remote.Headers, "headers")
		prefix.Push("remote")
		// authLoc points at the auth block for the bearer secret rule.
		authLoc := prefix.With("auth")
		if s.Remote.Auth.Type == "bearer" && s.Remote.Auth.SecretID == "" {
			fail(authLoc, "secretId is required for bearer auth", s.Remote.Auth)
		}
		prefix.Pop()
	}
	return errs
}

// ValidateInput is the request body for the validate operation.
type ValidateInput struct {
	// Body holds the candidate server spec.
	Body ServerSpec
}

// ValidateOutput is empty, so Huma answers 204 with no response body.
type ValidateOutput struct{}

// registerValidate registers POST /api/v1/servers/validate on the API.
func registerValidate(api huma.API) {
	huma.Register(api, huma.Operation{
		// OperationID names the operation for the generated client.
		OperationID: "validate-server-spec",
		// Method is the HTTP verb for the validate endpoint.
		Method: http.MethodPost,
		// Path is the validate endpoint path.
		Path: "/api/v1/servers/validate",
		// Summary describes the endpoint in the OpenAPI document.
		Summary: "Validate a server spec",
		// Description explains that success means the spec is acceptable.
		Description: "Returns 204 when the ServerSpec passes Huma and Resolver validation.",
	}, func(_ context.Context, _ *ValidateInput) (*ValidateOutput, error) {
		// out is the empty success response.
		out := &ValidateOutput{}
		return out, nil
	})
}

// newAPI builds the Huma API on a standard library mux.
func newAPI() (huma.API, *http.ServeMux) {
	// mux is the standard library router for the spike server.
	mux := http.NewServeMux()
	// config describes the spike API for the OpenAPI document.
	config := huma.DefaultConfig("Signalbox Spike 5 API", "0.0.0")
	// OpenAPIPath serves the 3.1 document where TDS section 5.9 requires it.
	config.OpenAPIPath = "/api/v1/openapi.json"
	// api is the Huma API bound to the mux.
	api := humago.New(mux, config)
	registerValidate(api)
	return api, mux
}

// runOpenAPI writes the OpenAPI 3.1 document to stdout.
func runOpenAPI() error {
	// api is the registered Huma API used only for its spec.
	api, _ := newAPI()
	// raw holds the marshalled OpenAPI 3.1 document.
	raw, err := json.MarshalIndent(api.OpenAPI(), "", "  ")
	if err != nil {
		return err
	}
	// n counts the bytes written to stdout.
	n := 0
	for n < len(raw) {
		// m counts the bytes written by one Write call.
		m, err := os.Stdout.Write(raw[n:])
		n += m
		if err != nil {
			return err
		}
	}
	// tail terminates the document with a newline.
	tail := []byte("\n")
	if _, err := os.Stdout.Write(tail); err != nil {
		return err
	}
	return nil
}

// runServe starts the validation server on 127.0.0.1:18085.
func runServe() error {
	// _ discards the API handle; the mux carries the routes.
	_, mux := newAPI()
	fmt.Println("spike5: serving on http://127.0.0.1:18085")
	// err surfaces the server failure, if any.
	err := http.ListenAndServe("127.0.0.1:18085", mux)
	return err
}

// main dispatches between the openapi and serve modes.
func main() {
	// mode selects the subcommand, defaulting to serve.
	mode := "serve"
	if len(os.Args) > 1 {
		// mode is the explicit subcommand from the CLI.
		mode = os.Args[1]
	}
	switch mode {
	case "openapi":
		if err := runOpenAPI(); err != nil {
			fmt.Fprintln(os.Stderr, "openapi:", err)
			os.Exit(1)
		}
	case "serve":
		if err := runServe(); err != nil {
			fmt.Fprintln(os.Stderr, "serve:", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: huma-orval [serve|openapi]")
		os.Exit(2)
	}
}
