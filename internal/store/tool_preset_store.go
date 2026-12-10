package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/oklog/ulid/v2"

	"signalbox/internal/store/db"
)

// ErrPresetNameTaken reports a second preset with the same name on one server.
var ErrPresetNameTaken = errors.New("store: preset name already taken")

// ToolPresetParams holds the editable fields of one tool preset.
type ToolPresetParams struct {
	// ServerID is the owning server row ID.
	ServerID string
	// ToolName is the upstream name of the base tool.
	ToolName string
	// Name is the preset name, unique per server.
	Name string
	// Description is the preset description; empty keeps the base description.
	Description string
	// Arguments is the JSON object of fixed argument values.
	Arguments string
}

// CreateToolPreset inserts one preset and returns its ID. It returns
// ErrPresetNameTaken when the server already has a preset with the name.
func (s *Store) CreateToolPreset(ctx context.Context, p ToolPresetParams) (string, error) {
	// id holds the new preset ULID.
	id := ulid.Make().String()
	// now holds the creation time in Unix milliseconds.
	now := nowMillis()
	err := s.writes.InsertToolPreset(ctx, db.InsertToolPresetParams{
		ID: id, ServerID: p.ServerID, ToolName: p.ToolName, Name: p.Name,
		Description: p.Description, Arguments: p.Arguments, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return "", ErrPresetNameTaken
		}
		return "", err
	}
	return id, nil
}

// UpdateToolPreset replaces the editable fields of one preset. It returns
// sql.ErrNoRows when the preset does not exist on the server and
// ErrPresetNameTaken when the new name collides.
func (s *Store) UpdateToolPreset(ctx context.Context, id string, p ToolPresetParams) error {
	// rows holds the affected row count; zero means the preset is missing.
	rows, err := s.writes.UpdateToolPreset(ctx, db.UpdateToolPresetParams{
		ToolName: p.ToolName, Name: p.Name, Description: p.Description, Arguments: p.Arguments,
		UpdatedAt: nowMillis(), ID: id, ServerID: p.ServerID,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return ErrPresetNameTaken
		}
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteToolPreset removes one preset; it returns sql.ErrNoRows when missing.
func (s *Store) DeleteToolPreset(ctx context.Context, serverID, id string) error {
	// rows holds the affected row count; zero means the preset is missing.
	rows, err := s.writes.DeleteToolPreset(ctx, db.DeleteToolPresetParams{ID: id, ServerID: serverID})
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// GetToolPreset returns one preset of a server; sql.ErrNoRows when missing.
func (s *Store) GetToolPreset(ctx context.Context, serverID, id string) (db.ToolPreset, error) {
	return s.reads.GetToolPreset(ctx, db.GetToolPresetParams{ID: id, ServerID: serverID})
}

// ListToolPresets returns the presets of one server ordered by name.
func (s *Store) ListToolPresets(ctx context.Context, serverID string) ([]db.ToolPreset, error) {
	return s.reads.ListToolPresets(ctx, serverID)
}

// ListAllToolPresets returns every preset ordered by server and name.
func (s *Store) ListAllToolPresets(ctx context.Context) ([]db.ToolPreset, error) {
	return s.reads.ListAllToolPresets(ctx)
}
