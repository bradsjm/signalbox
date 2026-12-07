// Capability list encoding for the server_capabilities cache. The store
// owns the JSON columns and their content hash; the policy package consumes
// the decoded lists and the upstream manager stores them.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CachedLists holds one server's cached upstream definitions as go-sdk types.
type CachedLists struct {
	// Tools holds the cached tool definitions.
	Tools []*mcp.Tool
	// Prompts holds the cached prompt definitions.
	Prompts []*mcp.Prompt
	// Resources holds the cached resource definitions.
	Resources []*mcp.Resource
	// Templates holds the cached resource templates.
	Templates []*mcp.ResourceTemplate
}

// MarshalLists encodes cached capability lists to the server_capabilities
// JSON columns and returns the content hash over the encoded bytes.
func MarshalLists(tools []*mcp.Tool, prompts []*mcp.Prompt, resources []*mcp.Resource, templates []*mcp.ResourceTemplate) (toolsJSON, promptsJSON, resourcesJSON, templatesJSON, hash string, err error) {
	// encode marshals one list to JSON, using [] for a nil list.
	encode := func(v any) (string, error) {
		// raw holds the encoded list bytes.
		raw, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		if string(raw) == "null" {
			return "[]", nil
		}
		return string(raw), nil
	}
	// err reports the first list encoding failure.
	if toolsJSON, err = encode(tools); err != nil {
		return "", "", "", "", "", err
	}
	if promptsJSON, err = encode(prompts); err != nil {
		return "", "", "", "", "", err
	}
	if resourcesJSON, err = encode(resources); err != nil {
		return "", "", "", "", "", err
	}
	if templatesJSON, err = encode(templates); err != nil {
		return "", "", "", "", "", err
	}
	// sum holds the SHA-256 digest over the four encoded lists.
	sum := sha256.Sum256([]byte(toolsJSON + "\n" + promptsJSON + "\n" + resourcesJSON + "\n" + templatesJSON))
	return toolsJSON, promptsJSON, resourcesJSON, templatesJSON, hex.EncodeToString(sum[:]), nil
}

// UnmarshalLists decodes the server_capabilities JSON columns back to go-sdk types.
func UnmarshalLists(toolsJSON, promptsJSON, resourcesJSON, templatesJSON string) (CachedLists, error) {
	// out holds the decoded lists.
	var out CachedLists
	// decode unmarshals one column, treating empty as an empty list.
	decode := func(raw string, v any) error {
		if raw == "" {
			raw = "[]"
		}
		return json.Unmarshal([]byte(raw), v)
	}
	if err := decode(toolsJSON, &out.Tools); err != nil {
		return CachedLists{}, fmt.Errorf("store: decode tools: %w", err)
	}
	if err := decode(promptsJSON, &out.Prompts); err != nil {
		return CachedLists{}, fmt.Errorf("store: decode prompts: %w", err)
	}
	if err := decode(resourcesJSON, &out.Resources); err != nil {
		return CachedLists{}, fmt.Errorf("store: decode resources: %w", err)
	}
	if err := decode(templatesJSON, &out.Templates); err != nil {
		return CachedLists{}, fmt.Errorf("store: decode templates: %w", err)
	}
	// Upstreams can send null list entries; consumers dereference entries, so drop them.
	out.Tools = slices.DeleteFunc(out.Tools, func(t *mcp.Tool) bool { return t == nil })
	out.Prompts = slices.DeleteFunc(out.Prompts, func(p *mcp.Prompt) bool { return p == nil })
	// prompt holds one decoded prompt whose argument list loses null entries.
	for _, prompt := range out.Prompts {
		prompt.Arguments = slices.DeleteFunc(prompt.Arguments, func(a *mcp.PromptArgument) bool { return a == nil })
	}
	out.Resources = slices.DeleteFunc(out.Resources, func(r *mcp.Resource) bool { return r == nil })
	out.Templates = slices.DeleteFunc(out.Templates, func(t *mcp.ResourceTemplate) bool { return t == nil })
	return out, nil
}
