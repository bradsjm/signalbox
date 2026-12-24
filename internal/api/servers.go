package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/oklog/ulid/v2"

	"signalbox/internal/docker"
	"signalbox/internal/policy"
	"signalbox/internal/store"
	"signalbox/internal/store/db"
	"signalbox/internal/upstream"
)

// defaultCallTimeoutMs is the call timeout of a server created without one.
const defaultCallTimeoutMs = 120000

// CreateServerRequest creates a server. Slug cannot change later, because tool names and volumes use it.
type CreateServerRequest struct {
	// Slug is the unique server identifier that prefixes exposed tool names.
	Slug string `json:"slug" pattern:"^[a-z0-9][a-z0-9-]{0,31}$"`
	// DisplayName is the human-readable server name.
	DisplayName string `json:"displayName" minLength:"1"`
	// Description describes the server.
	Description string `json:"description,omitempty"`
	// Icon is the icon name.
	Icon string `json:"icon,omitempty"`
	// Enabled selects whether the gateway runs the server.
	Enabled bool `json:"enabled"`
	// CallTimeoutMs bounds one upstream call; zero uses the default call timeout setting.
	CallTimeoutMs int `json:"callTimeoutMs,omitempty" minimum:"1000" maximum:"600000"`
	// ProfileIDs lists the profiles that get a server rule for the new server.
	ProfileIDs []string `json:"profileIds"`
	// Spec is the server definition.
	Spec upstream.ServerSpec `json:"spec"`
}

// Resolve runs the cross-field ServerSpec rules and reports them under body.spec.
func (r *CreateServerRequest) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return specErrors(r.Spec, prefix.With("spec"))
}

// UpdateServerRequest changes a server. Profile membership changes in the profile editor.
type UpdateServerRequest struct {
	// DisplayName is the human-readable server name.
	DisplayName string `json:"displayName" minLength:"1"`
	// Description describes the server.
	Description string `json:"description,omitempty"`
	// Icon is the icon name.
	Icon string `json:"icon,omitempty"`
	// Enabled selects whether the gateway runs the server.
	Enabled bool `json:"enabled"`
	// CallTimeoutMs bounds one upstream call; zero uses the default call timeout setting.
	CallTimeoutMs int `json:"callTimeoutMs,omitempty" minimum:"1000" maximum:"600000"`
	// Spec is the server definition.
	Spec upstream.ServerSpec `json:"spec"`
}

// Resolve runs the cross-field ServerSpec rules and reports them under body.spec.
func (r *UpdateServerRequest) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return specErrors(r.Spec, prefix.With("spec"))
}

// specErrors validates the spec after defaults and maps the PathError of
// upstream validation to a field location under base.
func specErrors(spec upstream.ServerSpec, base string) []error {
	spec.ApplyDefaults()
	// err holds the first failed rule.
	err := spec.Validate()
	if err == nil {
		return nil
	}
	// pe holds the field path of the failure.
	var pe *upstream.PathError
	if !errors.As(err, &pe) {
		return []error{&huma.ErrorDetail{Location: base, Message: err.Error()}}
	}
	// path holds the field path, refined for container policy failures.
	path := pe.Path
	switch {
	case errors.Is(pe.Err, docker.ErrMemoryOutOfRange):
		path = "runtime.memoryMiB"
	case errors.Is(pe.Err, docker.ErrCPUsOutOfRange):
		path = "runtime.cpus"
	case errors.Is(pe.Err, docker.ErrSocketMount):
		path = "runtime.mounts"
	case errors.Is(pe.Err, docker.ErrHTTPNoNetwork):
		path = "runtime.network"
	}
	return []error{&huma.ErrorDetail{Location: base + "." + path, Message: pe.Err.Error()}}
}

// ServerStatus is the supervisor state of one server.
type ServerStatus struct {
	// State is the supervisor state, for example Ready or Failed.
	State string `json:"state"`
	// Healthy is the health flag, meaningful in Ready.
	Healthy bool `json:"healthy"`
	// Reason is the last failure or wait reason.
	Reason string `json:"reason"`
	// Era is modern or legacy once the server is Ready.
	Era string `json:"era"`
	// ProtocolVersion is the negotiated MCP version once Ready.
	ProtocolVersion string `json:"protocolVersion"`
	// ChangedAt is the time of the last state change.
	ChangedAt time.Time `json:"changedAt"`
	// ContainerName is the running container, empty for remote servers and while no container runs.
	ContainerName string `json:"containerName"`
	// OAuth tells whether the gateway holds a token; present only for remote servers with auth type oauth.
	OAuth *OAuthStatus `json:"oauth,omitempty"`
}

// ServerInfoSummary is the name and version that a server reported at connect time.
type ServerInfoSummary struct {
	// Name is the server name.
	Name string `json:"name"`
	// Version is the server version.
	Version string `json:"version"`
	// Title is the display title, when the server sets one.
	Title string `json:"title,omitempty"`
}

// serverIconSource accepts inline images and HTTPS icons from the remote MCP origin.
func serverIconSource(src string, spec upstream.ServerSpec) string {
	if len(src) > 256*1024 {
		return ""
	}
	if strings.HasPrefix(src, "data:") {
		// header identifies the image format without decoding the payload.
		header, _, _ := strings.Cut(src, ",")
		switch strings.ToLower(header) {
		case "data:image/png;base64", "data:image/jpeg;base64", "data:image/webp;base64", "data:image/svg+xml;base64", "data:image/gif;base64":
			return src
		}
	} else if spec.Remote != nil {
		// endpoint supplies the trusted origin, never its credentials.
		endpoint, err := url.Parse(spec.Remote.URL)
		if err == nil && endpoint.Scheme == "https" {
			// icon must use the same host and port as the MCP endpoint.
			icon, err := url.Parse(src)
			if err == nil && icon.Scheme == "https" && icon.User == nil && icon.Host != "" && strings.EqualFold(icon.Host, endpoint.Host) {
				return icon.String()
			}
		}
	}
	return ""
}

// CapabilitySummary counts the cached definitions of one server.
type CapabilitySummary struct {
	// ServerInfo is the stored server info; empty before the first connect.
	ServerInfo ServerInfoSummary `json:"serverInfo"`
	// IconSrc is the first supported icon from the cached MCP server info.
	IconSrc string `json:"iconSrc,omitempty"`
	// Tools is the number of cached tools.
	Tools int `json:"tools"`
	// EnabledTools is the number of cached tools that the admin has not disabled for all profiles.
	EnabledTools int `json:"enabledTools"`
	// Prompts is the number of cached prompts.
	Prompts int `json:"prompts"`
	// Resources is the number of cached resources.
	Resources int `json:"resources"`
	// Templates is the number of cached resource templates.
	Templates int `json:"templates"`
	// FetchedAt is the time of the last fetch, when one happened.
	FetchedAt *time.Time `json:"fetchedAt,omitempty"`
}

// Server is one server with its spec, supervisor status, and capability counts.
type Server struct {
	// ID is the server ID.
	ID string `json:"id"`
	// Slug is the unique identifier that prefixes exposed tool names.
	Slug string `json:"slug"`
	// DisplayName is the human-readable server name.
	DisplayName string `json:"displayName"`
	// Description describes the server.
	Description string `json:"description"`
	// Icon is the icon name.
	Icon string `json:"icon"`
	// Enabled selects whether the gateway runs the server.
	Enabled bool `json:"enabled"`
	// CallTimeoutMs bounds one upstream call; zero means the default call timeout setting applies.
	CallTimeoutMs int `json:"callTimeoutMs"`
	// Revision increases on each spec change.
	Revision int `json:"revision"`
	// Spec is the server definition; it holds secret IDs, never values.
	Spec upstream.ServerSpec `json:"spec"`
	// Status is the supervisor status.
	Status ServerStatus `json:"status"`
	// Capabilities counts the cached definitions.
	Capabilities CapabilitySummary `json:"capabilities"`
	// CreatedAt is the creation time.
	CreatedAt time.Time `json:"createdAt"`
	// UpdatedAt is the last change time.
	UpdatedAt time.Time `json:"updatedAt"`
}

// ServerOutput wraps one server.
type ServerOutput struct {
	// Body holds the server.
	Body Server
}

// ServerListOutput wraps the server list.
type ServerListOutput struct {
	// Body holds the servers ordered by slug.
	Body []Server
}

// CreateServerInput is the create-server request.
type CreateServerInput struct {
	// Body holds the new server.
	Body CreateServerRequest
}

// UpdateServerInput is the update-server request.
type UpdateServerInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// Body holds the new server fields.
	Body UpdateServerRequest
}

// ToolInfo is one cached upstream tool with its enabled flag.
type ToolInfo struct {
	// Name is the upstream tool name.
	Name string `json:"name"`
	// Title is the display title, when the server sets one.
	Title string `json:"title,omitempty"`
	// Description is the upstream description.
	Description string `json:"description,omitempty"`
	// Enabled is false when the admin disabled the tool for all profiles.
	Enabled bool `json:"enabled"`
	// Alias replaces the upstream name in the exposed name; empty when unset.
	Alias string `json:"alias"`
	// DescriptionOverride is the admin description text; empty when unset.
	DescriptionOverride string `json:"descriptionOverride"`
	// DescriptionMode is none, append, or replace.
	DescriptionMode string `json:"descriptionMode" enum:"none,append,replace"`
	// ExposedName is the name that profiles without a preset expose: slug, separator, and alias or upstream name.
	ExposedName string `json:"exposedName"`
	// ReadOnly is the untrusted read-only annotation hint.
	ReadOnly bool `json:"readOnly"`
	// Destructive is the untrusted destructive annotation hint.
	Destructive bool `json:"destructive"`
	// Idempotent is the untrusted idempotent annotation hint.
	Idempotent bool `json:"idempotent"`
	// OpenWorld is the untrusted open-world annotation hint.
	OpenWorld bool `json:"openWorld"`
	// InputSchema is the JSON Schema of the tool arguments as stored.
	InputSchema map[string]any `json:"inputSchema"`
	// OutputSchema is the JSON Schema of the tool result as stored; absent when the tool has none.
	OutputSchema map[string]any `json:"outputSchema,omitempty"`
}

// PromptArgumentInfo is one argument of a cached upstream prompt.
type PromptArgumentInfo struct {
	// Name is the argument name.
	Name string `json:"name"`
	// Description is the upstream description.
	Description string `json:"description,omitempty"`
	// Required is true when the prompt needs the argument.
	Required bool `json:"required"`
}

// PromptInfo is one cached upstream prompt.
type PromptInfo struct {
	// Name is the upstream prompt name.
	Name string `json:"name"`
	// Title is the display title, when the server sets one.
	Title string `json:"title,omitempty"`
	// Description is the upstream description.
	Description string `json:"description,omitempty"`
	// Arguments lists the prompt arguments.
	Arguments []PromptArgumentInfo `json:"arguments"`
}

// ResourceInfo is one cached upstream resource.
type ResourceInfo struct {
	// URI is the resource URI.
	URI string `json:"uri"`
	// Name is the resource name.
	Name string `json:"name"`
	// Description is the upstream description.
	Description string `json:"description,omitempty"`
	// MimeType is the resource media type.
	MimeType string `json:"mimeType,omitempty"`
}

// TemplateInfo is one cached upstream resource template.
type TemplateInfo struct {
	// URITemplate is the template.
	URITemplate string `json:"uriTemplate"`
	// Name is the template name.
	Name string `json:"name"`
	// Description is the upstream description.
	Description string `json:"description,omitempty"`
}

// ServerCapabilities holds the cached definitions of one server.
type ServerCapabilities struct {
	// Tools holds the cached tools with their enabled flags.
	Tools []ToolInfo `json:"tools"`
	// Prompts holds the cached prompts.
	Prompts []PromptInfo `json:"prompts"`
	// Resources holds the cached resources.
	Resources []ResourceInfo `json:"resources"`
	// Templates holds the cached resource templates.
	Templates []TemplateInfo `json:"templates"`
}

// CapabilitiesOutput wraps the cached capabilities.
type CapabilitiesOutput struct {
	// Body holds the cached definitions.
	Body ServerCapabilities
}

// ToolSettingsInput is the tool-settings request.
type ToolSettingsInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// Name is the upstream tool name.
	Name string `path:"name"`
	// Body holds the new settings.
	Body struct {
		// Enabled turns the tool on or off for all profiles.
		Enabled bool `json:"enabled"`
		// Alias replaces the upstream name in the exposed name; empty keeps the upstream name.
		Alias string `json:"alias" pattern:"^[A-Za-z0-9_-]{0,64}$"`
		// Description is the override text; empty with mode none.
		Description string `json:"description" maxLength:"4000"`
		// DescriptionMode selects how Description changes the upstream description.
		DescriptionMode string `json:"descriptionMode" enum:"none,append,replace"`
	}
}

// registerServers registers the /servers operations.
func (s *service) registerServers(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-servers", Method: http.MethodGet, Path: "/servers",
		Summary: "List servers with status", Tags: []string{"servers"}, Security: authed,
	}, s.listServers)
	huma.Register(api, huma.Operation{
		OperationID: "create-server", Method: http.MethodPost, Path: "/servers",
		Summary: "Create a server", Tags: []string{"servers"}, Security: authed,
		DefaultStatus: http.StatusCreated, Errors: []int{http.StatusConflict},
	}, s.createServer)
	huma.Register(api, huma.Operation{
		OperationID: "get-server", Method: http.MethodGet, Path: "/servers/{id}",
		Summary: "Get a server", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.getServer)
	huma.Register(api, huma.Operation{
		OperationID: "update-server", Method: http.MethodPut, Path: "/servers/{id}",
		Summary: "Change a server; the slug stays", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.updateServer)
	huma.Register(api, huma.Operation{
		OperationID: "delete-server", Method: http.MethodDelete, Path: "/servers/{id}",
		Summary: "Delete a server", Tags: []string{"servers"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound},
	}, s.deleteServer)
	huma.Register(api, huma.Operation{
		OperationID: "start-server", Method: http.MethodPost, Path: "/servers/{id}/start",
		Summary: "Enable a server", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.startServer)
	huma.Register(api, huma.Operation{
		OperationID: "stop-server", Method: http.MethodPost, Path: "/servers/{id}/stop",
		Summary: "Disable a server", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.stopServer)
	huma.Register(api, huma.Operation{
		OperationID: "restart-server", Method: http.MethodPost, Path: "/servers/{id}/restart",
		Summary: "Restart an enabled server", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.restartServer)
	huma.Register(api, huma.Operation{
		OperationID: "get-server-capabilities", Method: http.MethodGet, Path: "/servers/{id}/capabilities",
		Summary: "List the cached tools, prompts, resources, and templates", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.getCapabilities)
	huma.Register(api, huma.Operation{
		OperationID: "update-tool-settings", Method: http.MethodPut, Path: "/servers/{id}/tools/{name}/settings",
		Summary: "Change the enabled flag, alias, and description of one tool for all profiles", Tags: []string{"servers"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.updateToolSettings)
	s.registerPresets(api)
}

// normalizeSpec replaces nil slices with empty ones, so stored and returned
// JSON never holds null for the required array fields.
func normalizeSpec(spec *upstream.ServerSpec) {
	if spec.Env == nil {
		spec.Env = []upstream.EnvVar{}
	}
	if spec.Container != nil && spec.Container.Args == nil {
		spec.Container.Args = []string{}
	}
	if spec.Package != nil && spec.Package.Args == nil {
		spec.Package.Args = []string{}
	}
	if spec.Remote != nil && spec.Remote.Headers == nil {
		spec.Remote.Headers = []upstream.HeaderVar{}
	}
	if spec.Runtime != nil && spec.Runtime.Mounts == nil {
		spec.Runtime.Mounts = []upstream.Mount{}
	}
}

// encodeSpec applies defaults, normalizes, and marshals the spec for storage.
func encodeSpec(spec upstream.ServerSpec) (string, error) {
	spec.ApplyDefaults()
	normalizeSpec(&spec)
	// raw holds the JSON form that the manager reads.
	raw, err := json.Marshal(spec)
	return string(raw), err
}

// serverOf converts a server row to the response type. caps may be nil.
// disabled holds the names of the server's disabled tools; nil means none.
// oauthAt is the save time of the stored OAuth state in Unix milliseconds,
// zero without one.
func (s *service) serverOf(row db.Server, caps *db.ServerCapability, disabled map[string]bool, oauthAt int64) (Server, error) {
	// spec holds the decoded stored spec.
	var spec upstream.ServerSpec
	if err := json.Unmarshal([]byte(row.Spec), &spec); err != nil {
		return Server{}, err
	}
	normalizeSpec(&spec)
	// out holds the response under construction.
	out := Server{
		ID: row.ID, Slug: row.Slug, DisplayName: row.DisplayName, Description: row.Description, Icon: row.Icon,
		Enabled: row.Enabled != 0, CallTimeoutMs: int(row.CallTimeoutMs), Revision: int(row.Revision), Spec: spec,
		Status:    ServerStatus{State: string(upstream.StateDisabled), ChangedAt: unixTime(row.UpdatedAt)},
		CreatedAt: unixTime(row.CreatedAt), UpdatedAt: unixTime(row.UpdatedAt),
	}
	// st holds the supervisor status when the manager knows the server.
	if st, ok := s.Upstream.Status(row.ID); ok {
		out.Status = ServerStatus{
			State: string(st.State), Healthy: st.Healthy, Reason: st.Reason, Era: st.Era, ProtocolVersion: st.ProtocolVersion,
			ChangedAt: st.ChangedAt, ContainerName: st.ContainerName,
		}
	}
	if spec.Remote != nil && spec.Remote.Auth.Type == upstream.AuthTypeOAuth {
		out.Status.OAuth = &OAuthStatus{SignedIn: oauthAt > 0}
		if oauthAt > 0 {
			// at holds the last save time.
			at := unixTime(oauthAt)
			out.Status.OAuth.UpdatedAt = &at
		}
	}
	if caps != nil {
		// lists holds the decoded cache; an undecodable cache counts as empty.
		if lists, err := store.UnmarshalLists(caps.Tools, caps.Prompts, caps.Resources, caps.Templates); err == nil {
			out.Capabilities = CapabilitySummary{
				Tools: len(lists.Tools), Prompts: len(lists.Prompts),
				Resources: len(lists.Resources), Templates: len(lists.Templates),
			}
			// t holds one cached tool for the enabled count.
			for _, t := range lists.Tools {
				if !disabled[t.Name] {
					out.Capabilities.EnabledTools++
				}
			}
		}
		// An undecodable server info counts as empty.
		// info decodes the icon candidates alongside the public server metadata.
		var info struct {
			*ServerInfoSummary
			// Icons are in the order advertised by the server.
			Icons []struct {
				// Src is the MCP icon URI.
				Src string `json:"src"`
			} `json:"icons"`
		}
		info.ServerInfoSummary = &out.Capabilities.ServerInfo
		_ = json.Unmarshal([]byte(caps.ServerInfo), &info)
		// candidate supplies a fallback when no custom icon is selected.
		for _, candidate := range info.Icons {
			if src := serverIconSource(candidate.Src, spec); src != "" {
				out.Capabilities.IconSrc = src
				break
			}
		}
		if caps.FetchedAt > 0 {
			// fetched holds the last fetch time.
			fetched := unixTime(caps.FetchedAt)
			out.Capabilities.FetchedAt = &fetched
		}
	}
	return out, nil
}

// serverByID returns one server with its status and capability counts.
func (s *service) serverByID(ctx context.Context, id string) (Server, error) {
	// row holds the stored server.
	row, err := s.Store.GetServer(ctx, id)
	if err != nil {
		return Server{}, notFound(err, "server")
	}
	// caps holds the cached capability row, absent before the first fetch;
	// c holds the fetched row in the init below.
	var caps *db.ServerCapability
	if c, err := s.Store.GetServerCapabilities(ctx, id); err == nil {
		caps = &c
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Server{}, err
	}
	// flags holds the tool enabled flags of the server.
	flags, err := s.Store.ListToolSettings(ctx, id)
	if err != nil {
		return Server{}, err
	}
	// oauthAt holds the OAuth state save times.
	oauthAt, err := s.Store.OAuthUpdatedTimes(ctx)
	if err != nil {
		return Server{}, err
	}
	return s.serverOf(row, caps, disabledTools(flags)[id], oauthAt[id])
}

// disabledTools maps each server ID to the names of its disabled tools.
func disabledTools(flags []db.ToolSetting) map[string]map[string]bool {
	// out holds the disabled names per server.
	out := map[string]map[string]bool{}
	// f holds one tool flag row.
	for _, f := range flags {
		if f.Enabled != 0 {
			continue
		}
		if out[f.ServerID] == nil {
			out[f.ServerID] = map[string]bool{}
		}
		out[f.ServerID][f.ToolName] = true
	}
	return out
}

// listServers returns all servers with status and capability counts.
func (s *service) listServers(ctx context.Context, _ *struct{}) (*ServerListOutput, error) {
	// rows holds every server row.
	rows, err := s.Store.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	// capRows holds every capability row.
	capRows, err := s.Store.ListServerCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	// capsByServer maps server IDs to their capability rows.
	capsByServer := make(map[string]*db.ServerCapability, len(capRows))
	// i indexes one capability row.
	for i := range capRows {
		capsByServer[capRows[i].ServerID] = &capRows[i]
	}
	// flags holds the tool enabled flags of every server.
	flags, err := s.Store.ListAllToolSettings(ctx)
	if err != nil {
		return nil, err
	}
	// disabled holds the disabled tool names per server.
	disabled := disabledTools(flags)
	// oauthAt holds the OAuth state save times.
	oauthAt, err := s.Store.OAuthUpdatedTimes(ctx)
	if err != nil {
		return nil, err
	}
	// out holds the list response.
	out := &ServerListOutput{Body: make([]Server, 0, len(rows))}
	// row holds one server row.
	for _, row := range rows {
		// sv holds the converted server.
		sv, err := s.serverOf(row, capsByServer[row.ID], disabled[row.ID], oauthAt[row.ID])
		if err != nil {
			return nil, err
		}
		out.Body = append(out.Body, sv)
	}
	return out, nil
}

// getServer returns one server.
func (s *service) getServer(ctx context.Context, in *IDInput) (*ServerOutput, error) {
	// sv holds the converted server.
	sv, err := s.serverByID(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	return &ServerOutput{Body: sv}, nil
}

// afterServerChange applies one server row to the manager and re-syncs the gateway.
func (s *service) afterServerChange(ctx context.Context, id string) {
	s.Upstream.Apply(id)
	s.syncAll(ctx)
}

// callTimeout returns the request timeout, or the default when zero. It serves
// callers that need a concrete timeout, such as the wizard test; a stored server
// keeps zero so the default call timeout setting applies at call time.
func callTimeout(ms int) int64 {
	if ms == 0 {
		return defaultCallTimeoutMs
	}
	return int64(ms)
}

// createServer stores a server together with its rules in the listed profiles,
// then starts it.
func (s *service) createServer(ctx context.Context, in *CreateServerInput) (*ServerOutput, error) {
	// b holds the validated request.
	b := in.Body
	// The Signalbox tools use the slug signalbox as their name prefix.
	if b.Slug == policy.SystemServerID {
		return nil, huma.Error409Conflict("slug is reserved", &huma.ErrorDetail{Location: "body.slug", Message: "is reserved for the Signalbox tools"})
	}
	if _, err := s.Store.GetServerBySlug(ctx, b.Slug); err == nil {
		return nil, huma.Error409Conflict("slug already in use", &huma.ErrorDetail{Location: "body.slug", Message: "already in use", Value: b.Slug})
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	// i and pid hold one requested profile with its index.
	for i, pid := range b.ProfileIDs {
		if _, err := s.Store.GetProfile(ctx, pid); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, fieldError("body.profileIds["+strconv.Itoa(i)+"]", "unknown profile")
			}
			return nil, err
		}
	}
	// raw holds the spec JSON with defaults applied.
	raw, err := encodeSpec(b.Spec)
	if err != nil {
		return nil, err
	}
	// id holds the new server ID.
	id := ulid.Make().String()
	if err := s.Store.CreateServer(ctx, store.CreateServerParams{
		ID: id, Slug: b.Slug, DisplayName: b.DisplayName, Description: b.Description, Icon: b.Icon,
		Kind: b.Spec.Kind, Enabled: b.Enabled, Spec: raw, CallTimeoutMs: int64(b.CallTimeoutMs),
		ProfileIDs: b.ProfileIDs,
	}); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, huma.Error409Conflict("slug already in use", &huma.ErrorDetail{Location: "body.slug", Message: "already in use", Value: b.Slug})
		}
		return nil, err
	}
	s.afterServerChange(ctx, id)
	s.audit(ctx, "server.created", "server", id, "Server "+b.Slug+" created")
	// sv holds the stored server for the response.
	sv, err := s.serverByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return &ServerOutput{Body: sv}, nil
}

// updateServer changes a server. The revision grows only when the spec changes.
func (s *service) updateServer(ctx context.Context, in *UpdateServerInput) (*ServerOutput, error) {
	// row holds the stored server for the slug and the 404 check.
	row, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	// b holds the validated request.
	b := in.Body
	// raw holds the spec JSON with defaults applied.
	raw, err := encodeSpec(b.Spec)
	if err != nil {
		return nil, err
	}
	// A token is bound to its server URL and client: another URL or client
	// signs the server out before the change, so the token never reaches the new endpoint.
	// retarget is true when the change moves the server to another OAuth target.
	retarget := oauthTargetChanged(row.Spec, b.Spec)
	if retarget {
		if err := s.Upstream.SignOut(ctx, in.ID); err != nil {
			return nil, err
		}
	}
	if err := s.Store.UpdateServer(ctx, in.ID, store.UpdateServerParams{
		DisplayName: b.DisplayName, Description: b.Description, Icon: b.Icon, Kind: b.Spec.Kind,
		Enabled: b.Enabled, Spec: raw, CallTimeoutMs: int64(b.CallTimeoutMs),
	}); err != nil {
		return nil, notFound(err, "server")
	}
	// A second sign-out after the write ends a sign-in that read the old row
	// between the first sign-out and the write, so it cannot store the token
	// of the old target.
	if retarget {
		if err := s.Upstream.SignOut(context.WithoutCancel(ctx), in.ID); err != nil {
			return nil, err
		}
	}
	s.afterServerChange(ctx, in.ID)
	s.audit(ctx, "server.updated", "server", in.ID, "Server "+row.Slug+" updated")
	return s.getServer(ctx, &IDInput{ID: in.ID})
}

// deleteServer removes a server and stops its supervisor.
func (s *service) deleteServer(ctx context.Context, in *IDInput) (*struct{}, error) {
	// row holds the stored server for the slug and the 404 check.
	row, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	if err := s.Store.DeleteServer(ctx, in.ID); err != nil {
		return nil, notFound(err, "server")
	}
	s.afterServerChange(ctx, in.ID)
	s.Live.ForgetServer(in.ID)
	s.audit(ctx, "server.deleted", "server", in.ID, "Server "+row.Slug+" deleted")
	return nil, nil
}

// setEnabled stores the enabled flag, applies it, and returns the server.
func (s *service) setEnabled(ctx context.Context, id string, enabled bool, event string) (*ServerOutput, error) {
	if err := s.Store.SetServerEnabled(ctx, id, enabled); err != nil {
		return nil, notFound(err, "server")
	}
	s.afterServerChange(ctx, id)
	s.audit(ctx, event, "server", id, "Server "+event[len("server."):])
	return s.getServer(ctx, &IDInput{ID: id})
}

// startServer enables a server.
func (s *service) startServer(ctx context.Context, in *IDInput) (*ServerOutput, error) {
	return s.setEnabled(ctx, in.ID, true, "server.started")
}

// stopServer disables a server.
func (s *service) stopServer(ctx context.Context, in *IDInput) (*ServerOutput, error) {
	return s.setEnabled(ctx, in.ID, false, "server.stopped")
}

// restartServer tears down and restarts an enabled server, so it picks up changed secrets.
func (s *service) restartServer(ctx context.Context, in *IDInput) (*ServerOutput, error) {
	// row holds the stored server for the enabled check.
	row, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	if row.Enabled == 0 {
		return nil, huma.Error409Conflict("server is stopped")
	}
	s.Upstream.Restart(in.ID)
	s.audit(ctx, "server.restarted", "server", in.ID, "Server "+row.Slug+" restarted")
	return s.getServer(ctx, &IDInput{ID: in.ID})
}

// getCapabilities returns the cached definitions with the tool enabled flags.
func (s *service) getCapabilities(ctx context.Context, in *IDInput) (*CapabilitiesOutput, error) {
	// server holds the stored server for the slug in exposed names.
	server, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	// lists holds the decoded cache; empty before the first fetch.
	lists, err := s.cachedLists(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	// flags holds the tool settings of the server.
	flags, err := s.Store.ListToolSettings(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	// separator joins the slug and the tool name in exposed names.
	separator, err := s.setting(ctx, store.SettingToolSeparator, "__")
	if err != nil {
		return nil, err
	}
	// settings maps upstream tool names to their stored settings.
	settings := make(map[string]db.ToolSetting, len(flags))
	// f holds one tool settings row.
	for _, f := range flags {
		settings[f.ToolName] = f
	}
	// out holds the response with empty arrays instead of null.
	out := &CapabilitiesOutput{Body: ServerCapabilities{
		Tools: []ToolInfo{}, Prompts: []PromptInfo{}, Resources: []ResourceInfo{}, Templates: []TemplateInfo{},
	}}
	// t holds one cached tool.
	for _, t := range lists.Tools {
		// setting holds the stored settings; the zero value means enabled without overrides.
		setting, stored := settings[t.Name]
		// info holds the converted tool.
		info := ToolInfo{
			Name: t.Name, Title: t.Title, Description: t.Description, Enabled: !stored || setting.Enabled != 0,
			Alias: setting.Alias, DescriptionOverride: setting.Description, DescriptionMode: "none",
		}
		if stored {
			info.DescriptionMode = setting.DescriptionMode
		}
		// exposed holds the name segment after the separator.
		exposed := t.Name
		if setting.Alias != "" {
			exposed = setting.Alias
		}
		info.ExposedName = server.Slug + separator + exposed
		if t.Annotations != nil {
			info.ReadOnly = t.Annotations.ReadOnlyHint
			info.Destructive = t.Annotations.DestructiveHint != nil && *t.Annotations.DestructiveHint
			info.Idempotent = t.Annotations.IdempotentHint
			info.OpenWorld = t.Annotations.OpenWorldHint != nil && *t.Annotations.OpenWorldHint
		}
		// The stored schemas decode as JSON objects; any other shape stays empty.
		info.InputSchema, _ = t.InputSchema.(map[string]any)
		info.OutputSchema, _ = t.OutputSchema.(map[string]any)
		if info.InputSchema == nil {
			info.InputSchema = map[string]any{}
		}
		out.Body.Tools = append(out.Body.Tools, info)
	}
	// p holds one cached prompt.
	for _, p := range lists.Prompts {
		// info holds the converted prompt with an empty argument list instead of null.
		info := PromptInfo{Name: p.Name, Title: p.Title, Description: p.Description, Arguments: []PromptArgumentInfo{}}
		// a holds one prompt argument.
		for _, a := range p.Arguments {
			info.Arguments = append(info.Arguments, PromptArgumentInfo{Name: a.Name, Description: a.Description, Required: a.Required})
		}
		out.Body.Prompts = append(out.Body.Prompts, info)
	}
	// r holds one cached resource.
	for _, r := range lists.Resources {
		out.Body.Resources = append(out.Body.Resources, ResourceInfo{URI: r.URI, Name: r.Name, Description: r.Description, MimeType: r.MIMEType})
	}
	// tpl holds one cached resource template.
	for _, tpl := range lists.Templates {
		out.Body.Templates = append(out.Body.Templates, TemplateInfo{URITemplate: tpl.URITemplate, Name: tpl.Name, Description: tpl.Description})
	}
	return out, nil
}

// cachedLists returns the decoded capability cache of one server, or empty lists.
func (s *service) cachedLists(ctx context.Context, id string) (store.CachedLists, error) {
	// row holds the cached capability row.
	row, err := s.Store.GetServerCapabilities(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.CachedLists{}, nil
	}
	if err != nil {
		return store.CachedLists{}, err
	}
	return store.UnmarshalLists(row.Tools, row.Prompts, row.Resources, row.Templates)
}

// updateToolSettings stores the enabled flag, alias, and description override of one cached tool.
func (s *service) updateToolSettings(ctx context.Context, in *ToolSettingsInput) (*struct{}, error) {
	// row holds the stored server for the slug and the 404 check.
	row, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	// lists holds the cached tools that the name must match.
	lists, err := s.cachedLists(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	// known reports whether the cache lists the tool.
	known := false
	// t holds one cached tool.
	for _, t := range lists.Tools {
		if t.Name == in.Name {
			known = true
		}
	}
	if !known {
		return nil, huma.Error404NotFound("tool not found")
	}
	if in.Body.Alias != "" {
		if err := s.checkNameFree(ctx, in.ID, in.Body.Alias, "body.alias", in.Name, ""); err != nil {
			return nil, err
		}
	}
	if err := s.Store.SetToolSettings(ctx, store.ToolSettingsParams{
		ServerID: in.ID, ToolName: in.Name, Enabled: in.Body.Enabled, Alias: in.Body.Alias,
		Description: in.Body.Description, DescriptionMode: in.Body.DescriptionMode,
	}); err != nil {
		return nil, err
	}
	if err := s.syncServer(ctx, in.ID); err != nil {
		return nil, err
	}
	s.audit(ctx, "server.tool_updated", "server", in.ID, "Changed settings of "+in.Name+" on "+row.DisplayName)
	return nil, nil
}

// syncServer re-syncs the profile views after a tool setting or preset change.
func (s *service) syncServer(ctx context.Context, id string) error {
	// syncCtx outlives a client that disconnects mid-request.
	syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return s.Gateway.SyncServer(syncCtx, id)
}
