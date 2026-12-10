package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/store"
	"signalbox/internal/store/db"
)

// ToolPreset is one parameter preset: an extra tool that calls a base tool
// with fixed argument values (TDS 5.5.3).
type ToolPreset struct {
	// ID is the preset ID.
	ID string `json:"id"`
	// ToolName is the upstream name of the base tool.
	ToolName string `json:"toolName"`
	// Name is the preset name; the exposed name is slug, separator, and this name.
	Name string `json:"name"`
	// Description replaces the base description when not empty.
	Description string `json:"description"`
	// Arguments holds the fixed argument values as raw JSON, so numbers keep every digit.
	Arguments map[string]json.RawMessage `json:"arguments"`
	// CreatedAt is the creation time.
	CreatedAt time.Time `json:"createdAt"`
	// UpdatedAt is the last change time.
	UpdatedAt time.Time `json:"updatedAt"`
}

// ToolPresetBody is the editable part of a preset.
type ToolPresetBody struct {
	// ToolName is the upstream name of the base tool.
	ToolName string `json:"toolName" minLength:"1"`
	// Name is the preset name, unique among the tool names, aliases, and presets of the server.
	Name string `json:"name" pattern:"^[A-Za-z0-9_-]{1,64}$"`
	// Description replaces the base description when not empty.
	Description string `json:"description" maxLength:"4000"`
	// Arguments holds the fixed values; each key must be a property of the base tool input schema.
	Arguments map[string]json.RawMessage `json:"arguments"`
}

// ToolPresetListOutput wraps the preset list.
type ToolPresetListOutput struct {
	// Body holds the presets ordered by name.
	Body []ToolPreset
}

// ToolPresetOutput wraps one preset.
type ToolPresetOutput struct {
	// Body holds the preset.
	Body ToolPreset
}

// CreateToolPresetInput is the preset creation request.
type CreateToolPresetInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// Body holds the new preset.
	Body ToolPresetBody
}

// ToolPresetInput addresses one preset of a server.
type ToolPresetInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// PresetID is the preset ID.
	PresetID string `path:"presetId"`
}

// UpdateToolPresetInput is the preset change request.
type UpdateToolPresetInput struct {
	// ID is the server ID.
	ID string `path:"id"`
	// PresetID is the preset ID.
	PresetID string `path:"presetId"`
	// Body holds the new preset values.
	Body ToolPresetBody
}

// registerPresets registers the /servers/{id}/presets operations.
func (s *service) registerPresets(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-tool-presets", Method: http.MethodGet, Path: "/servers/{id}/presets",
		Summary: "List the parameter presets of a server", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound},
	}, s.listToolPresets)
	huma.Register(api, huma.Operation{
		OperationID: "create-tool-preset", Method: http.MethodPost, Path: "/servers/{id}/presets",
		Summary: "Create a parameter preset", Tags: []string{"servers"}, Security: authed,
		DefaultStatus: http.StatusCreated, Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.createToolPreset)
	huma.Register(api, huma.Operation{
		OperationID: "update-tool-preset", Method: http.MethodPut, Path: "/servers/{id}/presets/{presetId}",
		Summary: "Change a parameter preset", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, s.updateToolPreset)
	huma.Register(api, huma.Operation{
		OperationID: "delete-tool-preset", Method: http.MethodDelete, Path: "/servers/{id}/presets/{presetId}",
		Summary: "Delete a parameter preset", Tags: []string{"servers"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound},
	}, s.deleteToolPreset)
}

// presetOf converts a preset row to the response type. An undecodable
// arguments column reads as an empty object.
func presetOf(row db.ToolPreset) ToolPreset {
	// args holds the decoded fixed arguments.
	args := map[string]json.RawMessage{}
	_ = json.Unmarshal([]byte(row.Arguments), &args)
	if args == nil {
		args = map[string]json.RawMessage{}
	}
	return ToolPreset{
		ID: row.ID, ToolName: row.ToolName, Name: row.Name, Description: row.Description, Arguments: args,
		CreatedAt: unixTime(row.CreatedAt), UpdatedAt: unixTime(row.UpdatedAt),
	}
}

// listToolPresets returns the presets of one server ordered by name.
func (s *service) listToolPresets(ctx context.Context, in *IDInput) (*ToolPresetListOutput, error) {
	if _, err := s.Store.GetServer(ctx, in.ID); err != nil {
		return nil, notFound(err, "server")
	}
	// rows holds the stored presets of the server.
	rows, err := s.Store.ListToolPresets(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	// out holds the list response with an empty array instead of null.
	out := &ToolPresetListOutput{Body: make([]ToolPreset, 0, len(rows))}
	// row holds one stored preset.
	for _, row := range rows {
		out.Body = append(out.Body, presetOf(row))
	}
	return out, nil
}

// createToolPreset validates and stores one preset.
func (s *service) createToolPreset(ctx context.Context, in *CreateToolPresetInput) (*ToolPresetOutput, error) {
	// server holds the stored server for the slug and the 404 check.
	server, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	// params holds the validated row values.
	params, err := s.checkPreset(ctx, in.ID, "", in.Body)
	if err != nil {
		return nil, err
	}
	// id holds the new preset ID.
	id, err := s.Store.CreateToolPreset(ctx, params)
	if err != nil {
		return nil, presetStoreError(err)
	}
	if err := s.syncServer(ctx, in.ID); err != nil {
		return nil, err
	}
	s.audit(ctx, "server.preset_created", "server", in.ID, "Preset "+in.Body.Name+" of "+server.Slug+" created")
	// row holds the stored preset for the response.
	row, err := s.Store.GetToolPreset(ctx, in.ID, id)
	if err != nil {
		return nil, err
	}
	return &ToolPresetOutput{Body: presetOf(row)}, nil
}

// updateToolPreset validates and replaces one preset.
func (s *service) updateToolPreset(ctx context.Context, in *UpdateToolPresetInput) (*ToolPresetOutput, error) {
	// server holds the stored server for the slug and the 404 check.
	server, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	if _, err := s.Store.GetToolPreset(ctx, in.ID, in.PresetID); err != nil {
		return nil, notFound(err, "preset")
	}
	// params holds the validated row values.
	params, err := s.checkPreset(ctx, in.ID, in.PresetID, in.Body)
	if err != nil {
		return nil, err
	}
	if err := s.Store.UpdateToolPreset(ctx, in.PresetID, params); err != nil {
		return nil, presetStoreError(err)
	}
	if err := s.syncServer(ctx, in.ID); err != nil {
		return nil, err
	}
	s.audit(ctx, "server.preset_updated", "server", in.ID, "Preset "+in.Body.Name+" of "+server.Slug+" updated")
	// row holds the stored preset for the response.
	row, err := s.Store.GetToolPreset(ctx, in.ID, in.PresetID)
	if err != nil {
		return nil, err
	}
	return &ToolPresetOutput{Body: presetOf(row)}, nil
}

// deleteToolPreset removes one preset.
func (s *service) deleteToolPreset(ctx context.Context, in *ToolPresetInput) (*struct{}, error) {
	// server holds the stored server for the slug and the 404 check.
	server, err := s.Store.GetServer(ctx, in.ID)
	if err != nil {
		return nil, notFound(err, "server")
	}
	// row holds the preset for the name in the activity text and the 404 check.
	row, err := s.Store.GetToolPreset(ctx, in.ID, in.PresetID)
	if err != nil {
		return nil, notFound(err, "preset")
	}
	if err := s.Store.DeleteToolPreset(ctx, in.ID, in.PresetID); err != nil {
		return nil, notFound(err, "preset")
	}
	if err := s.syncServer(ctx, in.ID); err != nil {
		return nil, err
	}
	s.audit(ctx, "server.preset_deleted", "server", in.ID, "Preset "+row.Name+" of "+server.Slug+" deleted")
	return nil, nil
}

// presetStoreError maps a store error of a preset write to an API error.
func presetStoreError(err error) error {
	if errors.Is(err, store.ErrPresetNameTaken) {
		return huma.Error409Conflict("preset name already in use", &huma.ErrorDetail{Location: "body.name", Message: "already in use"})
	}
	return notFound(err, "preset")
}

// checkPreset validates a preset body for a server and returns the store
// values. exceptPreset is the ID of the preset under change, empty on create.
// The base tool must be cached, the name must not collide with a tool name,
// alias, or other preset (409), and each fixed argument must name a property
// of the base input schema (422).
func (s *service) checkPreset(ctx context.Context, serverID, exceptPreset string, body ToolPresetBody) (store.ToolPresetParams, error) {
	// lists holds the cached tools that the base tool must match.
	lists, err := s.cachedLists(ctx, serverID)
	if err != nil {
		return store.ToolPresetParams{}, err
	}
	// properties holds the property names of the base input schema; nil when the tool is unknown.
	var properties map[string]any
	// known reports whether the cache lists the base tool.
	known := false
	// t holds one cached tool.
	for _, t := range lists.Tools {
		if t.Name == body.ToolName {
			known = true
			// schema holds the base input schema as a JSON object.
			schema, _ := t.InputSchema.(map[string]any)
			properties, _ = schema["properties"].(map[string]any)
		}
	}
	if !known {
		return store.ToolPresetParams{}, fieldError("body.toolName", "unknown tool")
	}
	// names holds the argument names in sorted order for a stable error.
	names := make([]string, 0, len(body.Arguments))
	for name := range body.Arguments {
		names = append(names, name)
	}
	sort.Strings(names)
	// name holds one fixed argument name.
	for _, name := range names {
		if _, ok := properties[name]; !ok {
			return store.ToolPresetParams{}, fieldError("body.arguments."+name, "not a parameter of the tool")
		}
	}
	if err := s.checkNameFree(ctx, serverID, body.Name, "body.name", "", exceptPreset); err != nil {
		return store.ToolPresetParams{}, err
	}
	// raw holds the arguments JSON for storage; a nil map stores an empty object.
	args := body.Arguments
	if args == nil {
		args = map[string]json.RawMessage{}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return store.ToolPresetParams{}, err
	}
	return store.ToolPresetParams{
		ServerID: serverID, ToolName: body.ToolName, Name: body.Name,
		Description: body.Description, Arguments: string(raw),
	}, nil
}

// checkNameFree returns a 409 when name equals an upstream tool name, a tool
// alias, or a preset name of the server. The tool named exceptTool (its own
// name and alias) and the preset with ID exceptPreset do not count.
func (s *service) checkNameFree(ctx context.Context, serverID, name, location, exceptTool, exceptPreset string) error {
	// lists holds the cached tools whose names count.
	lists, err := s.cachedLists(ctx, serverID)
	if err != nil {
		return err
	}
	// t holds one cached tool.
	for _, t := range lists.Tools {
		if t.Name == name && t.Name != exceptTool {
			return nameConflict(location, name)
		}
	}
	// settings holds the stored tool settings whose aliases count.
	settings, err := s.Store.ListToolSettings(ctx, serverID)
	if err != nil {
		return err
	}
	// setting holds one stored tool settings row.
	for _, setting := range settings {
		if setting.Alias == name && setting.ToolName != exceptTool {
			return nameConflict(location, name)
		}
	}
	// presets holds the stored presets whose names count.
	presets, err := s.Store.ListToolPresets(ctx, serverID)
	if err != nil {
		return err
	}
	// p holds one stored preset.
	for _, p := range presets {
		if p.Name == name && p.ID != exceptPreset {
			return nameConflict(location, name)
		}
	}
	return nil
}

// nameConflict builds the 409 problem for a name that another tool, alias,
// or preset of the server uses.
func nameConflict(location, name string) error {
	return huma.Error409Conflict("name already in use by a tool, alias, or preset of the server",
		&huma.ErrorDetail{Location: location, Message: "already in use", Value: name})
}
