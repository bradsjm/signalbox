// Contract: a PATCH /api/v1/settings that changes the public URL or the extra
// allowed hosts fails with 422 at the changed field when the Host check would
// then refuse the host of that request, and succeeds when the host stays
// allowed.
// Defect: saving a new public URL from a host that only the old public URL
// allowed locked the admin out of the UI with 403 on every request, with no
// way back short of an environment change and a restart.
// No stronger test covers this: the other settings tests send requests to the
// test server address, which the configured public URL always allows.
package api

import (
	"net/http"
	"reflect"
	"testing"
)

func TestSettings_RefuseChangeThatBlocksCurrentHost(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// lanHost is a host that only stored settings allow.
	const lanHost = "192.168.1.10:8080"
	// patch sends one settings change from the LAN host.
	patch := func(body map[string]any) resp {
		t.Helper()
		return e.do(http.MethodPatch, "/api/v1/settings", body, cookie, "Host", lanHost)
	}
	// The default address allows this change; the LAN host is unknown before it.
	if r := e.do(http.MethodPatch, "/api/v1/settings", map[string]any{"publicURL": "http://192.168.1.10:8080"}, cookie); r.status != http.StatusOK {
		t.Fatalf("store LAN public URL = %d %s", r.status, r.body)
	}
	// domain is the new public URL that does not cover the LAN host.
	domain := "https://mcp.example.com"
	if r := patch(map[string]any{"publicURL": domain, "extraAllowedHosts": []string{}}); r.status != http.StatusUnprocessableEntity ||
		!reflect.DeepEqual(r.locations(t), []string{"body.publicURL"}) {
		t.Fatalf("switch to domain from the LAN host = %d %s, want 422 at body.publicURL", r.status, r.body)
	}
	if r := patch(map[string]any{"publicURL": domain, "extraAllowedHosts": []string{"192.168.1.10"}}); r.status != http.StatusOK {
		t.Fatalf("switch to domain with the LAN host in extra hosts = %d %s, want 200", r.status, r.body)
	}
	// The LAN host is now allowed only through the extra hosts, so removing
	// it with the public URL unchanged fails at the extra hosts field.
	if r := patch(map[string]any{"publicURL": domain, "extraAllowedHosts": []string{}}); r.status != http.StatusUnprocessableEntity ||
		!reflect.DeepEqual(r.locations(t), []string{"body.extraAllowedHosts"}) {
		t.Fatalf("remove the LAN host from extra hosts = %d %s, want 422 at body.extraAllowedHosts", r.status, r.body)
	}
	// The refused change kept the LAN host working.
	if r := e.do(http.MethodGet, "/api/v1/settings", nil, cookie, "Host", lanHost); r.status != http.StatusOK {
		t.Fatalf("GET settings from the LAN host = %d, want 200", r.status)
	}
}
