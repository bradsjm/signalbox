// Contract: server create and update reject invalid specs with Huma
// problem details whose errors[].location names the form field (body.spec.*
// for spec rules), keep the slug unique and immutable, store the validated
// spec with defaults, bump the revision only on a spec change, and expose
// cached capabilities with per-tool enabled flags.
// Defect: a Resolver that maps a PathError to the wrong location breaks the
// form error display, a revision bump on metadata edits restarts running
// containers, and a missing slug check overwrites a server.
// No stronger existing test covers this: the upstream spec tests stop at
// PathError values and the store tests never see the HTTP locations.
package api

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

// mutate returns a copy of the valid remote create body after fn edits it.
func mutate(url string, fn func(body, spec map[string]any)) map[string]any {
	// spec holds the valid remote spec.
	spec := echoSpec(url)
	// body holds the valid create request.
	body := map[string]any{"slug": "ok", "displayName": "Ok", "enabled": true, "profileIds": []any{}, "spec": spec}
	fn(body, spec)
	return body
}

// containerSpec returns a container spec of the given kind.
func containerSpec(kind string) map[string]any {
	return map[string]any{
		"kind": kind, "env": []any{},
		"container": map[string]any{"image": "img:1", "args": []any{}},
	}
}

func TestCreateServer_InvalidSpecLocations(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// cases holds each invalid request with its exact distinct error locations.
	cases := []struct {
		name string
		body map[string]any
		want []string
	}{
		{"slug pattern", mutate("http://x.test", func(b, _ map[string]any) { b["slug"] = "Bad Slug" }), []string{"body.slug"}},
		{"kind unknown", mutate("http://x.test", func(_, s map[string]any) { s["kind"] = "docker" }), []string{"body.spec.kind"}},
		{"source missing", mutate("http://x.test", func(_, s map[string]any) { s["kind"] = "container-stdio"; delete(s, "remote") }), []string{"body.spec.container"}},
		{"source mismatch", mutate("http://x.test", func(_, s map[string]any) { s["kind"] = "package" }), []string{"body.spec.package"}},
		{"env both sources", mutate("http://x.test", func(_, s map[string]any) {
			s["kind"] = "container-stdio"
			delete(s, "remote")
			s["container"] = map[string]any{"image": "i", "args": []any{}}
			s["env"] = []any{map[string]any{"name": "A", "literal": "1", "secretId": "s"}}
		}), []string{"body.spec.env[0]"}},
		{"env name", mutate("http://x.test", func(_, s map[string]any) {
			s["kind"] = "container-stdio"
			delete(s, "remote")
			s["container"] = map[string]any{"image": "i", "args": []any{}}
			s["env"] = []any{map[string]any{"name": "1BAD", "literal": "1"}}
		}), []string{"body.spec.env[0].name"}},
		{"http port", mutate("http://x.test", func(_, s map[string]any) {
			delete(s, "remote")
			for k, v := range containerSpec("container-http") {
				s[k] = v
			}
		}), []string{"body.spec.container.port"}},
		{"memory out of range", mutate("http://x.test", func(_, s map[string]any) {
			delete(s, "remote")
			for k, v := range containerSpec("container-stdio") {
				s[k] = v
			}
			s["runtime"] = map[string]any{"cpus": 1, "memoryMiB": 99999, "network": "none", "mounts": []any{}, "readOnlyRootFs": false, "keepDefaultCapabilities": false}
		}), []string{"body.spec.runtime.memoryMiB"}},
		{"memory wrong type", mutate("http://x.test", func(_, s map[string]any) {
			delete(s, "remote")
			for k, v := range containerSpec("container-stdio") {
				s[k] = v
			}
			s["runtime"] = map[string]any{"cpus": 1, "memoryMiB": "lots", "network": "none", "mounts": []any{}, "readOnlyRootFs": false, "keepDefaultCapabilities": false}
		}), []string{"body.spec.runtime.memoryMiB"}},
		{"docker socket mount", mutate("http://x.test", func(_, s map[string]any) {
			delete(s, "remote")
			for k, v := range containerSpec("container-stdio") {
				s[k] = v
			}
			s["runtime"] = map[string]any{"cpus": 1, "memoryMiB": 512, "network": "none", "mounts": []any{
				map[string]any{"type": "bind", "source": "/var/run/docker.sock", "target": "/s", "readOnly": true}}, "readOnlyRootFs": false, "keepDefaultCapabilities": false}
		}), []string{"body.spec.runtime.mounts"}},
		{"reserved header", mutate("http://x.test", func(_, s map[string]any) {
			s["remote"].(map[string]any)["headers"] = []any{map[string]any{"name": "Authorization", "literal": "x"}}
		}), []string{"body.spec.remote.headers[0].name"}},
		{"bearer without secret", mutate("http://x.test", func(_, s map[string]any) {
			s["remote"].(map[string]any)["auth"] = map[string]any{"type": "bearer"}
		}), []string{"body.spec.remote.auth"}},
	}
	// c holds one invalid request case.
	for _, c := range cases {
		// r holds the create response.
		r := e.do(http.MethodPost, "/api/v1/servers", c.body, cookie)
		if r.status != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d, want 422: %s", c.name, r.status, r.body)
		}
		if got := r.locations(t); !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s: locations = %v, want %v", c.name, got, c.want)
		}
	}
	// list holds the stored servers after all rejected creates.
	var list []json.RawMessage
	e.do(http.MethodGet, "/api/v1/servers", nil, cookie).decode(t, &list)
	if len(list) != 0 {
		t.Fatalf("stored servers = %d after invalid creates, want 0", len(list))
	}
}

func TestServer_CreateUpdateRevisionCapabilities(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// profile holds a custom profile that the new server joins.
	var profile struct {
		ID string `json:"id"`
	}
	r := e.do(http.MethodPost, "/api/v1/profiles", map[string]any{"name": "P", "rules": []any{}}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create profile status = %d: %s", r.status, r.body)
	}
	r.decode(t, &profile)
	// body is the invalid-profile request.
	if r := e.do(http.MethodPost, "/api/v1/servers", mutate("http://x.test", func(b, _ map[string]any) { b["profileIds"] = []string{"nope"} }), cookie); r.status != http.StatusUnprocessableEntity ||
		!reflect.DeepEqual(r.locations(t), []string{"body.profileIds[0]"}) {
		t.Fatalf("unknown profile = %d %s, want 422 at body.profileIds[0]", r.status, r.body)
	}
	id := e.addRemote(cookie, "alpha", profile.ID)
	// srv holds the created server.
	var srv struct {
		Slug          string `json:"slug"`
		Revision      int    `json:"revision"`
		CallTimeoutMs int    `json:"callTimeoutMs"`
		Status        struct {
			State string `json:"state"`
		} `json:"status"`
		Capabilities struct {
			Tools int `json:"tools"`
		} `json:"capabilities"`
		Spec json.RawMessage `json:"spec"`
	}
	e.do(http.MethodGet, "/api/v1/servers/"+id, nil, cookie).decode(t, &srv)
	if srv.Slug != "alpha" || srv.Revision != 1 || srv.CallTimeoutMs != 120000 || srv.Status.State != "Ready" || srv.Capabilities.Tools != 6 {
		t.Fatalf("server = %+v, want alpha revision 1 timeout 120000 Ready with 6 tools", srv)
	}
	// rules holds the rules of the profile after create.
	rules, err := e.st.ListProfileRules(e.ctx, profile.ID)
	if err != nil || len(rules) != 1 || rules[0].Kind != "server" || rules[0].ServerID.String != id {
		t.Fatalf("profile rules = %+v, %v; want one server rule for %s", rules, err, id)
	}
	// dup holds a second create with the same slug.
	dup := e.do(http.MethodPost, "/api/v1/servers", mutate("http://x.test", func(b, _ map[string]any) { b["slug"] = "alpha" }), cookie)
	if dup.status != http.StatusConflict || !reflect.DeepEqual(dup.locations(t), []string{"body.slug"}) {
		t.Fatalf("duplicate slug = %d %s, want 409 at body.slug", dup.status, dup.body)
	}
	// caps holds the cached capabilities.
	var caps struct {
		Tools []struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		} `json:"tools"`
	}
	e.do(http.MethodGet, "/api/v1/servers/"+id+"/capabilities", nil, cookie).decode(t, &caps)
	// names holds the cached tool names in listed order.
	names := []string{}
	for _, tl := range caps.Tools {
		names = append(names, tl.Name)
		if !tl.Enabled {
			t.Fatalf("tool %s starts disabled", tl.Name)
		}
	}
	if want := []string{"add_tool", "ask_name", "echo", "fail", "progress", "slow"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("cached tools = %v, want %v", names, want)
	}
	// update changes the display name only: the revision stays.
	update := func(mut func(spec map[string]any)) resp {
		// spec holds the stored remote spec.
		var cur struct {
			Spec map[string]any `json:"spec"`
		}
		e.do(http.MethodGet, "/api/v1/servers/"+id, nil, cookie).decode(t, &cur)
		mut(cur.Spec)
		return e.do(http.MethodPut, "/api/v1/servers/"+id, map[string]any{
			"displayName": "Renamed", "enabled": true, "spec": cur.Spec,
		}, cookie)
	}
	if r := update(func(map[string]any) {}); r.status != http.StatusOK {
		t.Fatalf("metadata update status = %d: %s", r.status, r.body)
	} else {
		r.decode(t, &srv)
		if srv.Revision != 1 {
			t.Fatalf("revision after metadata update = %d, want 1", srv.Revision)
		}
	}
	if r := update(func(spec map[string]any) {
		spec["remote"].(map[string]any)["headers"] = []any{map[string]any{"name": "X-Team", "literal": "blue"}}
	}); r.status != http.StatusOK {
		t.Fatalf("spec update status = %d: %s", r.status, r.body)
	} else {
		r.decode(t, &srv)
		if srv.Revision != 2 || srv.Slug != "alpha" {
			t.Fatalf("after spec update revision = %d slug = %q, want 2 alpha", srv.Revision, srv.Slug)
		}
	}
	if r := update(func(spec map[string]any) { spec["kind"] = "package" }); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid update status = %d, want 422", r.status)
	}
	// stop and start flip the stored flag.
	var flag struct {
		Enabled bool `json:"enabled"`
	}
	e.do(http.MethodPost, "/api/v1/servers/"+id+"/stop", nil, cookie).decode(t, &flag)
	if flag.Enabled {
		t.Fatalf("enabled after stop = true")
	}
	if r := e.do(http.MethodPost, "/api/v1/servers/"+id+"/restart", nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("restart of a stopped server = %d, want 409", r.status)
	}
	e.do(http.MethodPost, "/api/v1/servers/"+id+"/start", nil, cookie).decode(t, &flag)
	if !flag.Enabled {
		t.Fatalf("enabled after start = false")
	}
	if r := e.do(http.MethodPost, "/api/v1/servers/"+id+"/restart", nil, cookie); r.status != http.StatusOK {
		t.Fatalf("restart of an enabled server = %d, want 200: %s", r.status, r.body)
	}
	if r := e.do(http.MethodDelete, "/api/v1/servers/"+id, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", r.status)
	}
	if r := e.do(http.MethodGet, "/api/v1/servers/"+id, nil, cookie); r.status != http.StatusNotFound {
		t.Fatalf("get after delete = %d, want 404", r.status)
	}
}
