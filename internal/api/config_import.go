package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/oklog/ulid/v2"

	"signalbox/internal/policy"
	"signalbox/internal/store"
	"signalbox/internal/store/db"
)

// Import actions of one item in a configuration import preview.
const (
	// importCreate marks an item that the gateway does not have.
	importCreate = "create"
	// importUpdate marks a matched item with at least one changed field.
	importUpdate = "update"
	// importUnchanged marks a matched item without changes.
	importUnchanged = "unchanged"
)

// ConfigImportItem is one item of the document and what the import does with it.
type ConfigImportItem struct {
	// Name is the slug of a server, the registry of a credential, or the name of other items.
	Name string `json:"name"`
	// Action is create, update, or unchanged.
	Action string `json:"action" enum:"create,update,unchanged"`
}

// ConfigImportError is one validation error of a configuration document.
type ConfigImportError struct {
	// Location is the field path, for example body.document.servers[0].spec.env[0].
	Location string `json:"location"`
	// Message describes the error.
	Message string `json:"message"`
}

// ConfigImportPreview lists the import actions per item kind, the secrets
// that need a value, and the validation errors.
type ConfigImportPreview struct {
	// Servers lists the servers of the document by slug.
	Servers []ConfigImportItem `json:"servers"`
	// Profiles lists the profiles of the document by name.
	Profiles []ConfigImportItem `json:"profiles"`
	// Clients lists the clients of the document by name.
	Clients []ConfigImportItem `json:"clients"`
	// Registries lists the registry credentials of the document by registry.
	Registries []ConfigImportItem `json:"registries"`
	// Secrets lists the listed and referenced secret names; existing secrets are unchanged.
	Secrets []ConfigImportItem `json:"secrets"`
	// MissingSecrets lists the secret names that the gateway does not have; the import needs a value for each.
	MissingSecrets []string `json:"missingSecrets"`
	// Errors lists the validation errors; the import applies only without errors.
	Errors []ConfigImportError `json:"errors"`
}

// ConfigImportPreviewRequest is the body of preview-config-import.
type ConfigImportPreviewRequest struct {
	// Document is the configuration document to check.
	Document ConfigDocument `json:"document"`
}

// ConfigImportRequest is the body of apply-config-import.
type ConfigImportRequest struct {
	// Document is the configuration document to merge into the gateway.
	Document ConfigDocument `json:"document"`
	// SecretValues holds a value for each missing secret, keyed by name; values of existing secrets are ignored.
	SecretValues map[string]string `json:"secretValues,omitempty"`
}

// ConfigImportPreviewInput is the preview-config-import request.
type ConfigImportPreviewInput struct {
	// Body holds the document.
	Body ConfigImportPreviewRequest
}

// ConfigImportInput is the apply-config-import request.
type ConfigImportInput struct {
	// Body holds the document and the missing secret values.
	Body ConfigImportRequest
}

// ConfigImportPreviewOutput wraps the preview, and the applied actions after an import.
type ConfigImportPreviewOutput struct {
	// Body holds the actions per item.
	Body ConfigImportPreview
}

// importPlan is the result of checking one document against the gateway:
// the preview, the store writes, and the effects that follow the commit.
type importPlan struct {
	// preview holds the actions, missing secrets, and errors.
	preview ConfigImportPreview
	// writes holds the store writes of the changed items.
	writes store.ImportPlan
	// applyServers lists the IDs of created and updated server rows.
	applyServers []string
	// signOut lists the IDs of servers whose OAuth URL or client changes.
	signOut []string
	// updatedProfiles holds the IDs of updated profiles; their clients reconnect.
	updatedProfiles map[string]bool
	// movedClients holds clients that change profile, exposure, or pinned tools.
	movedClients map[string]bool
}

// previewConfigImport checks a document and lists what an import would do.
// Validation errors are in the response, not a 422, so the UI can show
// them next to their items.
func (s *service) previewConfigImport(ctx context.Context, in *ConfigImportPreviewInput) (*ConfigImportPreviewOutput, error) {
	// p holds the checked plan.
	p, err := s.planImport(ctx, in.Body.Document, nil, false)
	if err != nil {
		return nil, err
	}
	return &ConfigImportPreviewOutput{Body: p.preview}, nil
}

// applyConfigImport merges a document into the gateway in one store
// transaction and then applies the changes: the token cache, the profile
// views, the changed servers, and the sessions of clients whose profile,
// exposure, or pinned tools changed. It returns 422 with the preview
// errors, or when a missing secret has no value.
func (s *service) applyConfigImport(ctx context.Context, in *ConfigImportInput) (*ConfigImportPreviewOutput, error) {
	// p holds the checked plan with the store writes.
	p, err := s.planImport(ctx, in.Body.Document, in.Body.SecretValues, true)
	if err != nil {
		return nil, err
	}
	if len(p.preview.Errors) > 0 {
		// details holds one problem detail per error.
		details := make([]error, 0, len(p.preview.Errors))
		// e holds one validation error.
		for _, e := range p.preview.Errors {
			details = append(details, &huma.ErrorDetail{Location: e.Location, Message: e.Message})
		}
		return nil, huma.Error422UnprocessableEntity("validation failed", details...)
	}
	// A token is bound to its server URL and client, as in updateServer: the
	// server signs out before the write and again after it, so a sign-in that
	// read the old row cannot store a token of the old target.
	// id holds one server whose OAuth target changes.
	for _, id := range p.signOut {
		if err := s.Upstream.SignOut(ctx, id); err != nil {
			return nil, err
		}
	}
	if err := s.Store.ApplyImport(ctx, p.writes); err != nil {
		if errors.Is(err, store.ErrImportConflict) {
			return nil, huma.Error409Conflict("The configuration changed during the import. Preview the import again.")
		}
		return nil, vaultError(err)
	}
	// postCtx outlives a request that is cancelled after the commit.
	postCtx, cancel := postCommitContext(ctx)
	defer cancel()
	// id holds one server whose OAuth target changed.
	for _, id := range p.signOut {
		if err := s.Upstream.SignOut(postCtx, id); err != nil {
			slog.Warn("config import sign out", "server", id, "error", err)
		}
	}
	// reloadErr holds a failed token cache reload; the other effects still run.
	reloadErr := s.Policy.Reload(postCtx)
	s.syncAll(postCtx)
	// id holds one created or updated server.
	for _, id := range p.applyServers {
		s.Upstream.Apply(id)
	}
	if len(p.updatedProfiles) > 0 || len(p.movedClients) > 0 {
		// clients holds every client row for the disconnects.
		clients, err := s.Store.ListClients(postCtx)
		if err != nil {
			return nil, err
		}
		// c holds one client row.
		for _, c := range clients {
			if p.updatedProfiles[c.ProfileID] || p.movedClients[c.ID] {
				s.Gateway.DisconnectClient(c.ID)
			}
		}
	}
	s.audit(ctx, "config.imported", "config", "", importSummary(p.preview))
	if reloadErr != nil {
		return nil, reloadErr
	}
	return &ConfigImportPreviewOutput{Body: p.preview}, nil
}

// importSummary returns the activity text with the created and updated
// counts of each item kind.
func importSummary(p ConfigImportPreview) string {
	// count returns the created and updated counts of one list.
	count := func(items []ConfigImportItem) string {
		// created and updated count the items by action.
		created, updated := 0, 0
		// it holds one item.
		for _, it := range items {
			switch it.Action {
			case importCreate:
				created++
			case importUpdate:
				updated++
			}
		}
		return strconv.Itoa(created) + " created, " + strconv.Itoa(updated) + " updated"
	}
	return "Configuration imported: servers " + count(p.Servers) + "; profiles " + count(p.Profiles) +
		"; clients " + count(p.Clients) + "; registry credentials " + count(p.Registries) + "; secrets " + count(p.Secrets)
}

// actionOf returns the import action of one item.
func actionOf(create, changed bool) string {
	switch {
	case create:
		return importCreate
	case changed:
		return importUpdate
	}
	return importUnchanged
}

// planImport checks doc against the gateway and builds the import plan. The
// match rules are the merge rules of TDS 5.9: servers by slug, registry
// credentials by registry, presets by server and name, profiles and clients
// by name, and the built-in profile and client by their built-in flag. Items
// of the gateway that the document does not name stay unchanged. With apply,
// each missing secret needs a non-empty value in values.
func (s *service) planImport(ctx context.Context, doc ConfigDocument, values map[string]string, apply bool) (*importPlan, error) {
	// p holds the plan under construction with empty lists instead of null.
	p := &importPlan{
		preview: ConfigImportPreview{
			Servers: []ConfigImportItem{}, Profiles: []ConfigImportItem{}, Clients: []ConfigImportItem{},
			Registries: []ConfigImportItem{}, Secrets: []ConfigImportItem{}, MissingSecrets: []string{},
			Errors: []ConfigImportError{},
		},
		updatedProfiles: map[string]bool{}, movedClients: map[string]bool{},
	}
	// secretIDs maps secret names to the IDs of existing and created secrets.
	secretIDs, err := s.planSecrets(ctx, p, doc, values, apply)
	if err != nil {
		return nil, err
	}
	if err := s.planRegistries(ctx, p, doc, secretIDs); err != nil {
		return nil, err
	}
	// serverIDs maps slugs of the gateway and the document to server IDs.
	serverIDs, err := s.planServers(ctx, p, doc, secretIDs)
	if err != nil {
		return nil, err
	}
	// profileIDs maps the profile names of the document to profile IDs.
	profileIDs, err := s.planProfiles(ctx, p, doc, serverIDs)
	if err != nil {
		return nil, err
	}
	if err := s.planClients(ctx, p, doc, profileIDs); err != nil {
		return nil, err
	}
	// flag returns the stored text form of a boolean setting.
	flag := func(on bool) string { return strconv.FormatBool(on) }
	p.writes.Settings = map[string]string{
		store.SettingToolSeparator:        doc.Settings.ToolSeparator,
		store.SettingPayloadCapture:       flag(doc.Settings.PayloadCapture),
		store.SettingDefaultCallTimeoutMs: strconv.Itoa(doc.Settings.DefaultCallTimeoutMs),
		store.SettingMetricsEnabled:       flag(doc.Settings.MetricsEnabled),
	}
	return p, nil
}

// fail records one validation error at a location under body.document.
func (p *importPlan) fail(location, message string) {
	p.preview.Errors = append(p.preview.Errors, ConfigImportError{Location: "body.document." + location, Message: message})
}

// planSecrets collects the listed and referenced secret names, matches them
// by name, and plans a new secret for each missing name. It returns the
// name-to-ID map that includes the IDs of the planned secrets.
func (s *service) planSecrets(ctx context.Context, p *importPlan, doc ConfigDocument, values map[string]string, apply bool) (map[string]string, error) {
	// metas holds every stored secret without its value.
	metas, err := s.Store.ListSecrets(ctx)
	if err != nil {
		return nil, err
	}
	// ids maps the stored secret names to their IDs.
	ids := make(map[string]string, len(metas))
	// m holds one stored secret.
	for _, m := range metas {
		ids[m.Name] = m.ID
	}
	// needed holds the listed and referenced names.
	needed := map[string]bool{}
	// listed holds the names of the secrets list, for the duplicate check.
	listed := map[string]bool{}
	// i and name hold one listed name with its index.
	for i, name := range doc.Secrets {
		// loc is the field path of the name.
		loc := "secrets[" + strconv.Itoa(i) + "]"
		if n := utf8.RuneCountInString(name); n == 0 || n > 128 {
			p.fail(loc, "must have 1 to 128 characters")
			continue
		}
		if listed[name] {
			p.fail(loc, "appears more than once")
			continue
		}
		listed[name] = true
		needed[name] = true
	}
	// r holds one registry credential.
	for _, r := range doc.Registries {
		needed[r.SecretName] = true
	}
	// sv holds one server.
	for _, sv := range doc.Servers {
		// name holds one referenced secret name.
		for _, name := range specSecretNames(sv.Spec) {
			needed[name] = true
		}
	}
	// name holds one needed name, in sorted order for a stable preview.
	for _, name := range slices.Sorted(maps.Keys(needed)) {
		if _, ok := ids[name]; ok {
			p.preview.Secrets = append(p.preview.Secrets, ConfigImportItem{Name: name, Action: importUnchanged})
			continue
		}
		p.preview.Secrets = append(p.preview.Secrets, ConfigImportItem{Name: name, Action: importCreate})
		p.preview.MissingSecrets = append(p.preview.MissingSecrets, name)
		ids[name] = ulid.Make().String()
		if !apply {
			continue
		}
		if values[name] == "" {
			p.preview.Errors = append(p.preview.Errors, ConfigImportError{Location: "body.secretValues." + name, Message: "is required for a missing secret"})
			continue
		}
		p.writes.Secrets = append(p.writes.Secrets, store.ImportSecret{ID: ids[name], Name: name, Value: values[name]})
	}
	return ids, nil
}

// planRegistries matches the registry credentials by registry and plans the
// created and changed ones.
func (s *service) planRegistries(ctx context.Context, p *importPlan, doc ConfigDocument, secretIDs map[string]string) error {
	// rows holds every stored credential.
	rows, err := s.Store.ListRegistryCredentials(ctx)
	if err != nil {
		return err
	}
	// byRegistry maps registries to stored credentials.
	byRegistry := make(map[string]db.RegistryCredential, len(rows))
	// r holds one stored credential.
	for _, r := range rows {
		byRegistry[r.Registry] = r
	}
	// seen holds the registries of the document, for the duplicate check.
	seen := map[string]bool{}
	// i and r hold one document credential with its index.
	for i, r := range doc.Registries {
		if seen[r.Registry] {
			p.fail("registries["+strconv.Itoa(i)+"].registry", "appears more than once")
			continue
		}
		seen[r.Registry] = true
		// params holds the credential fields with the resolved secret ID.
		params := store.RegistryCredentialParams{Registry: r.Registry, Username: r.Username, SecretID: secretIDs[r.SecretName]}
		// cur holds the matched credential.
		cur, exists := byRegistry[r.Registry]
		// changed reports a field change of a matched credential.
		changed := exists && (cur.Username != params.Username || cur.SecretID != params.SecretID)
		p.preview.Registries = append(p.preview.Registries, ConfigImportItem{Name: r.Registry, Action: actionOf(!exists, changed)})
		if exists && !changed {
			continue
		}
		// id holds the matched or new credential ID.
		id := cur.ID
		if !exists {
			id = ulid.Make().String()
		}
		p.writes.Registries = append(p.writes.Registries, store.ImportRegistry{ID: id, Create: !exists, RegistryCredentialParams: params})
	}
	return nil
}

// planServers matches the servers by slug, validates their specs with the
// create-server rules, and plans the created and changed servers, tool
// settings, and presets. It returns the slug-to-ID map of the gateway
// servers and the document servers.
func (s *service) planServers(ctx context.Context, p *importPlan, doc ConfigDocument, secretIDs map[string]string) (map[string]string, error) {
	// rows holds every stored server.
	rows, err := s.Store.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	// bySlug maps slugs to stored servers.
	bySlug := make(map[string]db.Server, len(rows))
	// ids maps every known slug to its server ID.
	ids := make(map[string]string, len(rows)+len(doc.Servers))
	// row holds one stored server.
	for _, row := range rows {
		bySlug[row.Slug] = row
		ids[row.Slug] = row.ID
	}
	// toolRows and presetRows hold the tool settings and presets of every server.
	toolRows, err := s.Store.ListAllToolSettings(ctx)
	if err != nil {
		return nil, err
	}
	presetRows, err := s.Store.ListAllToolPresets(ctx)
	if err != nil {
		return nil, err
	}
	// seen holds the slugs of the document, for the duplicate check.
	seen := map[string]bool{}
	// i and cs hold one document server with its index.
	for i, cs := range doc.Servers {
		// loc is the field path of the server.
		loc := "servers[" + strconv.Itoa(i) + "]"
		if cs.Slug == policy.SystemServerID {
			p.fail(loc+".slug", "is reserved for the Signalbox tools")
			continue
		}
		if seen[cs.Slug] {
			p.fail(loc+".slug", "appears more than once")
			continue
		}
		seen[cs.Slug] = true
		// spec holds the spec with secret IDs.
		spec := specOfConfig(cs.Spec, secretIDs)
		// e holds one spec rule failure.
		for _, e := range specErrors(spec, "body.document."+loc+".spec") {
			// d holds the location and message of the failure.
			if d, ok := e.(*huma.ErrorDetail); ok {
				p.preview.Errors = append(p.preview.Errors, ConfigImportError{Location: d.Location, Message: d.Message})
			}
		}
		// raw holds the spec JSON as the store keeps it.
		raw, err := encodeSpec(spec)
		if err != nil {
			return nil, err
		}
		// cur holds the matched server.
		cur, exists := bySlug[cs.Slug]
		// id holds the matched or new server ID.
		id := cur.ID
		if !exists {
			id = ulid.Make().String()
			ids[cs.Slug] = id
		}
		// rowChanged reports a change of a server row field.
		rowChanged := exists && (cur.DisplayName != cs.DisplayName || cur.Description != cs.Description || cur.Icon != cs.Icon ||
			(cur.Enabled != 0) != cs.Enabled || cur.CallTimeoutMs != int64(cs.CallTimeoutMs) || cur.Spec != raw)
		// toolsChanged reports a change of a tool setting or a preset.
		toolsChanged, err := s.planServerTools(ctx, p, loc, id, cs, toolRows, presetRows)
		if err != nil {
			return nil, err
		}
		p.preview.Servers = append(p.preview.Servers, ConfigImportItem{Name: cs.Slug, Action: actionOf(!exists, rowChanged || toolsChanged)})
		if exists && !rowChanged {
			continue
		}
		p.writes.Servers = append(p.writes.Servers, store.ImportServer{
			ID: id, Slug: cs.Slug, Create: !exists, SecretIDs: specSecretIDs(raw),
			UpdateServerParams: store.UpdateServerParams{
				DisplayName: cs.DisplayName, Description: cs.Description, Icon: cs.Icon, Kind: spec.Kind,
				Enabled: cs.Enabled, Spec: raw, CallTimeoutMs: int64(cs.CallTimeoutMs),
			},
		})
		p.applyServers = append(p.applyServers, id)
		if exists && oauthTargetChanged(cur.Spec, spec) {
			p.signOut = append(p.signOut, id)
		}
	}
	return ids, nil
}

// planServerTools plans the tool settings and presets of one document server
// with ID id, and checks the alias and preset names against the names that
// the server has after the merge: cached upstream tool names, aliases, and
// preset names (the update-tool-settings and create-tool-preset rules).
// It reports whether any tool setting or preset changes.
func (s *service) planServerTools(ctx context.Context, p *importPlan, loc, id string, cs ConfigServer, toolRows []db.ToolSetting, presetRows []db.ToolPreset) (bool, error) {
	// aliases maps tool names to their aliases after the merge.
	aliases := map[string]string{}
	// storedTools maps tool names to the stored settings of the server.
	storedTools := map[string]db.ToolSetting{}
	// t holds one stored tool settings row.
	for _, t := range toolRows {
		if t.ServerID == id {
			storedTools[t.ToolName] = t
			aliases[t.ToolName] = t.Alias
		}
	}
	// storedPresets maps preset names to the stored presets of the server.
	storedPresets := map[string]db.ToolPreset{}
	// presetNames holds the preset names after the merge.
	presetNames := map[string]bool{}
	// pr holds one stored preset.
	for _, pr := range presetRows {
		if pr.ServerID == id {
			storedPresets[pr.Name] = pr
			presetNames[pr.Name] = true
		}
	}
	// changed reports a planned tool settings or preset write.
	changed := false
	// toolSeen and presetSeen hold the names of the document, for the duplicate checks.
	toolSeen, presetSeen := map[string]bool{}, map[string]bool{}
	// j and t hold one document tool with its index.
	for j, t := range cs.Tools {
		if toolSeen[t.Name] {
			p.fail(loc+".tools["+strconv.Itoa(j)+"].name", "appears more than once")
			continue
		}
		toolSeen[t.Name] = true
		aliases[t.Name] = t.Alias
		// cur holds the stored settings; the zero value is enabled without overrides.
		cur, stored := storedTools[t.Name]
		if !stored {
			cur = db.ToolSetting{Enabled: 1, DescriptionMode: "none"}
		}
		if (cur.Enabled != 0) == t.Enabled && cur.Alias == t.Alias && cur.Description == t.Description && cur.DescriptionMode == t.DescriptionMode {
			continue
		}
		changed = true
		p.writes.ToolSettings = append(p.writes.ToolSettings, store.ToolSettingsParams{
			ServerID: id, ToolName: t.Name, Enabled: t.Enabled, Alias: t.Alias,
			Description: t.Description, DescriptionMode: t.DescriptionMode,
		})
	}
	// k and pb hold one document preset with its index.
	for k, pb := range cs.Presets {
		if presetSeen[pb.Name] {
			p.fail(loc+".presets["+strconv.Itoa(k)+"].name", "appears more than once")
			continue
		}
		presetSeen[pb.Name] = true
		presetNames[pb.Name] = true
		// args holds the fixed arguments; a missing map stores an empty object.
		args := pb.Arguments
		if args == nil {
			args = map[string]json.RawMessage{}
		}
		// raw holds the arguments JSON as the store keeps it.
		raw, err := json.Marshal(args)
		if err != nil {
			return false, err
		}
		// cur holds the matched preset.
		cur, exists := storedPresets[pb.Name]
		if exists && cur.ToolName == pb.ToolName && cur.Description == pb.Description && cur.Arguments == string(raw) {
			continue
		}
		changed = true
		// presetID holds the matched or new preset ID.
		presetID := cur.ID
		if !exists {
			presetID = ulid.Make().String()
		}
		p.writes.Presets = append(p.writes.Presets, store.ImportPreset{
			ID: presetID, Create: !exists,
			ToolPresetParams: store.ToolPresetParams{
				ServerID: id, ToolName: pb.ToolName, Name: pb.Name, Description: pb.Description, Arguments: string(raw),
			},
		})
	}
	// cached holds the upstream tool names of the capability cache; empty for a new server.
	cached := map[string]bool{}
	// lists holds the cached lists of the server.
	lists, err := s.cachedLists(ctx, id)
	if err != nil {
		return false, err
	}
	// t holds one cached tool.
	for _, t := range lists.Tools {
		cached[t.Name] = true
	}
	// aliasCount counts the tools that use each alias after the merge.
	aliasCount := map[string]int{}
	// a holds one alias.
	for _, a := range aliases {
		if a != "" {
			aliasCount[a]++
		}
	}
	// j and t hold one document tool with its index.
	for j, t := range cs.Tools {
		if t.Alias != "" && ((cached[t.Alias] && t.Alias != t.Name) || aliasCount[t.Alias] > 1 || presetNames[t.Alias]) {
			p.fail(loc+".tools["+strconv.Itoa(j)+"].alias", "already in use by a tool, alias, or preset of the server")
		}
	}
	// k and pb hold one document preset with its index.
	for k, pb := range cs.Presets {
		if cached[pb.Name] || aliasCount[pb.Name] > 0 {
			p.fail(loc+".presets["+strconv.Itoa(k)+"].name", "already in use by a tool, alias, or preset of the server")
		}
	}
	return changed, nil
}

// ruleKey returns a comparable form of one rule.
func ruleKey(kind, serverID, tool string) string {
	return kind + "\x00" + serverID + "\x00" + tool
}

// planProfiles matches the profiles, resolves rule servers by slug, and
// plans the created and changed profiles. It returns the name-to-ID map of
// the document profiles.
func (s *service) planProfiles(ctx context.Context, p *importPlan, doc ConfigDocument, serverIDs map[string]string) (map[string]string, error) {
	// rows holds every stored profile.
	rows, err := s.Store.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	// byID maps profile IDs to stored profiles; byName maps the names of
	// user profiles to them; allByName counts every stored profile by name.
	byID, byName, allByName := map[string]db.Profile{}, map[string][]db.Profile{}, map[string][]string{}
	// row holds one stored profile.
	for _, row := range rows {
		byID[row.ID] = row
		allByName[row.Name] = append(allByName[row.Name], row.ID)
		if row.ID != defaultProfileID {
			byName[row.Name] = append(byName[row.Name], row)
		}
	}
	// ids maps the document profile names to profile IDs.
	ids := map[string]string{}
	// seen holds the names of the document, for the duplicate check; builtIn marks a built-in entry.
	seen, builtIn := map[string]bool{}, false
	// i and cp hold one document profile with its index.
	for i, cp := range doc.Profiles {
		// loc is the field path of the profile.
		loc := "profiles[" + strconv.Itoa(i) + "]"
		if seen[cp.Name] {
			p.fail(loc+".name", "appears more than once")
			continue
		}
		seen[cp.Name] = true
		// cur holds the matched profile; exists reports a match.
		var cur db.Profile
		exists := false
		switch {
		case cp.BuiltIn && builtIn:
			p.fail(loc+".builtIn", "only one profile can be built in")
			continue
		case cp.BuiltIn:
			builtIn = true
			cur, exists = byID[defaultProfileID]
		case len(byName[cp.Name]) > 1:
			p.fail(loc+".name", "matches more than one profile of the gateway")
			continue
		case len(byName[cp.Name]) == 1:
			cur, exists = byName[cp.Name][0], true
		}
		// id holds the matched or new profile ID.
		id := cur.ID
		if !exists {
			id = ulid.Make().String()
		}
		ids[cp.Name] = id
		// rules holds the rules with resolved server IDs; keys holds their comparable form.
		rules, keys := make([]store.ProfileRuleInput, 0, len(cp.Rules)), make([]string, 0, len(cp.Rules))
		// k and r hold one rule with its index.
		for k, r := range cp.Rules {
			// serverID holds the resolved server of the rule.
			serverID := ""
			if r.Server != "" {
				var ok bool
				if serverID, ok = serverIDs[r.Server]; !ok {
					p.fail(loc+".rules["+strconv.Itoa(k)+"].server", "unknown server")
					continue
				}
			}
			rules = append(rules, store.ProfileRuleInput{Kind: r.Kind, ServerID: serverID, ToolName: r.Tool})
			keys = append(keys, ruleKey(r.Kind, serverID, r.Tool))
		}
		// changed reports a change of a matched profile.
		changed := false
		if exists {
			// stored holds the stored rules of the matched profile.
			stored, err := s.Store.ListProfileRules(ctx, id)
			if err != nil {
				return nil, err
			}
			// storedKeys holds their comparable form.
			storedKeys := make([]string, 0, len(stored))
			// r holds one stored rule.
			for _, r := range stored {
				storedKeys = append(storedKeys, ruleKey(r.Kind, r.ServerID.String, r.ToolName.String))
			}
			slices.Sort(keys)
			slices.Sort(storedKeys)
			changed = cur.Name != cp.Name || cur.Description != cp.Description || cur.SignalboxTools != cp.SignalboxTools || !slices.Equal(keys, storedKeys)
		}
		p.preview.Profiles = append(p.preview.Profiles, ConfigImportItem{Name: cp.Name, Action: actionOf(!exists, changed)})
		if exists && !changed {
			continue
		}
		if exists {
			p.updatedProfiles[id] = true
		}
		p.writes.Profiles = append(p.writes.Profiles, store.ImportProfile{
			ID: id, Create: !exists, Name: cp.Name, Description: cp.Description, SignalboxTools: cp.SignalboxTools, Rules: rules,
		})
	}
	// name and list hold the stored profile IDs of one name: a client can
	// name a stored profile that the document does not list, when exactly
	// one stored profile has the name.
	for name, list := range allByName {
		if _, ok := ids[name]; !ok && len(list) == 1 {
			ids[name] = list[0]
		}
	}
	return ids, nil
}

// planClients matches the clients, resolves their profiles by name, and
// plans the created and changed clients. New clients have no token.
func (s *service) planClients(ctx context.Context, p *importPlan, doc ConfigDocument, profileIDs map[string]string) error {
	// rows holds every stored client.
	rows, err := s.Store.ListClients(ctx)
	if err != nil {
		return err
	}
	// byID maps client IDs to stored clients; byName maps the names of user clients to them.
	byID, byName := map[string]db.Client{}, map[string][]db.Client{}
	// row holds one stored client.
	for _, row := range rows {
		byID[row.ID] = row
		if row.ID != anonymousClientID {
			byName[row.Name] = append(byName[row.Name], row)
		}
	}
	// seen holds the names of the document, for the duplicate check; builtIn marks a built-in entry.
	seen, builtIn := map[string]bool{}, false
	// i and cc hold one document client with its index.
	for i, cc := range doc.Clients {
		// loc is the field path of the client.
		loc := "clients[" + strconv.Itoa(i) + "]"
		if seen[cc.Name] {
			p.fail(loc+".name", "appears more than once")
			continue
		}
		seen[cc.Name] = true
		// pins holds the requested pinned names; nil keeps the stored set on update.
		var pins []string
		if cc.PinnedTools != nil {
			// valid reports whether every pinned name is non-empty.
			valid := true
			for j, name := range *cc.PinnedTools {
				if name == "" {
					p.fail(loc+".pinnedTools["+strconv.Itoa(j)+"]", "must not be empty")
					valid = false
				}
			}
			if !valid {
				continue
			}
			pins = store.CanonicalPinnedTools(*cc.PinnedTools)
		}
		// cur holds the matched client; exists reports a match.
		var cur db.Client
		exists := false
		switch {
		case cc.BuiltIn && builtIn:
			p.fail(loc+".builtIn", "only one client can be built in")
			continue
		case cc.BuiltIn:
			builtIn = true
			cur, exists = byID[anonymousClientID]
			if !exists {
				p.fail(loc+".builtIn", "the gateway has no built-in client")
				continue
			}
		case len(byName[cc.Name]) > 1:
			p.fail(loc+".name", "matches more than one client of the gateway")
			continue
		case len(byName[cc.Name]) == 1:
			cur, exists = byName[cc.Name][0], true
		}
		// profileID holds the resolved profile of the client.
		profileID, ok := profileIDs[cc.Profile]
		if !ok {
			p.fail(loc+".profile", "must name exactly one profile of the document or the gateway")
			continue
		}
		// pinsChanged reports a changed pinned set on an existing client.
		pinsChanged := exists && pins != nil && !slices.Equal(store.ParsePinnedTools(cur.PinnedTools), pins)
		// routeChanged identifies clients that must reconnect after import.
		routeChanged := cur.ProfileID != profileID || (cc.Exposure != "" && cc.Exposure != cur.Exposure) || pinsChanged
		// changed also includes edits that do not require a reconnect.
		changed := exists && (cur.Name != cc.Name || cur.Description != cc.Description || routeChanged)
		p.preview.Clients = append(p.preview.Clients, ConfigImportItem{Name: cc.Name, Action: actionOf(!exists, changed)})
		if exists && !changed {
			continue
		}
		// id holds the matched or new client ID.
		id := cur.ID
		if !exists {
			id = ulid.Make().String()
		}
		if exists && routeChanged {
			p.movedClients[id] = true
		}
		p.writes.Clients = append(p.writes.Clients, store.ImportClient{
			ID: id, Create: !exists, Name: cc.Name, Description: cc.Description, ProfileID: profileID, Exposure: cc.Exposure, PinnedTools: pins,
		})
	}
	return nil
}
