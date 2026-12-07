// Contract: resource template ownership matches RFC 6570 like the go-sdk
// resource router, and an upstream context.Canceled is recorded as a
// cancellation only when the downstream request context is done.
// Defect: a looser template matcher classifies a URI as allowed that the SDK
// then rejects, so no call event is recorded; an upstream cancellation with a
// live downstream context is recorded as a client cancellation.
// No stronger existing test covers this: the end-to-end tests read only URIs
// that match under both matchers and never cancel an upstream alone.
package gateway

import (
	"context"
	"testing"

	"signalbox/internal/policy"
)

func TestViewOwner_TemplateFollowsRFC6570(t *testing.T) {
	// view exposes one template of one server.
	view := policy.ProfileView{Templates: []policy.ExposedTemplate{{ServerID: "srv", URITemplate: "file:///docs/{id}"}}}
	// cases maps each URI to whether the template matches it.
	cases := map[string]bool{
		"file:///docs/a":   true,
		"file:///docs/a/b": false,
		"file:///docs/":    true,
		"file:///other/a":  false,
	}
	// uri and want hold one case.
	for uri, want := range cases {
		if _, got := viewOwner(view, KindResource, uri); got != want {
			t.Errorf("viewOwner(%q) found = %v, want %v", uri, got, want)
		}
	}
}

func TestCallError_UpstreamCancelNeedsDoneDownstream(t *testing.T) {
	// g is the gateway; the error mappers read no gateway state.
	g := &Gateway{}
	// sm names the upstream server.
	sm := serverMeta{slug: "aaa", displayName: "aaa"}
	// done is a cancelled downstream context; live is an open one.
	done, cancel := context.WithCancel(context.Background())
	cancel()
	live := context.Background()
	// calls maps each mapper to a function that returns the recorded outcome.
	calls := map[string]func(ctx context.Context) string{
		"tool": func(ctx context.Context) string {
			// outcome holds the reported outcome.
			var outcome string
			_, _ = g.toolCallError(ctx, ctx, context.Canceled, sm, func(o, _ string) { outcome = o })
			return outcome
		},
		"prompt": func(ctx context.Context) string {
			var outcome string
			_, _ = g.promptCallError(ctx, ctx, context.Canceled, sm, func(o, _ string) { outcome = o })
			return outcome
		},
		"resource": func(ctx context.Context) string {
			var outcome string
			_, _ = g.resourceCallError(ctx, ctx, context.Canceled, sm, func(o, _ string) { outcome = o })
			return outcome
		},
	}
	// name and call hold one mapper.
	for name, call := range calls {
		if got := call(done); got != OutcomeCancelled {
			t.Errorf("%s with a done downstream context: outcome = %q, want %q", name, got, OutcomeCancelled)
		}
		if got := call(live); got != OutcomeProtocolError {
			t.Errorf("%s with a live downstream context: outcome = %q, want %q", name, got, OutcomeProtocolError)
		}
	}
}
