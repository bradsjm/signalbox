// Contract: GET /config/export returns the servers (spec with secret names,
// tool settings, presets), profiles, clients, registry credentials, secret
// names, and four settings, and never a secret value or a client token.
// POST /config/import merges a document: it matches servers by slug and
// profiles and clients by name, keeps gateway items that the document does
// not name, keeps existing secret values, creates clients without a token,
// ends the sessions of clients whose profile changes, and applies created
// servers. It rejects a document with a missing secret value or an invalid
// spec with 422 at the field path and changes nothing, and it never changes
// publicURL, extraAllowedHosts, or clientAuthMode.
// Defect: an export that leaks a secret value or token, an import that
// replaces the configuration instead of merging it, overwrites a secret
// value, half-applies a rejected document, leaves a moved client on its old
// tool set, or changes the host or auth settings of the installation.
// No stronger test covers this: the store test covers the transaction only,
// not the matching, validation, and after-commit effects of the API.
package api

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"signalbox/internal/upstream"
)

// configDoc returns a minimal valid document with the given servers,
// profiles, and clients.
func configDoc(servers []ConfigServer, profiles []ConfigProfile, clients []ConfigClient) ConfigDocument {
	return ConfigDocument{
		Version: 1, ExportedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Settings: ConfigSettings{ToolSeparator: "__", DefaultCallTimeoutMs: 120000},
		Secrets:  []string{}, Registries: []ConfigRegistry{}, Servers: servers, Profiles: profiles, Clients: clients,
	}
}

// remoteConfigServer returns a document server for a remote URL whose header
// uses the named secret.
func remoteConfigServer(slug, url, secretName string) ConfigServer {
	return ConfigServer{
		Slug: slug, DisplayName: slug, Enabled: true, Tools: []ConfigTool{}, Presets: []ToolPresetBody{},
		Spec: ConfigServerSpec{Kind: "remote", Env: []ConfigEnvVar{}, Remote: &ConfigRemoteSource{
			URL: url, Transport: "streamable-http", Auth: ConfigRemoteAuth{Type: "none"},
			Headers: []ConfigHeaderVar{{Name: "X-Api-Key", SecretName: secretName}},
		}},
	}
}

// exportDoc exports the configuration of e and returns it without its export
// time, together with the raw response body.
func exportDoc(t *testing.T, e *env, cookie string) (ConfigDocument, string) {
	t.Helper()
	// r holds the export response.
	r := e.do(http.MethodGet, "/api/v1/config/export", nil, cookie)
	if r.status != http.StatusOK || !strings.HasPrefix(r.header.Get("Content-Disposition"), `attachment; filename="signalbox-config-`) {
		t.Fatalf("export status = %d, disposition %q: %s", r.status, r.header.Get("Content-Disposition"), r.body)
	}
	// doc holds the decoded document.
	var doc ConfigDocument
	r.decode(t, &doc)
	doc.ExportedAt = time.Time{}
	return doc, string(r.body)
}

// namesOf returns the name field of each listed object of a JSON array response.
func namesOf(t *testing.T, r resp, field string) []string {
	t.Helper()
	// items holds the decoded objects.
	var items []map[string]any
	r.decode(t, &items)
	// out holds the names in response order.
	out := []string{}
	// it holds one object.
	for _, it := range items {
		out = append(out, it[field].(string))
	}
	return out
}

func TestConfig_ExportImportRoundTripWithoutSecrets(t *testing.T) {
	a := newEnv(t)
	cookieA := a.login()
	// marker is the secret value that no export may contain.
	const marker = "SECRET-VALUE-MARKER-7731"
	var sec struct {
		ID string `json:"id"`
	}
	a.do(http.MethodPost, "/api/v1/secrets", map[string]string{"name": "api token", "value": marker}, cookieA).decode(t, &sec)
	if r := a.do(http.MethodPost, "/api/v1/registries", map[string]string{"registry": "ghcr.io", "username": "octo", "secretId": sec.ID}, cookieA); r.status != http.StatusCreated {
		t.Fatalf("create registry status = %d: %s", r.status, r.body)
	}
	// serverID is the remote echo server of env a.
	serverID := a.addRemote(cookieA, "aaa")
	// server holds the stored server for its spec.
	var server struct {
		Spec map[string]any `json:"spec"`
	}
	a.do(http.MethodGet, "/api/v1/servers/"+serverID, nil, cookieA).decode(t, &server)
	server.Spec["remote"].(map[string]any)["headers"] = []any{map[string]any{"name": "X-Api-Key", "secretId": sec.ID}}
	if r := a.do(http.MethodPut, "/api/v1/servers/"+serverID, map[string]any{"displayName": "Echo", "enabled": true, "spec": server.Spec}, cookieA); r.status != http.StatusOK {
		t.Fatalf("update server status = %d: %s", r.status, r.body)
	}
	if r := a.do(http.MethodPut, "/api/v1/servers/"+serverID+"/tools/echo/settings", map[string]any{"enabled": true, "alias": "say", "description": "Extra.", "descriptionMode": "append"}, cookieA); r.status != http.StatusNoContent {
		t.Fatalf("tool settings status = %d: %s", r.status, r.body)
	}
	if r := a.do(http.MethodPost, "/api/v1/servers/"+serverID+"/presets", map[string]any{"toolName": "slow", "name": "quick", "description": "", "arguments": map[string]any{"ms": 1}}, cookieA); r.status != http.StatusCreated {
		t.Fatalf("create preset status = %d: %s", r.status, r.body)
	}
	var team struct {
		ID string `json:"id"`
	}
	a.do(http.MethodPost, "/api/v1/profiles", map[string]any{"name": "Team", "signalboxTools": "read", "rules": []any{map[string]any{"kind": "tool", "serverId": serverID, "toolName": "echo"}}}, cookieA).decode(t, &team)
	_, token := newClient(t, a, cookieA, "laptop", team.ID)
	if r := a.do(http.MethodPatch, "/api/v1/settings", map[string]any{"toolSeparator": "-", "payloadCapture": true, "defaultCallTimeoutMs": 30000, "metricsEnabled": true}, cookieA); r.status != http.StatusOK {
		t.Fatalf("patch settings status = %d: %s", r.status, r.body)
	}

	// doc holds the export of env a.
	doc, body := exportDoc(t, a, cookieA)
	// needle holds one value that the export must not contain: the secret
	// value, the client token and its prefix, and the secret ID.
	for _, needle := range []string{marker, token, token[:8], sec.ID} {
		if strings.Contains(body, needle) {
			t.Fatalf("export contains %q: %s", needle, body)
		}
	}
	if len(doc.Servers) != 1 || doc.Servers[0].Spec.Remote.Headers[0].SecretName != "api token" || len(doc.Clients) != 2 ||
		!reflect.DeepEqual(doc.Secrets, []string{"api token"}) ||
		!reflect.DeepEqual(doc.Registries, []ConfigRegistry{{Registry: "ghcr.io", Username: "octo", SecretName: "api token"}}) ||
		!reflect.DeepEqual(doc.Servers[0].Tools, []ConfigTool{{Name: "echo", Enabled: true, Alias: "say", Description: "Extra.", DescriptionMode: "append"}}) ||
		len(doc.Servers[0].Presets) != 1 || doc.Servers[0].Presets[0].Name != "quick" || string(doc.Servers[0].Presets[0].Arguments["ms"]) != "1" ||
		doc.Settings != (ConfigSettings{ToolSeparator: "-", PayloadCapture: true, DefaultCallTimeoutMs: 30000, MetricsEnabled: true}) {
		t.Fatalf("export = %+v, want every configured item", doc)
	}
	// p holds one exported profile; Team has its level and its tool rule by slug.
	for _, p := range doc.Profiles {
		if p.Name == "Team" && (p.SignalboxTools != "read" || !reflect.DeepEqual(p.Rules, []ConfigRule{{Kind: "tool", Server: "aaa", Tool: "echo"}})) {
			t.Fatalf("exported Team profile = %+v", p)
		}
	}

	b := newEnv(t)
	cookieB := b.login()
	// preview holds the import preview in env b.
	var preview ConfigImportPreview
	if r := b.do(http.MethodPost, "/api/v1/config/import/preview", map[string]any{"document": doc}, cookieB); r.status != http.StatusOK {
		t.Fatalf("preview status = %d: %s", r.status, r.body)
	} else {
		r.decode(t, &preview)
	}
	if !reflect.DeepEqual(preview.MissingSecrets, []string{"api token"}) || len(preview.Errors) != 0 ||
		!reflect.DeepEqual(preview.Servers, []ConfigImportItem{{Name: "aaa", Action: "create"}}) {
		t.Fatalf("preview = %+v, want aaa create and the missing secret", preview)
	}
	if r := b.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": doc, "secretValues": map[string]string{"api token": marker}}, cookieB); r.status != http.StatusOK {
		t.Fatalf("import status = %d: %s", r.status, r.body)
	}
	// imported holds the server ID of aaa in env b.
	imported, err := b.st.GetServerBySlug(b.ctx, "aaa")
	if err != nil {
		t.Fatalf("GetServerBySlug(aaa) = %v", err)
	}
	b.waitCaps(imported.ID)
	if got, _ := exportDoc(t, b, cookieB); !reflect.DeepEqual(got, doc) {
		t.Fatalf("export after import differs:\n got %+v\nwant %+v", got, doc)
	}
	// clients holds the clients of env b, which have no token.
	var clients []struct {
		Name        string `json:"name"`
		TokenPrefix string `json:"tokenPrefix"`
	}
	b.do(http.MethodGet, "/api/v1/clients", nil, cookieB).decode(t, &clients)
	// c holds one client.
	for _, c := range clients {
		if c.TokenPrefix != "" {
			t.Fatalf("imported client %s has token prefix %q", c.Name, c.TokenPrefix)
		}
	}
	// events holds the import events.
	var events struct {
		Items []struct {
			Type string `json:"type"`
		} `json:"items"`
	}
	b.do(http.MethodGet, "/api/v1/activity?type=config.imported", nil, cookieB).decode(t, &events)
	if len(events.Items) != 1 {
		t.Fatalf("config.imported events = %d, want 1", len(events.Items))
	}
	b.noneOf(marker, token)
}

// TestConfig_Exposure verifies an exposure-only move, which a simultaneous profile
// change would mask. Import must also preserve Deferred in older documents.
func TestConfig_Exposure(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	_, token := newClient(t, e, cookie, "desk", "default")
	session, err := e.dial(token, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	doc := configDoc([]ConfigServer{}, []ConfigProfile{}, []ConfigClient{
		{Name: "desk", Profile: "Default", Exposure: "deferred"},
		{Name: "new", Profile: "Default", Exposure: "deferred"},
	})
	for pass := range 2 {
		r := e.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": doc}, cookie)
		if r.status != http.StatusOK {
			t.Fatalf("import %d: %d %s", pass, r.status, r.body)
		}
		if pass == 0 {
			if _, err := session.ListTools(e.ctx, nil); err == nil {
				t.Fatal("old session survived exposure change")
			}
		}
		got, _ := exportDoc(t, e, cookie)
		if len(got.Clients) != 3 || got.Clients[1].Name != "desk" || got.Clients[2].Name != "new" ||
			got.Clients[1].Exposure != "deferred" || got.Clients[2].Exposure != "deferred" ||
			got.Clients[1].Description != doc.Clients[0].Description {
			t.Fatalf("import %d: %+v", pass, got.Clients)
		}
		doc.Clients[0].Exposure = ""
		doc.Clients[0].Description = "renamed"
	}
}

func TestConfig_ImportMergesAndKeepsGatewayItems(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	if r := e.do(http.MethodPost, "/api/v1/secrets", map[string]string{"name": "api token", "value": "kept-value"}, cookie); r.status != http.StatusCreated {
		t.Fatalf("create secret status = %d", r.status)
	}
	e.addRemote(cookie, "keep")
	if r := e.do(http.MethodPost, "/api/v1/profiles", map[string]any{"name": "Extra", "rules": []any{}}, cookie); r.status != http.StatusCreated {
		t.Fatalf("create profile status = %d", r.status)
	}
	var team struct {
		ID string `json:"id"`
	}
	e.do(http.MethodPost, "/api/v1/profiles", map[string]any{"name": "Team", "rules": []any{map[string]any{"kind": "all"}}}, cookie).decode(t, &team)
	newClient(t, e, cookie, "Extra client", "default")
	newClient(t, e, cookie, "desk", "default")
	// laptopToken authenticates a client on the profile whose rules the import changes.
	_, laptopToken := newClient(t, e, cookie, "laptop", team.ID)
	// session is an open session of the laptop client.
	session, err := e.dial(laptopToken, true)
	if err != nil {
		t.Fatalf("dial laptop = %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if got := toolNames(t, session); len(got) == 0 {
		t.Fatalf("laptop on Team sees no tools")
	}

	// doc changes the rules of Team, moves desk to Team, and adds a server.
	doc := configDoc(
		[]ConfigServer{remoteConfigServer("aaa", "http://127.0.0.1:1/mcp", "api token")},
		[]ConfigProfile{{Name: "Team", SignalboxTools: "off", Rules: []ConfigRule{{Kind: "server", Server: "aaa"}}}},
		[]ConfigClient{{Name: "desk", Profile: "Team"}, {Name: "laptop", Profile: "Team"}},
	)
	// r holds the import response.
	r := e.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": doc, "secretValues": map[string]string{"api token": "ignored"}}, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("import status = %d: %s", r.status, r.body)
	}
	// applied holds the applied actions.
	var applied ConfigImportPreview
	r.decode(t, &applied)
	if !reflect.DeepEqual(applied.Clients, []ConfigImportItem{{Name: "desk", Action: "update"}, {Name: "laptop", Action: "unchanged"}}) ||
		!reflect.DeepEqual(applied.Profiles, []ConfigImportItem{{Name: "Team", Action: "update"}}) ||
		!reflect.DeepEqual(applied.Secrets, []ConfigImportItem{{Name: "api token", Action: "unchanged"}}) {
		t.Fatalf("applied = %+v, want desk update, laptop unchanged, Team update, api token unchanged", applied)
	}
	// metas holds the secrets; the existing value stays.
	metas, _ := e.st.ListSecrets(e.ctx)
	if len(metas) != 1 {
		t.Fatalf("secrets = %+v, want the one existing secret", metas)
	}
	if v, err := e.st.RevealSecret(e.ctx, metas[0].ID); err != nil || v != "kept-value" {
		t.Fatalf("existing secret value = %q, %v; want kept-value", v, err)
	}
	if got := namesOf(t, e.do(http.MethodGet, "/api/v1/servers", nil, cookie), "slug"); !reflect.DeepEqual(got, []string{"aaa", "keep"}) {
		t.Fatalf("servers = %v, want aaa and keep", got)
	}
	if got := namesOf(t, e.do(http.MethodGet, "/api/v1/profiles", nil, cookie), "name"); !reflect.DeepEqual(got, []string{"Default", "Extra", "Team"}) {
		t.Fatalf("profiles = %v, want Default, Extra, Team", got)
	}
	if got := namesOf(t, e.do(http.MethodGet, "/api/v1/clients", nil, cookie), "name"); !reflect.DeepEqual(got, []string{"Anonymous", "Extra client", "desk", "laptop"}) {
		t.Fatalf("clients = %v, want Anonymous, Extra client, desk, laptop", got)
	}
	// The session of a client on the changed profile ended, so it reconnects with the new tool set.
	if _, err := session.ListTools(e.ctx, nil); err == nil {
		t.Fatalf("session of a client on the changed profile still works")
	}
	// A second preview of the same document reports no change.
	var again ConfigImportPreview
	e.do(http.MethodPost, "/api/v1/config/import/preview", map[string]any{"document": doc}, cookie).decode(t, &again)
	// it holds one item of every kind.
	for _, it := range joinItems(again.Servers, again.Profiles, again.Clients, again.Secrets) {
		if it.Action != "unchanged" {
			t.Fatalf("second preview item %+v, want unchanged", it)
		}
	}
}

// joinItems joins item lists.
func joinItems(lists ...[]ConfigImportItem) []ConfigImportItem {
	// out holds the joined items.
	var out []ConfigImportItem
	// l holds one list.
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func TestConfig_ImportRejectsInvalidDocumentsAndKeepsInstallSettings(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// install holds the settings that belong to this installation.
	install := map[string]any{"publicURL": "http://127.0.0.1:9999", "extraAllowedHosts": []string{"gw.example"}, "clientAuthMode": "none"}
	if r := e.do(http.MethodPatch, "/api/v1/settings", install, cookie); r.status != http.StatusOK {
		t.Fatalf("patch settings status = %d: %s", r.status, r.body)
	}

	// A missing secret without a value is rejected at its secretValues key.
	doc := configDoc([]ConfigServer{remoteConfigServer("aaa", "http://127.0.0.1:1/mcp", "new token")}, []ConfigProfile{}, []ConfigClient{})
	r := e.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": doc}, cookie)
	if r.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(r.locations(t), []string{"body.secretValues.new token"}) {
		t.Fatalf("missing secret value = %d %v, want 422 at body.secretValues.new token", r.status, r.body)
	}

	// An env entry without a value is an invalid spec at its field path.
	bad := ConfigServer{Slug: "pkg", DisplayName: "pkg", Tools: []ConfigTool{}, Presets: []ToolPresetBody{}, Spec: ConfigServerSpec{
		Kind: "package", Package: &upstream.PackageSource{Ecosystem: "npm", Name: "pkg", Args: []string{}}, Env: []ConfigEnvVar{{Name: "TOKEN"}},
	}}
	doc = configDoc([]ConfigServer{bad}, []ConfigProfile{}, []ConfigClient{})
	r = e.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": doc}, cookie)
	if r.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(r.locations(t), []string{"body.document.servers[0].spec.env[0]"}) {
		t.Fatalf("invalid spec = %d %s, want 422 at body.document.servers[0].spec.env[0]", r.status, r.body)
	}
	// The preview reports the same error in its body.
	var preview ConfigImportPreview
	if r := e.do(http.MethodPost, "/api/v1/config/import/preview", map[string]any{"document": doc}, cookie); r.status != http.StatusOK {
		t.Fatalf("preview status = %d", r.status)
	} else {
		r.decode(t, &preview)
	}
	if len(preview.Errors) != 1 || preview.Errors[0].Location != "body.document.servers[0].spec.env[0]" {
		t.Fatalf("preview errors = %+v", preview.Errors)
	}

	// A document cannot carry the installation settings.
	raw := map[string]any{"version": 1, "exportedAt": "2026-01-01T00:00:00Z", "secrets": []any{}, "registries": []any{}, "servers": []any{}, "profiles": []any{}, "clients": []any{},
		"settings": map[string]any{"toolSeparator": "__", "payloadCapture": false, "defaultCallTimeoutMs": 120000, "metricsEnabled": false, "publicURL": "http://evil.example", "clientAuthMode": "token"}}
	if r := e.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": raw}, cookie); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("document with install settings = %d, want 422", r.status)
	}

	// A valid import changes the four document settings only.
	doc = configDoc([]ConfigServer{}, []ConfigProfile{}, []ConfigClient{})
	doc.Settings.ToolSeparator = "-"
	if r := e.do(http.MethodPost, "/api/v1/config/import", map[string]any{"document": doc}, cookie); r.status != http.StatusOK {
		t.Fatalf("valid import status = %d: %s", r.status, r.body)
	}
	// got holds the settings after all imports.
	var got Settings
	e.do(http.MethodGet, "/api/v1/settings", nil, cookie).decode(t, &got)
	if got.PublicURL != "http://127.0.0.1:9999" || !reflect.DeepEqual(got.ExtraAllowedHosts, []string{"gw.example"}) || got.ClientAuthMode != "none" || got.ToolSeparator != "-" {
		t.Fatalf("settings = %+v, want install settings kept and separator -", got)
	}
	if servers, _ := e.st.ListServers(e.ctx); len(servers) != 0 {
		t.Fatalf("rejected imports stored servers: %+v", servers)
	}
}
