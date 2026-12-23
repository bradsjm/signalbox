// Contract: config export always writes pinnedTools for each client, including
// an explicit empty array, import stores sorted unique pins, keeps stored pins
// when the document omits the field, clears them for an explicit empty array,
// rejects empty names at the pinnedTools index, and disconnects clients whose
// pins changed.
// Defect: exporting empty pins by omission leaves old pins on the target,
// conflating omitted with empty overwrites or clears the wrong set, or a
// pin-only import leaves an old session open.
// No stronger test covers this: the config round-trip test covers other
// client fields, and client API tests do not cover config import presence.
package api

import (
	"net/http"
	"slices"
	"testing"
)

func TestConfig_PinnedToolsExportImportAndPresence(t *testing.T) {
	a := newEnv(t)
	cookieA := a.login()
	if r := a.do(http.MethodPost, "/api/v1/clients", map[string]any{
		"name": "pinned", "profileId": "default", "pinnedTools": []string{"b", "a", "b"},
	}, cookieA); r.status != http.StatusCreated {
		t.Fatalf("create pinned in a status = %d: %s", r.status, r.body)
	}
	if r := a.do(http.MethodPost, "/api/v1/clients", map[string]string{"name": "empty", "profileId": "default"}, cookieA); r.status != http.StatusCreated {
		t.Fatalf("create empty in a status = %d: %s", r.status, r.body)
	}
	doc, _ := exportDoc(t, a, cookieA)
	// clientOfDocument returns the exported client with the given name.
	clientOfDocument := func(document ConfigDocument, name string) ConfigClient {
		t.Helper()
		for _, c := range document.Clients {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("exported clients missing %q: %+v", name, document.Clients)
		return ConfigClient{}
	}
	pinned := clientOfDocument(doc, "pinned")
	if pinned.PinnedTools == nil || !slices.Equal(*pinned.PinnedTools, []string{"a", "b"}) {
		t.Fatalf("exported pinnedTools = %v, want [a b]", pinned.PinnedTools)
	}
	empty := clientOfDocument(doc, "empty")
	if empty.PinnedTools == nil || len(*empty.PinnedTools) != 0 {
		t.Fatalf("exported empty pinnedTools = %v, want explicit []", empty.PinnedTools)
	}

	b := newEnv(t)
	cookieB := b.login()
	b.addRemote(cookieB, "aaa")
	r := b.do(http.MethodPost, "/api/v1/clients", map[string]any{
		"name": "pinned", "profileId": "default", "pinnedTools": []string{"old"},
	}, cookieB)
	if r.status != http.StatusCreated {
		t.Fatalf("create pinned in b status = %d: %s", r.status, r.body)
	}
	var pinnedB struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	r.decode(t, &pinnedB)
	if r := b.do(http.MethodPost, "/api/v1/clients", map[string]any{
		"name": "empty", "profileId": "default", "pinnedTools": []string{"keep"},
	}, cookieB); r.status != http.StatusCreated {
		t.Fatalf("create empty in b status = %d: %s", r.status, r.body)
	}
	session, err := b.dial(pinnedB.Token, true)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if _, err := session.ListTools(b.ctx, nil); err != nil {
		t.Fatalf("initial ListTools = %v", err)
	}
	// Importing the export changes pins and ends the pinned client's session.
	if r := b.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": doc}, cookieB); r.status != http.StatusOK {
		t.Fatalf("import status = %d: %s", r.status, r.body)
	}
	got, _ := exportDoc(t, b, cookieB)
	pinned = clientOfDocument(got, "pinned")
	if pinned.PinnedTools == nil || !slices.Equal(*pinned.PinnedTools, []string{"a", "b"}) {
		t.Fatalf("pinnedTools after import = %v, want [a b]", pinned.PinnedTools)
	}
	empty = clientOfDocument(got, "empty")
	if empty.PinnedTools == nil || len(*empty.PinnedTools) != 0 {
		t.Fatalf("pinnedTools after import = %v, want explicit []", empty.PinnedTools)
	}
	if _, err := session.ListTools(b.ctx, nil); err == nil {
		t.Fatalf("session survived a pin-only import change")
	}

	// An empty pinned name in the document is rejected at its index and changes nothing.
	badPins := []string{"ok", ""}
	bad := configDoc([]ConfigServer{}, []ConfigProfile{}, []ConfigClient{
		{Name: "pinned", Profile: "Default", PinnedTools: &badPins},
	})
	var preview ConfigImportPreview
	r = b.do(http.MethodPost, "/api/v1/config/import/preview", map[string]any{"document": bad}, cookieB)
	if r.status != http.StatusOK {
		t.Fatalf("preview status = %d: %s", r.status, r.body)
	}
	r.decode(t, &preview)
	if len(preview.Errors) != 1 || preview.Errors[0].Location != "body.document.clients[0].pinnedTools[1]" {
		t.Fatalf("preview errors = %+v, want one at body.document.clients[0].pinnedTools[1]", preview.Errors)
	}
	r = b.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": bad}, cookieB)
	if r.status != http.StatusUnprocessableEntity || !slices.Equal(r.locations(t), []string{"body.document.clients[0].pinnedTools[1]"}) {
		t.Fatalf("invalid pinned import = %d %v, want 422 at body.document.clients[0].pinnedTools[1]", r.status, r.locations(t))
	}
	got, _ = exportDoc(t, b, cookieB)
	pinned = clientOfDocument(got, "pinned")
	if pinned.PinnedTools == nil || !slices.Equal(*pinned.PinnedTools, []string{"a", "b"}) {
		t.Fatalf("pinnedTools after rejected import = %v, want [a b]", pinned.PinnedTools)
	}

	// Omitting pinnedTools keeps the stored pins; an empty array clears them.
	omit := configDoc([]ConfigServer{}, []ConfigProfile{}, []ConfigClient{{Name: "pinned", Profile: "Default"}})
	if r := b.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": omit}, cookieB); r.status != http.StatusOK {
		t.Fatalf("omitted import status = %d: %s", r.status, r.body)
	}
	got, _ = exportDoc(t, b, cookieB)
	pinned = clientOfDocument(got, "pinned")
	if pinned.PinnedTools == nil || !slices.Equal(*pinned.PinnedTools, []string{"a", "b"}) {
		t.Fatalf("pinnedTools after omitted import = %v, want [a b]", pinned.PinnedTools)
	}
	clearPins := []string{}
	clear := configDoc([]ConfigServer{}, []ConfigProfile{}, []ConfigClient{
		{Name: "pinned", Profile: "Default", PinnedTools: &clearPins},
	})
	if r := b.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": clear}, cookieB); r.status != http.StatusOK {
		t.Fatalf("clear import status = %d: %s", r.status, r.body)
	}
	got, _ = exportDoc(t, b, cookieB)
	pinned = clientOfDocument(got, "pinned")
	if pinned.PinnedTools == nil || len(*pinned.PinnedTools) != 0 {
		t.Fatalf("pinnedTools after clear import = %v, want explicit []", pinned.PinnedTools)
	}
}
