// Completions: each profile server answers completion/complete by routing
// the prompt or resource reference to its upstream server.
package gateway

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/policy"
)

// Completion reference types of the MCP spec.
const (
	// refPrompt completes a prompt argument.
	refPrompt = "ref/prompt"
	// refResource completes a variable of a resource template.
	refResource = "ref/resource"
)

// completionHandler returns the completion/complete handler of one profile
// server. A prompt reference uses the exposed prompt name and goes upstream
// with the upstream name; a resource reference goes upstream unchanged. A
// reference outside the profile view is -32602. A server that is not Ready
// or does not declare completions gives an empty result. Completions are not
// calls, so the handler records no call event.
func (g *Gateway) completionHandler(profileID string) func(context.Context, *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
	return func(ctx context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
		// view holds the exposed set of the profile.
		view, _ := g.ProfileView(profileID)
		// serverID and ref hold the owning server and the upstream reference.
		serverID, ref, ok := completionTarget(view, req.Params.Ref)
		if !ok {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Unknown reference."}
		}
		// empty is the answer when the upstream cannot complete.
		empty := &mcp.CompleteResult{Completion: mcp.CompletionResultDetails{Values: []string{}}}
		// sm holds the routing data of the server; ready reports Ready.
		sm, _, ready := g.readyServer(serverID)
		if !ready {
			return empty, nil
		}
		// sess holds the live upstream session.
		sess, ok := g.upstream.Session(serverID)
		if !ok {
			return empty, nil
		}
		// init holds the upstream initialize or discover result.
		init := sess.InitializeResult()
		if init == nil || init.Capabilities == nil || init.Capabilities.Completions == nil {
			return empty, nil
		}
		// callCtx bounds the upstream request by the server timeout.
		callCtx, cancel := context.WithTimeout(ctx, g.callTimeout(ctx, sm))
		defer cancel()
		// res holds the upstream completion values.
		res, err := sess.Complete(callCtx, &mcp.CompleteParams{
			Argument: req.Params.Argument, Context: req.Params.Context, Ref: ref,
		})
		if err != nil {
			// jerr holds the upstream JSON-RPC error for pass-through.
			var jerr *jsonrpc.Error
			if errors.As(err, &jerr) {
				return nil, prefixError(jerr, sm.slug)
			}
			return nil, err
		}
		g.upstream.MarkActivity(serverID)
		return &mcp.CompleteResult{Completion: res.Completion}, nil
	}
}

// completionTarget maps one downstream completion reference to its owning
// server and the upstream reference. Prompts match by exposed name.
// Resources match a listed URI, a template string, or a URI that a template
// matches, with the same routing as resources/read.
func completionTarget(view policy.ProfileView, ref *mcp.CompleteReference) (string, *mcp.CompleteReference, bool) {
	if ref == nil {
		return "", nil, false
	}
	switch ref.Type {
	case refPrompt:
		// p holds one exposed prompt for the name check.
		for _, p := range view.Prompts {
			if p.Name == ref.Name {
				return p.ServerID, &mcp.CompleteReference{Type: refPrompt, Name: p.UpstreamName}, true
			}
		}
	case refResource:
		// t holds one exposed template for the template string check.
		for _, t := range view.Templates {
			if t.URITemplate == ref.URI {
				return t.ServerID, &mcp.CompleteReference{Type: refResource, URI: ref.URI}, true
			}
		}
		// owner holds the server of a listed URI or template match.
		if owner, found := viewOwner(view, KindResource, ref.URI); found {
			return owner, &mcp.CompleteReference{Type: refResource, URI: ref.URI}, true
		}
	}
	return "", nil, false
}
