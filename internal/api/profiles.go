package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/oklog/ulid/v2"

	"signalbox/internal/policy"
	"signalbox/internal/store"
	"signalbox/internal/store/db"
)

// Rule is one profile allow rule from TDS section 5.5.2.
type Rule struct {
	// Kind is all, server, or tool.
	Kind string `json:"kind" enum:"all,server,tool"`
	// ServerID scopes server and tool rules.
	ServerID string `json:"serverId,omitempty"`
	// ToolName scopes tool rules to one upstream tool name.
	ToolName string `json:"toolName,omitempty"`
}

// Resolve checks the kind-to-field rules that struct tags cannot express.
func (r *Rule) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return ruleFieldErrors(r.Kind, r.ServerID, r.ToolName, prefix, "serverId", "toolName")
}

// ruleFieldErrors checks the kind-to-field rules of one rule: an all-servers
// rule has no server and no tool, a server rule has a server only, and a
// tool rule has both. serverField and toolField name the two scope fields
// under prefix in the error locations.
func ruleFieldErrors(kind, server, tool string, prefix *huma.PathBuffer, serverField, toolField string) []error {
	// errs collects the failures of this rule.
	var errs []error
	// fail appends one field error at the given location.
	fail := func(field, message string) {
		errs = append(errs, &huma.ErrorDetail{Location: prefix.With(field), Message: message})
	}
	switch kind {
	case policy.RuleAll:
		if server != "" {
			fail(serverField, "must be empty for an all-servers rule")
		}
		if tool != "" {
			fail(toolField, "must be empty for an all-servers rule")
		}
	case policy.RuleServer:
		if server == "" {
			fail(serverField, "is required for a server rule")
		}
		if tool != "" {
			fail(toolField, "must be empty for a server rule")
		}
	case policy.RuleTool:
		if server == "" {
			fail(serverField, "is required for a tool rule")
		}
		if tool == "" {
			fail(toolField, "is required for a tool rule")
		}
	}
	return errs
}

// Profile is one access profile with its rules.
type Profile struct {
	// ID is the profile ID; the built-in profile has ID default.
	ID string `json:"id"`
	// Name is the display name.
	Name string `json:"name"`
	// Description describes the profile.
	Description string `json:"description"`
	// BuiltIn is true for the default profile, which cannot be deleted.
	BuiltIn bool `json:"builtIn"`
	// Rules holds the allow rules; no rules means no access.
	Rules []Rule `json:"rules"`
	// SignalboxTools is the Signalbox tools level of the profile's clients.
	SignalboxTools string `json:"signalboxTools" enum:"off,read,operate,manage"`
	// CreatedAt is the creation time.
	CreatedAt time.Time `json:"createdAt"`
	// UpdatedAt is the last change time.
	UpdatedAt time.Time `json:"updatedAt"`
}

// ProfileBody is the editable part of a profile.
type ProfileBody struct {
	// Name is the display name.
	Name string `json:"name" minLength:"1" maxLength:"128"`
	// Description describes the profile.
	Description string `json:"description,omitempty"`
	// Rules replaces the rule set.
	Rules []Rule `json:"rules"`
	// SignalboxTools sets the Signalbox tools level: off (default), read, operate, or manage.
	SignalboxTools string `json:"signalboxTools,omitempty" enum:"off,read,operate,manage" default:"off"`
}

// ProfileOutput wraps one profile.
type ProfileOutput struct {
	// Body holds the profile.
	Body Profile
}

// ProfileListOutput wraps the profile list.
type ProfileListOutput struct {
	// Body holds the profiles ordered by name.
	Body []Profile
}

// CreateProfileInput is the create-profile request.
type CreateProfileInput struct {
	// Body holds the new profile.
	Body ProfileBody
}

// UpdateProfileInput is the update-profile request.
type UpdateProfileInput struct {
	// ID is the profile ID.
	ID string `path:"id"`
	// Body holds the new name, description, and rules.
	Body ProfileBody
}

// PreviewInput is the profile preview request.
type PreviewInput struct {
	// ID is the profile ID.
	ID string `path:"id"`
	// Body holds the rules to preview without saving.
	Body struct {
		// Rules holds the candidate rule set.
		Rules []Rule `json:"rules"`
		// SignalboxTools is the candidate Signalbox tools level; empty keeps the stored level.
		SignalboxTools string `json:"signalboxTools,omitempty" enum:"off,read,operate,manage"`
	}
}

// PreviewOutput lists the tools a rule set would expose.
type PreviewOutput struct {
	// Body holds the exposed tool names.
	Body struct {
		// Tools holds the exposed tool names, including the Signalbox tools of the level, sorted by name.
		Tools []string `json:"tools"`
		// Instructions is the MCP server instructions text that clients of
		// the profile receive; empty when the rules include no server.
		Instructions string `json:"instructions"`
		// TokenEstimate is the size of the exposed tool definitions and the
		// instructions in bytes divided by 4, rounded up: a rough count of
		// context tokens.
		TokenEstimate int `json:"tokenEstimate"`
	}
}

// registerProfiles registers the /profiles operations.
func (s *service) registerProfiles(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-profiles", Method: http.MethodGet, Path: "/profiles",
		Summary: "List profiles", Tags: []string{"profiles"}, Security: authed,
	}, s.listProfiles)
	huma.Register(api, huma.Operation{
		OperationID: "create-profile", Method: http.MethodPost, Path: "/profiles",
		Summary: "Create a profile", Tags: []string{"profiles"}, Security: authed,
		DefaultStatus: http.StatusCreated,
	}, s.createProfile)
	huma.Register(api, huma.Operation{
		OperationID: "get-profile", Method: http.MethodGet, Path: "/profiles/{id}",
		Summary: "Get a profile with its rules", Tags: []string{"profiles"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.getProfile)
	huma.Register(api, huma.Operation{
		OperationID: "update-profile", Method: http.MethodPut, Path: "/profiles/{id}",
		Summary: "Replace the name, description, and rules of a profile", Tags: []string{"profiles"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.updateProfile)
	huma.Register(api, huma.Operation{
		OperationID: "delete-profile", Method: http.MethodDelete, Path: "/profiles/{id}",
		Summary: "Delete a profile that no client uses", Tags: []string{"profiles"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.deleteProfile)
	huma.Register(api, huma.Operation{
		OperationID: "preview-profile", Method: http.MethodPost, Path: "/profiles/{id}/preview",
		Summary: "List the tools a rule set exposes without saving it", Tags: []string{"profiles"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.previewProfile)
}

// profileOf converts a profile row and its rule rows to the response type.
func (s *service) profileOf(ctx context.Context, row db.Profile) (Profile, error) {
	// rows holds the stored rules of the profile.
	rows, err := s.Store.ListProfileRules(ctx, row.ID)
	if err != nil {
		return Profile{}, err
	}
	// rules keeps the JSON field an array when the profile has no rules.
	rules := make([]Rule, 0, len(rows))
	// r holds one stored rule.
	for _, r := range rows {
		rules = append(rules, Rule{Kind: r.Kind, ServerID: r.ServerID.String, ToolName: r.ToolName.String})
	}
	return Profile{
		ID: row.ID, Name: row.Name, Description: row.Description, BuiltIn: row.BuiltIn != 0, Rules: rules,
		SignalboxTools: row.SignalboxTools, CreatedAt: unixTime(row.CreatedAt), UpdatedAt: unixTime(row.UpdatedAt),
	}, nil
}

// checkRules verifies that every rule names an existing server.
func (s *service) checkRules(ctx context.Context, rules []Rule) error {
	// servers holds every server row for the existence check.
	servers, err := s.Store.ListServers(ctx)
	if err != nil {
		return err
	}
	// known holds the server IDs.
	known := map[string]bool{}
	// sv holds one server row.
	for _, sv := range servers {
		known[sv.ID] = true
	}
	// i and r hold one rule with its index.
	for i, r := range rules {
		if r.ServerID != "" && !known[r.ServerID] {
			return fieldError("body.rules["+strconv.Itoa(i)+"].serverId", "unknown server")
		}
	}
	return nil
}

// ruleInputs converts API rules to store rule inputs.
func ruleInputs(rules []Rule) []store.ProfileRuleInput {
	// out holds the converted rules.
	out := make([]store.ProfileRuleInput, 0, len(rules))
	// r holds one API rule.
	for _, r := range rules {
		out = append(out, store.ProfileRuleInput{Kind: r.Kind, ServerID: r.ServerID, ToolName: r.ToolName})
	}
	return out
}

// listProfiles returns all profiles with their rules.
func (s *service) listProfiles(ctx context.Context, _ *struct{}) (*ProfileListOutput, error) {
	// rows holds every profile row.
	rows, err := s.Store.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	// out holds the list response.
	out := &ProfileListOutput{Body: make([]Profile, 0, len(rows))}
	// row holds one profile row.
	for _, row := range rows {
		// p holds the converted profile.
		p, err := s.profileOf(ctx, row)
		if err != nil {
			return nil, err
		}
		out.Body = append(out.Body, p)
	}
	return out, nil
}

// getProfile returns one profile with its rules.
func (s *service) getProfile(ctx context.Context, in *IDInput) (*ProfileOutput, error) {
	// row holds the stored profile.
	row, err := s.Store.GetProfile(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "profile")
	}
	// p holds the converted profile.
	p, err := s.profileOf(ctx, row)
	if err != nil {
		return nil, err
	}
	return &ProfileOutput{Body: p}, nil
}

// createProfile stores a new profile with its rules and re-syncs the gateway.
func (s *service) createProfile(ctx context.Context, in *CreateProfileInput) (*ProfileOutput, error) {
	if err := s.checkRules(ctx, in.Body.Rules); err != nil {
		return nil, err
	}
	// id holds the new profile ID.
	id := ulid.Make().String()
	if err := s.Store.SaveProfile(ctx, id, in.Body.Name, in.Body.Description, levelOrOff(in.Body.SignalboxTools), true, ruleInputs(in.Body.Rules)); err != nil {
		return nil, err
	}
	s.syncAll(ctx)
	s.audit(ctx, "profile.created", "profile", id, "Profile "+in.Body.Name+" created")
	return s.getProfile(ctx, &IDInput{ID: id})
}

// updateProfile replaces a profile and disconnects its clients so that they
// reconnect with the new tool set.
func (s *service) updateProfile(ctx context.Context, in *UpdateProfileInput) (*ProfileOutput, error) {
	if _, err := s.Store.GetProfile(ctx, in.ID); err != nil {
		return nil, notFound(err, "profile")
	}
	if err := s.checkRules(ctx, in.Body.Rules); err != nil {
		return nil, err
	}
	if err := s.Store.SaveProfile(ctx, in.ID, in.Body.Name, in.Body.Description, levelOrOff(in.Body.SignalboxTools), false, ruleInputs(in.Body.Rules)); err != nil {
		return nil, notFound(err, "profile")
	}
	s.syncAll(ctx)
	if err := s.disconnectProfileClients(ctx, in.ID); err != nil {
		return nil, err
	}
	s.audit(ctx, "profile.updated", "profile", in.ID, "Profile "+in.Body.Name+" updated")
	return s.getProfile(ctx, &IDInput{ID: in.ID})
}

// levelOrOff returns the Signalbox tools level, or off when it is empty.
func levelOrOff(level string) string {
	if level == "" {
		return policy.SystemOff
	}
	return level
}

// disconnectProfileClients ends the sessions of every client on a profile. It
// runs after a committed write, so a cancelled request cannot skip it.
func (s *service) disconnectProfileClients(ctx context.Context, profileID string) error {
	// listCtx outlives a request that is cancelled after the commit.
	listCtx, cancel := postCommitContext(ctx)
	defer cancel()
	// clients holds every client row.
	clients, err := s.Store.ListClients(listCtx)
	if err != nil {
		return err
	}
	// c holds one client row.
	for _, c := range clients {
		if c.ProfileID == profileID {
			s.Gateway.DisconnectClient(c.ID)
		}
	}
	return nil
}

// deleteProfile removes a profile that is not built in and has no clients.
func (s *service) deleteProfile(ctx context.Context, in *IDInput) (*struct{}, error) {
	// row holds the profile for the name and the 404 check.
	row, err := s.Store.GetProfile(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "profile")
	}
	// clients holds every client row for the in-use check.
	clients, err := s.Store.ListClients(ctx)
	if err != nil {
		return nil, err
	}
	// c holds one client row.
	for _, c := range clients {
		if c.ProfileID == in.ID {
			return nil, huma.Error409Conflict("profile is used by a client")
		}
	}
	if err := s.Store.DeleteProfile(ctx, in.ID); err != nil {
		if errors.Is(err, store.ErrProfileInUse) {
			return nil, huma.Error409Conflict("profile is used by a client")
		}
		if errors.Is(err, store.ErrBuiltInProfile) {
			return nil, huma.Error409Conflict("the default profile cannot be deleted")
		}
		return nil, notFound(err, "profile")
	}
	s.syncAll(ctx)
	s.audit(ctx, "profile.deleted", "profile", in.ID, "Profile "+row.Name+" deleted")
	return nil, nil
}

// previewProfile builds the exposed tool names for a rule set over the
// current capability caches, without saving it.
func (s *service) previewProfile(ctx context.Context, in *PreviewInput) (*PreviewOutput, error) {
	// row holds the profile for the 404 check and the name.
	row, err := s.Store.GetProfile(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "profile")
	}
	if err := s.checkRules(ctx, in.Body.Rules); err != nil {
		return nil, err
	}
	// rules holds the candidate rules in policy form.
	rules := make([]policy.ProfileRule, 0, len(in.Body.Rules))
	// r holds one candidate rule.
	for _, r := range in.Body.Rules {
		rules = append(rules, policy.ProfileRule{Kind: r.Kind, ServerID: r.ServerID, ToolName: r.ToolName})
	}
	// inputs holds the per-server caches and tool flags.
	inputs, err := s.serverCaps(ctx)
	if err != nil {
		return nil, err
	}
	// separator joins slug and tool name.
	separator, err := s.setting(ctx, store.SettingToolSeparator, "__")
	if err != nil {
		return nil, err
	}
	// level holds the candidate Signalbox tools level, or the stored one.
	level := in.Body.SignalboxTools
	if level == "" {
		level = row.SignalboxTools
	}
	// view holds the exposed set of the candidate rules.
	view := policy.BuildProfileView(policy.Profile{ID: row.ID, Name: row.Name, Rules: rules, SignalboxTools: level}, inputs, separator)
	// out holds the response.
	out := &PreviewOutput{}
	out.Body.Tools = make([]string, 0, len(view.Tools)+len(view.SystemTools))
	out.Body.Instructions = view.Instructions
	// size sums the bytes of the instructions and the JSON definitions that the client receives.
	size := len(view.Instructions)
	// t holds one exposed tool.
	for _, t := range view.Tools {
		out.Body.Tools = append(out.Body.Tools, t.Name)
		// raw holds the JSON of the name, description, and input schema of the tool.
		raw, err := json.Marshal(toolDefinition{Name: t.Name, Description: t.Tool.Description, InputSchema: t.Tool.InputSchema})
		if err != nil {
			return nil, err
		}
		size += len(raw)
	}
	// name holds one exposed Signalbox tool name.
	for _, name := range view.SystemTools {
		out.Body.Tools = append(out.Body.Tools, name)
		// def holds the definition of the Signalbox tool.
		def := systemToolDef(strings.TrimPrefix(name, policy.SystemServerID+separator))
		if def == nil {
			continue
		}
		// raw holds the JSON of the name, description, and input schema of the tool.
		raw, err := json.Marshal(toolDefinition{Name: name, Description: def.Description, InputSchema: def.InputSchema})
		if err != nil {
			return nil, err
		}
		size += len(raw)
	}
	sort.Strings(out.Body.Tools)
	out.Body.TokenEstimate = (size + 3) / 4
	return out, nil
}

// toolDefinition is the part of a tool that the token estimate counts.
type toolDefinition struct {
	// Name is the exposed tool name.
	Name string `json:"name"`
	// Description is the upstream description.
	Description string `json:"description,omitempty"`
	// InputSchema is the upstream input schema.
	InputSchema any `json:"inputSchema"`
}

// serverCaps builds the profile view input from the store: every server with
// its decoded capability cache and tool flags.
func (s *service) serverCaps(ctx context.Context) ([]policy.ServerCaps, error) {
	// servers holds every server row.
	servers, err := s.Store.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	// caps holds every cached capability row.
	caps, err := s.Store.ListServerCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	// decoded maps server IDs to their decoded lists.
	decoded := map[string]*store.CachedLists{}
	// instructions maps server IDs to their cached upstream instructions.
	instructions := map[string]string{}
	// c holds one capability row; an undecodable row contributes nothing.
	for _, c := range caps {
		instructions[c.ServerID] = c.Instructions
		lists, err := store.UnmarshalLists(c.Tools, c.Prompts, c.Resources, c.Templates)
		if err != nil {
			continue
		}
		decoded[c.ServerID] = &lists
	}
	// toolConfig holds the tool flags, overrides, and presets of every server.
	toolConfig, err := policy.LoadToolConfig(ctx, s.Store)
	if err != nil {
		return nil, err
	}
	// out holds the view inputs.
	out := make([]policy.ServerCaps, 0, len(servers))
	// sv holds one server row.
	for _, sv := range servers {
		// input holds the view input of the server.
		input := policy.ServerCaps{
			ServerID: sv.ID, Slug: sv.Slug, Enabled: sv.Enabled != 0, Cached: decoded[sv.ID],
			DisplayName: sv.DisplayName, Description: sv.Description, Instructions: instructions[sv.ID],
		}
		toolConfig.Apply(&input)
		out = append(out, input)
	}
	return out, nil
}
