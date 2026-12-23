package store

import (
	"encoding/json"
	"slices"
)

// CanonicalPinnedTools returns the pinned tool names sorted and deduplicated,
// never nil, so callers can store or return a stable JSON array.
func CanonicalPinnedTools(pins []string) []string {
	if pins == nil {
		return []string{}
	}
	// out holds a sorted copy of the names.
	out := slices.Clone(pins)
	slices.Sort(out)
	return slices.Compact(out)
}

// ParsePinnedTools decodes a stored JSON array of pinned tool names into
// canonical sorted order. An empty or invalid value yields an empty slice.
func ParsePinnedTools(raw string) []string {
	if raw == "" {
		return []string{}
	}
	// pins holds the decoded names.
	var pins []string
	if err := json.Unmarshal([]byte(raw), &pins); err != nil {
		return []string{}
	}
	return CanonicalPinnedTools(pins)
}

// encodePinnedTools returns the canonical JSON array for storage.
func encodePinnedTools(pins []string) string {
	// raw holds the canonical JSON array.
	raw, _ := json.Marshal(CanonicalPinnedTools(pins))
	return string(raw)
}
