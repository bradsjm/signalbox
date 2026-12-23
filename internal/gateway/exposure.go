package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/policy"
)

// sessionOwner binds a legacy session to its client and initial URL choice.
type sessionOwner struct {
	// clientID is the authenticated downstream principal.
	clientID string
	// override is empty for clients using their saved exposure.
	override string
}

// modernRequest tracks cancellation independently of other URLs for this client.
type modernRequest struct {
	// cancel ends the in-flight HTTP request.
	cancel context.CancelFunc
	// overridden exempts this request from Automatic mode changes only.
	overridden bool
}

// exposureOverride reads the validated URL choice from the gateway's transport metadata.
func exposureOverride(ti *auth.TokenInfo) string {
	if ti == nil {
		return ""
	}
	// mode is empty when the URL uses the saved setting.
	mode, _ := ti.Extra["exposure"].(string)
	return mode
}

// serverKey selects a presentation of one authorized profile, never a session-specific tool set.
type serverKey struct {
	// profileID identifies the shared authorization view.
	profileID string
	// deferred lists discovery and invocation tools alongside any pins.
	deferred bool
	// pins encodes sorted unique names as JSON, or is empty for a plain presentation.
	pins string
}

// pinnedNames decodes a key produced by route, never arbitrary request data.
func (k serverKey) pinnedNames() []string {
	// names is empty for clients without pins.
	var names []string
	if k.pins != "" {
		_ = json.Unmarshal([]byte(k.pins), &names)
	}
	return names
}

// pinnedTools intersects a client's names with one authorized snapshot.
func pinnedTools(tools []policy.ExposedTool, names []string, separator string) []policy.ExposedTool {
	if len(names) == 0 {
		return nil
	}
	// pinned retains the original owners, schemas and presets.
	var pinned []policy.ExposedTool
	// tool is an upstream definition from this profile only.
	for _, tool := range tools {
		if _, ok := slices.BinarySearch(names, tool.Name); ok && !wrapperName(policy.SystemServerID+separator, tool.Name) {
			pinned = append(pinned, tool)
		}
	}
	return pinned
}

// ExposurePreview estimates the initial context of both presentations.
type ExposurePreview struct {
	// Automatic is the presentation selected for clients in automatic mode.
	Automatic string `json:"automatic" enum:"direct,deferred"`
	// DirectTokens counts instructions and individual tool definitions.
	DirectTokens int `json:"directTokens"`
	// DeferredTokens counts instructions, wrappers and permitted administration tools.
	DeferredTokens int `json:"deferredTokens"`
	// DeferredBytes is the unrounded cost before client pins.
	DeferredBytes int `json:"deferredBytes"`
	// ToolBytes maps eligible upstream names to their model-facing definition sizes.
	ToolBytes map[string]int `json:"toolBytes"`
	// UpstreamTools includes aliases and presets visible to this profile.
	UpstreamTools int `json:"upstreamTools"`
	// SystemTools counts administration tools that stay direct in both modes.
	SystemTools int `json:"systemTools"`
}

// automaticMode requires meaningful savings even for large catalogs.
func (p ExposurePreview) automaticMode() string {
	if (p.UpstreamTools >= 30 || p.DirectTokens >= 5000) && p.DirectTokens-p.DeferredTokens >= 2000 {
		return "deferred"
	}
	return "direct"
}

// automaticWithPins rounds once after adding definitions visible to this client.
func (p ExposurePreview) automaticWithPins(pins []string) string {
	// name contributes zero if unavailable or outside the profile.
	for _, name := range pins {
		p.DeferredBytes += p.ToolBytes[name]
	}
	p.DeferredTokens = (p.DeferredBytes + 3) / 4
	return p.automaticMode()
}

// deferredInstructions explains how to use upstream names without changing the server catalog.
func deferredInstructions(prefix, instructions string) string {
	return "Find upstream tools with " + prefix + "search_tools. Use the exact returned name and arguments with " + prefix + "call_tool.\n\n" + instructions
}

// definitionBytes measures the model-facing fields used in profile previews.
func definitionBytes(name string, tool *mcp.Tool) int {
	// raw encodes the same JSON fields as the direct catalog estimate. Definitions come from valid JSON.
	raw, _ := json.Marshal(struct {
		// Name is the exposed name rather than the upstream name.
		Name string `json:"name"`
		// Description includes the administrator's overrides.
		Description string `json:"description,omitempty"`
		// InputSchema describes the arguments the model must send.
		InputSchema any `json:"inputSchema"`
	}{name, tool.Description, tool.InputSchema})
	return len(raw)
}

// EstimateExposure uses four bytes per token for both saved and draft profile views.
func EstimateExposure(view policy.ProfileView, separator string, systemDef func(string) *mcp.Tool) ExposurePreview {
	// prefix starts all gateway-owned tool names.
	prefix := policy.SystemServerID + separator
	// common counts administration tools, which are never invoked through call_tool.
	common := 0
	// name identifies one permitted administration tool.
	for _, name := range view.SystemTools {
		if def := systemDef(strings.TrimPrefix(name, prefix)); def != nil {
			common += definitionBytes(name, def)
		}
	}
	// direct counts every exposed upstream definition.
	direct := common + len(view.Instructions)
	// sizes supplies the client editor and router with the same pin candidates.
	sizes := make(map[string]int, len(view.Tools))
	// tool includes the exposed alias or preset name.
	for _, tool := range view.Tools {
		// size is counted once even for tools that cannot be pinned.
		size := definitionBytes(tool.Name, tool.Tool)
		direct += size
		if !wrapperName(prefix, tool.Name) {
			sizes[tool.Name] = size
		}
	}
	// deferred counts the same definitions that the deferred server registers.
	deferred := common + len(deferredInstructions(prefix, view.Instructions))
	// wrapper is one of the two fixed definitions.
	for _, wrapper := range []*mcp.Tool{searchTool(prefix + "search_tools"), callTool(prefix + "call_tool")} {
		deferred += definitionBytes(wrapper.Name, wrapper)
	}
	// preview rounds the total bytes once per presentation.
	preview := ExposurePreview{
		DirectTokens: (direct + 3) / 4, DeferredTokens: (deferred + 3) / 4,
		UpstreamTools: len(view.Tools), SystemTools: len(view.SystemTools),
		DeferredBytes: deferred, ToolBytes: sizes,
	}
	preview.Automatic = preview.automaticMode()
	return preview
}

// Exposure returns the live estimate. Its tool sizes are read-only.
func (g *Gateway) Exposure(profileID string) *ExposurePreview {
	g.mu.RLock()
	defer g.mu.RUnlock()
	// preview is absent before the first sync or after deletion.
	preview, ok := g.exposure[profileID]
	if !ok {
		return nil
	}
	return &preview
}

// route resolves the configured mode against the current view. The caller holds g.mu.
func (g *Gateway) route(clientID, override string) (serverKey, bool) {
	// id, mode and pins come from one authenticated cache snapshot.
	id, mode, pins, ok := g.cache.ClientRoute(clientID)
	if override != "" {
		mode = override
	} else if mode == "auto" {
		mode = g.exposure[id].automaticWithPins(pins)
	}
	// key shares the direct server regardless of a client's saved pins.
	key := serverKey{profileID: id, deferred: mode == "deferred"}
	if key.deferred && len(pins) != 0 {
		// encoded is unambiguous even for names containing delimiters.
		encoded, _ := json.Marshal(pins)
		key.pins = string(encoded)
	}
	return key, ok
}

// wrapperName reserves discovery names even for older upstreams with the signalbox slug.
func wrapperName(prefix, name string) bool {
	return name == prefix+"search_tools" || name == prefix+"call_tool"
}

// callTool exposes no safety guarantees because the target may change external state.
func callTool(name string) *mcp.Tool {
	return &mcp.Tool{Name: name, Description: "Call an upstream tool by its exact exposed name. Pass arguments as an object matching the input schema returned by search_tools.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: new(true)},
		InputSchema: map[string]any{"type": "object", "required": []string{"name"}, "additionalProperties": false,
			"properties": map[string]any{"name": map[string]any{"type": "string", "minLength": 1}, "arguments": map[string]any{"type": "object"}}}}
}

// installDeferred registers stable handlers that read the current profile on every call.
func (g *Gateway) installDeferred(srv *mcp.Server, id, prefix string) {
	srv.AddTool(searchTool(prefix+"search_tools"), func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// started measures discovery separately from upstream execution.
		started := time.Now()
		g.mu.RLock()
		// index is immutable and contains only this profile's exposed tools.
		index := g.indexes[id]
		g.mu.RUnlock()
		// result contains the matching definitions or a search input error.
		result := index.search(req.Params.Arguments)
		g.recordSystemCall(ctx, req, requestClient(req), req.Params.Name, started, result, nil)
		return result, nil
	})
	srv.AddTool(callTool(prefix+"call_tool"), func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// started measures failures before the target handler takes over.
		started := time.Now()
		// input keeps argument numbers and nested objects intact for the normal forwarding path.
		var input struct {
			// Name must match the full exposed name in the current view.
			Name string `json:"name"`
			// Arguments excludes the wrapper's own parameters.
			Arguments json.RawMessage `json:"arguments"`
		}
		// decoder rejects unknown wrapper fields instead of silently dropping misplaced arguments.
		decoder := json.NewDecoder(bytes.NewReader(req.Params.Arguments))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || input.Name == "" || (len(input.Arguments) > 0 && input.Arguments[0] != '{') {
			// result records the wrapper error because no target was called.
			result := &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "Supply the exact tool name and an arguments object."}}}
			g.recordSystemCall(ctx, req, requestClient(req), req.Params.Name, started, result, nil)
			return result, nil
		}
		// target preserves the session, caller, progress token and multi-round input state.
		target := *req
		// params changes only the two fields supplied by the wrapper.
		params := *req.Params
		params.Name, params.Arguments = input.Name, input.Arguments
		target.Params = &params
		// view is the current authorization snapshot, independent of any prior search.
		view, _ := g.ProfileView(id)
		// tool is an upstream tool only, never a wrapper or an administration tool.
		for _, tool := range view.Tools {
			if tool.Name == input.Name && !wrapperName(prefix, input.Name) {
				return g.makeToolHandler(tool.ServerID, tool.UpstreamName, tool.Name, tool.Preset)(ctx, &target)
			}
		}
		// outcome distinguishes unknown targets from names visible to another profile.
		outcome, owner, system := g.classify(serverKey{profileID: id, deferred: true}, methodCallTool, &target)
		if system != "" {
			outcome, owner = OutcomeDenied, signalboxServerID
		} else if outcome == "" {
			outcome = OutcomeUnknown
		}
		// era, agent and version describe the caller of the unavailable target.
		era, agent, version, _ := requestFacts(req)
		g.emit(ctx, CallEvent{Started: started, Duration: time.Since(started), ClientID: requestClient(req), AgentName: agent, AgentVersion: version, Era: era,
			ServerID: owner, Kind: KindTool, Name: input.Name, Outcome: outcome, Error: "Unknown tool"})
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Unknown tool"}
	})
}
