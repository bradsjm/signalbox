package api

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/store"
	"signalbox/internal/store/db"
	"signalbox/internal/upstream"
)

// configVersion is the format version of the configuration document.
const configVersion = 1

// ConfigDocument is the exported gateway configuration (TDS 5.9). It holds no
// secret value, client token, or OAuth state; secret references use secret
// names, and servers, profiles, and clients reference each other by slug and
// name, so the document applies to another gateway.
type ConfigDocument struct {
	// Version is the document format version; only 1 exists.
	Version int `json:"version" minimum:"1" maximum:"1"`
	// ExportedAt is the export time.
	ExportedAt time.Time `json:"exportedAt"`
	// Settings holds the exported gateway settings.
	Settings ConfigSettings `json:"settings"`
	// Secrets lists secret names; the values stay in the gateway that exported them.
	Secrets []string `json:"secrets"`
	// Registries holds the registry credentials.
	Registries []ConfigRegistry `json:"registries"`
	// Servers holds the servers with their tool settings and presets.
	Servers []ConfigServer `json:"servers"`
	// Profiles holds the profiles with their rules.
	Profiles []ConfigProfile `json:"profiles"`
	// Clients holds the clients without tokens.
	Clients []ConfigClient `json:"clients"`
}

// ConfigSettings holds the settings that a configuration document carries.
// The public URL, the extra allowed hosts, and the client auth mode belong
// to one installation and are never exported or imported.
type ConfigSettings struct {
	// ToolSeparator joins the server slug and the tool name.
	ToolSeparator string `json:"toolSeparator" enum:"__,-"`
	// PayloadCapture selects whether the gateway stores call payloads.
	PayloadCapture bool `json:"payloadCapture"`
	// DefaultCallTimeoutMs bounds an upstream call of a server without its own call timeout.
	DefaultCallTimeoutMs int `json:"defaultCallTimeoutMs" minimum:"1000" maximum:"600000"`
	// MetricsEnabled selects whether the gateway serves /metrics.
	MetricsEnabled bool `json:"metricsEnabled"`
}

// ConfigRegistry is one registry credential with its password secret by name.
type ConfigRegistry struct {
	// Registry is the registry host, with an optional port.
	Registry string `json:"registry" pattern:"^[a-z0-9.-]+(:[0-9]+)?$" maxLength:"255"`
	// Username is the registry user name.
	Username string `json:"username" minLength:"1" maxLength:"255"`
	// SecretName is the name of the secret that holds the password.
	SecretName string `json:"secretName" minLength:"1" maxLength:"128"`
}

// ConfigServer is one server with its spec, tool settings, and presets.
type ConfigServer struct {
	// Slug is the unique server identifier; an import matches servers by slug.
	Slug string `json:"slug" pattern:"^[a-z0-9][a-z0-9-]{0,31}$"`
	// DisplayName is the human-readable server name.
	DisplayName string `json:"displayName" minLength:"1"`
	// Description describes the server.
	Description string `json:"description,omitempty"`
	// Icon is the icon name.
	Icon string `json:"icon,omitempty"`
	// Enabled selects whether the gateway runs the server.
	Enabled bool `json:"enabled"`
	// CallTimeoutMs bounds one upstream call; absent uses the default call timeout setting.
	CallTimeoutMs int `json:"callTimeoutMs,omitempty" minimum:"1000" maximum:"600000"`
	// Spec is the server definition with secret names instead of secret IDs.
	Spec ConfigServerSpec `json:"spec"`
	// Tools holds the stored settings of upstream tools.
	Tools []ConfigTool `json:"tools"`
	// Presets holds the parameter presets; an import matches them by name.
	Presets []ToolPresetBody `json:"presets"`
}

// ConfigTool is the stored settings of one upstream tool.
type ConfigTool struct {
	// Name is the upstream tool name.
	Name string `json:"name" minLength:"1"`
	// Enabled turns the tool on or off for all profiles.
	Enabled bool `json:"enabled"`
	// Alias replaces the upstream name in the exposed name; empty keeps the upstream name.
	Alias string `json:"alias" pattern:"^[A-Za-z0-9_-]{0,64}$"`
	// Description is the override text; empty with mode none.
	Description string `json:"description" maxLength:"4000"`
	// DescriptionMode selects how Description changes the upstream description.
	DescriptionMode string `json:"descriptionMode" enum:"none,append,replace"`
}

// ConfigServerSpec is upstream.ServerSpec with secret names in place of
// secret IDs. The fields without secret references reuse the spec types.
type ConfigServerSpec struct {
	// Kind selects the runtime: container-stdio, container-http, package, or remote.
	Kind string `json:"kind" enum:"container-stdio,container-http,package,remote"`
	// Container holds the user image for container-stdio and container-http.
	Container *upstream.ContainerSource `json:"container,omitempty"`
	// Package holds the npm or PyPI package for package servers.
	Package *upstream.PackageSource `json:"package,omitempty"`
	// Remote holds the URL and auth for remote servers.
	Remote *ConfigRemoteSource `json:"remote,omitempty"`
	// Env holds environment variables for container kinds.
	Env []ConfigEnvVar `json:"env"`
	// Runtime holds container limits and options for container kinds.
	Runtime *upstream.ContainerRuntime `json:"runtime,omitempty"`
}

// ConfigRemoteSource is upstream.RemoteSource with secret names.
type ConfigRemoteSource struct {
	// URL is the remote MCP endpoint URL.
	URL string `json:"url" format:"uri"`
	// Transport is auto, streamable-http, or sse.
	Transport string `json:"transport" enum:"auto,streamable-http,sse"`
	// Headers holds extra HTTP headers.
	Headers []ConfigHeaderVar `json:"headers"`
	// Auth selects how the gateway authenticates to the remote server.
	Auth ConfigRemoteAuth `json:"auth"`
}

// ConfigEnvVar is an environment variable with a literal value or a secret name.
type ConfigEnvVar struct {
	// Name is the variable name.
	Name string `json:"name" pattern:"^[A-Za-z_][A-Za-z0-9_]*$"`
	// Literal is the literal value, exclusive with SecretName.
	Literal string `json:"literal,omitempty"`
	// SecretName names a secret, exclusive with Literal.
	SecretName string `json:"secretName,omitempty" maxLength:"128"`
}

// ConfigHeaderVar is an HTTP header with a literal value or a secret name.
type ConfigHeaderVar struct {
	// Name is the header name.
	Name string `json:"name" pattern:"^[A-Za-z0-9-]+$"`
	// Literal is the literal value, exclusive with SecretName.
	Literal string `json:"literal,omitempty"`
	// SecretName names a secret, exclusive with Literal.
	SecretName string `json:"secretName,omitempty" maxLength:"128"`
}

// ConfigRemoteAuth is upstream.RemoteAuth with secret names. The OAuth
// tokens of a signed-in server are never part of it.
type ConfigRemoteAuth struct {
	// Type is none, bearer, or oauth.
	Type string `json:"type" enum:"none,bearer,oauth"`
	// SecretName names the bearer token secret.
	SecretName string `json:"secretName,omitempty" maxLength:"128"`
	// ClientID is the optional pre-registered OAuth client ID.
	ClientID string `json:"clientId,omitempty"`
	// ClientSecretName names the optional secret of the pre-registered OAuth client.
	ClientSecretName string `json:"clientSecretName,omitempty" maxLength:"128"`
}

// ConfigProfile is one profile with its rules. An import matches profiles by
// name, and the built-in profile by its built-in flag.
type ConfigProfile struct {
	// Name is the display name.
	Name string `json:"name" minLength:"1" maxLength:"128"`
	// Description describes the profile.
	Description string `json:"description,omitempty"`
	// BuiltIn marks the built-in Default profile.
	BuiltIn bool `json:"builtIn,omitempty"`
	// SignalboxTools is the Signalbox tools level.
	SignalboxTools string `json:"signalboxTools" enum:"off,read,operate,manage"`
	// Rules holds the allow rules; no rules means no access.
	Rules []ConfigRule `json:"rules"`
}

// ConfigRule is one profile rule with its server by slug.
type ConfigRule struct {
	// Kind is all, server, or tool.
	Kind string `json:"kind" enum:"all,server,tool"`
	// Server is the slug of the server of server and tool rules.
	Server string `json:"server,omitempty"`
	// Tool is the upstream tool name of tool rules.
	Tool string `json:"tool,omitempty"`
}

// Resolve checks the kind-to-field rules that struct tags cannot express.
func (r *ConfigRule) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return ruleFieldErrors(r.Kind, r.Server, r.Tool, prefix, "server", "tool")
}

// ConfigClient is one client without its token. An import matches clients
// by name, and the built-in Anonymous client by its built-in flag.
type ConfigClient struct {
	// Name is the client name.
	Name string `json:"name" minLength:"1" maxLength:"128"`
	// Description describes the client.
	Description string `json:"description,omitempty"`
	// BuiltIn marks the built-in Anonymous client.
	BuiltIn bool `json:"builtIn,omitempty"`
	// Exposure selects the client presentation. Older documents omit it.
	Exposure string `json:"exposure,omitempty" enum:"auto,direct,deferred"`
	// PinnedTools selects exact exposed upstream tool names for deferred mode;
	// an import keeps the stored set when it is omitted, an empty array clears,
	// and export always writes the array.
	PinnedTools *[]string `json:"pinnedTools,omitempty"`
	// Profile is the name of the client's profile.
	Profile string `json:"profile" minLength:"1" maxLength:"128"`
}

// ConfigExportOutput is the export-config response.
type ConfigExportOutput struct {
	// ContentDisposition makes a browser save the document as a file.
	ContentDisposition string `header:"Content-Disposition"`
	// Body holds the document.
	Body ConfigDocument
}

// registerConfig registers the /config operations.
func (s *service) registerConfig(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "export-config", Method: http.MethodGet, Path: "/config/export",
		Summary: "Export the configuration without secret values and client tokens", Tags: []string{"config"}, Security: authed,
	}, s.exportConfig)
	huma.Register(api, huma.Operation{
		OperationID: "preview-config-import", Method: http.MethodPost, Path: "/config/import/preview",
		Summary: "List what an import would create and update, and its validation errors", Tags: []string{"config"}, Security: authed,
	}, s.previewConfigImport)
	huma.Register(api, huma.Operation{
		OperationID: "apply-config-import", Method: http.MethodPost, Path: "/config/import",
		Summary: "Merge a configuration document into the gateway in one transaction", Tags: []string{"config"}, Security: authed,
		Errors: []int{http.StatusConflict},
	}, s.applyConfigImport)
}

// exportConfig returns the configuration document as a file download.
func (s *service) exportConfig(ctx context.Context, _ *struct{}) (*ConfigExportOutput, error) {
	// doc holds the document of the current configuration.
	doc, err := s.buildConfig(ctx)
	if err != nil {
		return nil, err
	}
	return &ConfigExportOutput{
		ContentDisposition: `attachment; filename="signalbox-config-` + doc.ExportedAt.Format("2006-01-02") + `.json"`,
		Body:               doc,
	}, nil
}

// buildConfig reads the configuration document from the store. Lists are in
// a stable order (servers by slug, profiles, clients, and secrets by name,
// rules by kind, server, and tool), so two exports of one configuration are
// equal except for the export time.
func (s *service) buildConfig(ctx context.Context) (ConfigDocument, error) {
	// doc holds the document under construction with empty lists instead of null.
	doc := ConfigDocument{
		Version: configVersion, ExportedAt: time.Now().UTC().Truncate(time.Second),
		Secrets: []string{}, Registries: []ConfigRegistry{}, Servers: []ConfigServer{},
		Profiles: []ConfigProfile{}, Clients: []ConfigClient{},
	}
	// cur holds the current settings.
	cur, err := s.loadSettings(ctx)
	if err != nil {
		return doc, err
	}
	doc.Settings = ConfigSettings{
		ToolSeparator: cur.ToolSeparator, PayloadCapture: cur.PayloadCapture,
		DefaultCallTimeoutMs: cur.DefaultCallTimeoutMs, MetricsEnabled: cur.MetricsEnabled,
	}
	// metas holds every secret without its value.
	metas, err := s.Store.ListSecrets(ctx)
	if err != nil {
		return doc, err
	}
	// secretNames maps secret IDs to names.
	secretNames := make(map[string]string, len(metas))
	// m holds one secret.
	for _, m := range metas {
		secretNames[m.ID] = m.Name
		doc.Secrets = append(doc.Secrets, m.Name)
	}
	// creds holds every registry credential, ordered by registry.
	creds, err := s.Store.ListRegistryCredentials(ctx)
	if err != nil {
		return doc, err
	}
	// c holds one credential.
	for _, c := range creds {
		doc.Registries = append(doc.Registries, ConfigRegistry{Registry: c.Registry, Username: c.Username, SecretName: secretNames[c.SecretID]})
	}
	// servers holds every server row, ordered by slug.
	servers, err := s.Store.ListServers(ctx)
	if err != nil {
		return doc, err
	}
	// toolRows and presetRows hold the tool settings and presets of every server.
	toolRows, err := s.Store.ListAllToolSettings(ctx)
	if err != nil {
		return doc, err
	}
	presetRows, err := s.Store.ListAllToolPresets(ctx)
	if err != nil {
		return doc, err
	}
	// slugs maps server IDs to slugs for the rules.
	slugs := make(map[string]string, len(servers))
	// row holds one server row.
	for _, row := range servers {
		slugs[row.ID] = row.Slug
		// cs holds the exported server.
		cs, err := configServerOf(row, toolRows, presetRows, secretNames)
		if err != nil {
			return doc, err
		}
		doc.Servers = append(doc.Servers, cs)
	}
	// profiles holds every profile, ordered by name.
	profiles, err := s.Store.ListProfiles(ctx)
	if err != nil {
		return doc, err
	}
	// profileNames maps profile IDs to names for the clients.
	profileNames := make(map[string]string, len(profiles))
	// p holds one profile row.
	for _, p := range profiles {
		profileNames[p.ID] = p.Name
		// rules holds the stored rules of the profile.
		rules, err := s.Store.ListProfileRules(ctx, p.ID)
		if err != nil {
			return doc, err
		}
		// cp holds the exported profile.
		cp := ConfigProfile{
			Name: p.Name, Description: p.Description, BuiltIn: p.ID == defaultProfileID,
			SignalboxTools: p.SignalboxTools, Rules: make([]ConfigRule, 0, len(rules)),
		}
		// r holds one stored rule.
		for _, r := range rules {
			cp.Rules = append(cp.Rules, ConfigRule{Kind: r.Kind, Server: slugs[r.ServerID.String], Tool: r.ToolName.String})
		}
		sortRules(cp.Rules)
		doc.Profiles = append(doc.Profiles, cp)
	}
	// clients holds every client, ordered by name.
	clients, err := s.Store.ListClients(ctx)
	if err != nil {
		return doc, err
	}
	// c holds one client row.
	for _, c := range clients {
		// pins holds the canonical pinned tool names; the pointer keeps an empty array in the export.
		pins := store.ParsePinnedTools(c.PinnedTools)
		doc.Clients = append(doc.Clients, ConfigClient{
			Name: c.Name, Description: c.Description, BuiltIn: c.ID == anonymousClientID, Profile: profileNames[c.ProfileID], Exposure: c.Exposure, PinnedTools: &pins,
		})
	}
	return doc, nil
}

// sortRules orders rules by kind, server, and tool, so equal rule sets
// export and compare equal.
func sortRules(rules []ConfigRule) {
	slices.SortFunc(rules, func(a, b ConfigRule) int {
		return cmp.Or(strings.Compare(a.Kind, b.Kind), strings.Compare(a.Server, b.Server), strings.Compare(a.Tool, b.Tool))
	})
}

// configServerOf converts one server row with its tool settings and presets
// to the document form. toolRows and presetRows may hold other servers' rows.
func configServerOf(row db.Server, toolRows []db.ToolSetting, presetRows []db.ToolPreset, secretNames map[string]string) (ConfigServer, error) {
	// spec holds the decoded stored spec.
	var spec upstream.ServerSpec
	if err := json.Unmarshal([]byte(row.Spec), &spec); err != nil {
		return ConfigServer{}, err
	}
	normalizeSpec(&spec)
	// out holds the exported server with empty lists instead of null.
	out := ConfigServer{
		Slug: row.Slug, DisplayName: row.DisplayName, Description: row.Description, Icon: row.Icon,
		Enabled: row.Enabled != 0, CallTimeoutMs: int(row.CallTimeoutMs), Spec: configSpecOf(spec, secretNames),
		Tools: []ConfigTool{}, Presets: []ToolPresetBody{},
	}
	// t holds one tool settings row.
	for _, t := range toolRows {
		if t.ServerID == row.ID {
			out.Tools = append(out.Tools, ConfigTool{
				Name: t.ToolName, Enabled: t.Enabled != 0, Alias: t.Alias, Description: t.Description, DescriptionMode: t.DescriptionMode,
			})
		}
	}
	// p holds one preset row.
	for _, p := range presetRows {
		if p.ServerID == row.ID {
			// preset holds the decoded preset with its raw arguments.
			preset := presetOf(p)
			out.Presets = append(out.Presets, ToolPresetBody{
				ToolName: preset.ToolName, Name: preset.Name, Description: preset.Description, Arguments: preset.Arguments,
			})
		}
	}
	return out, nil
}

// configSpecOf replaces the secret IDs of spec with secret names. An ID
// without a secret becomes an empty name, which an import rejects.
func configSpecOf(spec upstream.ServerSpec, secretNames map[string]string) ConfigServerSpec {
	// out holds the converted spec.
	out := ConfigServerSpec{
		Kind: spec.Kind, Container: spec.Container, Package: spec.Package, Runtime: spec.Runtime,
		Env: make([]ConfigEnvVar, 0, len(spec.Env)),
	}
	// v holds one env entry.
	for _, v := range spec.Env {
		out.Env = append(out.Env, ConfigEnvVar{Name: v.Name, Literal: v.Literal, SecretName: secretNames[v.SecretID]})
	}
	if spec.Remote != nil {
		// r holds the source remote block.
		r := spec.Remote
		out.Remote = &ConfigRemoteSource{
			URL: r.URL, Transport: r.Transport, Headers: make([]ConfigHeaderVar, 0, len(r.Headers)),
			Auth: ConfigRemoteAuth{
				Type: r.Auth.Type, SecretName: secretNames[r.Auth.SecretID],
				ClientID: r.Auth.ClientID, ClientSecretName: secretNames[r.Auth.ClientSecretID],
			},
		}
		// h holds one header entry.
		for _, h := range r.Headers {
			out.Remote.Headers = append(out.Remote.Headers, ConfigHeaderVar{Name: h.Name, Literal: h.Literal, SecretName: secretNames[h.SecretID]})
		}
	}
	return out
}

// specOfConfig replaces the secret names of a document spec with secret
// IDs through secretIDs. An unknown name maps to an empty ID.
func specOfConfig(cs ConfigServerSpec, secretIDs map[string]string) upstream.ServerSpec {
	// out holds the converted spec.
	out := upstream.ServerSpec{
		Kind: cs.Kind, Container: cs.Container, Package: cs.Package, Runtime: cs.Runtime,
		Env: make([]upstream.EnvVar, 0, len(cs.Env)),
	}
	// v holds one env entry.
	for _, v := range cs.Env {
		out.Env = append(out.Env, upstream.EnvVar{Name: v.Name, Literal: v.Literal, SecretID: secretIDs[v.SecretName]})
	}
	if cs.Remote != nil {
		// r holds the document remote block.
		r := cs.Remote
		out.Remote = &upstream.RemoteSource{
			URL: r.URL, Transport: r.Transport, Headers: make([]upstream.HeaderVar, 0, len(r.Headers)),
			Auth: upstream.RemoteAuth{
				Type: r.Auth.Type, SecretID: secretIDs[r.Auth.SecretName],
				ClientID: r.Auth.ClientID, ClientSecretID: secretIDs[r.Auth.ClientSecretName],
			},
		}
		// h holds one header entry.
		for _, h := range r.Headers {
			out.Remote.Headers = append(out.Remote.Headers, upstream.HeaderVar{Name: h.Name, Literal: h.Literal, SecretID: secretIDs[h.SecretName]})
		}
	}
	return out
}

// specSecretNames returns the secret names that a document spec references.
func specSecretNames(cs ConfigServerSpec) []string {
	// names holds the referenced names, with empty entries for unset fields.
	names := []string{}
	// v holds one env entry.
	for _, v := range cs.Env {
		names = append(names, v.SecretName)
	}
	if cs.Remote != nil {
		// h holds one header entry.
		for _, h := range cs.Remote.Headers {
			names = append(names, h.SecretName)
		}
		names = append(names, cs.Remote.Auth.SecretName, cs.Remote.Auth.ClientSecretName)
	}
	return slices.DeleteFunc(names, func(n string) bool { return n == "" })
}
