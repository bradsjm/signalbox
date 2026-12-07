// Contract: BootstrapAdmin refuses a password the login form cannot send; a
// store failure during session lookup is 500, not 401; callTimeoutMs above
// 600000 is rejected; updating an unknown client is 404 whatever the profile
// is; deleting a server or client removes it from the live snapshot; the
// server test stream sends keep-alive comments while the probe is slow.
// Defect: an unusable admin account, a failing store shown as a logout, a
// Duration overflow, a misleading 422 for a missing client, ghost servers and
// clients in /live, and a silent SSE stream that a proxy cuts.
// No stronger existing test covers this: the other API tests use valid
// inputs, a healthy store, and fast probes.
package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"signalbox/internal/telemetry"
)

func TestBootstrapAdmin_RejectsPasswordAboveLoginMaximum(t *testing.T) {
	e := newEnv(t)
	// long holds 257 characters, one more than the login maximum.
	long := make([]byte, 257)
	for i := range long {
		long[i] = 'a'
	}
	if created, err := BootstrapAdmin(e.ctx, e.st, string(long)); err == nil || created {
		t.Fatalf("BootstrapAdmin(257 chars) = %v, %v; want an error", created, err)
	}
	if has, _ := e.st.HasAdmin(e.ctx); has {
		t.Fatalf("an admin exists after a rejected bootstrap")
	}
}

func TestRequireSession_StoreFailureIs500(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	if r := e.do(http.MethodGet, "/api/v1/servers", nil, cookie); r.status != http.StatusOK {
		t.Fatalf("GET /servers before close = %d, want 200", r.status)
	}
	_ = e.st.Close()
	if r := e.do(http.MethodGet, "/api/v1/servers", nil, cookie); r.status != http.StatusInternalServerError {
		t.Fatalf("GET /servers with a closed store = %d, want 500", r.status)
	}
	if r := e.do(http.MethodGet, "/api/v1/servers", nil, "unknown-cookie"); r.status != http.StatusInternalServerError {
		t.Fatalf("GET /servers with a closed store and unknown cookie = %d, want 500", r.status)
	}
}

func TestServerCallTimeout_AboveMaximumIs422(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// body holds a create request with a call timeout of 600001 ms.
	body := map[string]any{
		"slug": "big", "displayName": "Big", "enabled": false, "profileIds": []string{},
		"callTimeoutMs": 600001, "spec": echoSpec("http://127.0.0.1:1/mcp"),
	}
	if r := e.do(http.MethodPost, "/api/v1/servers", body, cookie); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("create with callTimeoutMs 600001 = %d, want 422", r.status)
	}
	body["callTimeoutMs"] = 600000
	if r := e.do(http.MethodPost, "/api/v1/servers", body, cookie); r.status != http.StatusCreated {
		t.Fatalf("create with callTimeoutMs 600000 = %d, want 201", r.status)
	}
}

func TestUpdateClient_UnknownClientIs404BeforeProfileCheck(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	r := e.do(http.MethodPut, "/api/v1/clients/no-such-client", map[string]string{"name": "x", "profileId": "no-such-profile"}, cookie)
	if r.status != http.StatusNotFound {
		t.Fatalf("update unknown client with unknown profile = %d, want 404: %s", r.status, r.body)
	}
}

func TestDelete_ServerAndClientLeaveLiveSnapshot(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	serverID := e.addRemote(cookie, "gone")
	clientID, _ := newClient(t, e, cookie, "ghost", "default")
	e.tel.Record(telemetry.Call{ClientID: clientID, ServerID: serverID, Kind: "tool", Name: "echo", Outcome: "ok"})
	// snap holds the live state with the call recorded.
	snap := e.tel.Snapshot()
	if len(snap.Edges) != 1 || len(snap.ToolEdges) != 1 {
		t.Fatalf("before delete: edges %d, tool edges %d; want 1, 1", len(snap.Edges), len(snap.ToolEdges))
	}
	if r := e.do(http.MethodDelete, "/api/v1/clients/"+clientID, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete client = %d: %s", r.status, r.body)
	}
	snap = e.tel.Snapshot()
	// c holds one live client.
	for _, c := range snap.Clients {
		if c.ID == clientID {
			t.Fatalf("deleted client %s still in the snapshot", clientID)
		}
	}
	if len(snap.Edges) != 0 || len(snap.ToolEdges) != 0 {
		t.Fatalf("after client delete: edges %+v, tool edges %+v; want none", snap.Edges, snap.ToolEdges)
	}

	// The server delete drops the server state and the edges of another client.
	otherID, _ := newClient(t, e, cookie, "other", "default")
	e.tel.Record(telemetry.Call{ClientID: otherID, ServerID: serverID, Kind: "tool", Name: "echo", Outcome: "ok"})
	e.tel.ServerState(serverID, "Ready", true)
	if r := e.do(http.MethodDelete, "/api/v1/servers/"+serverID, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete server = %d: %s", r.status, r.body)
	}
	snap = e.tel.Snapshot()
	// s holds one live server.
	for _, s := range snap.Servers {
		if s.ID == serverID {
			t.Fatalf("deleted server %s still in the snapshot", serverID)
		}
	}
	if len(snap.Edges) != 0 || len(snap.ToolEdges) != 0 {
		t.Fatalf("after server delete: edges %+v, tool edges %+v; want none", snap.Edges, snap.ToolEdges)
	}
}

func TestServerTest_SendsKeepAliveWhileProbeIsSlow(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// release unblocks the upstream handler; arrived reports the first request.
	release, arrived := make(chan struct{}), make(chan struct{}, 1)
	// slow holds an upstream that never answers until released.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })

	conn := e.openSSE(http.MethodPost, "/api/v1/servers/test", testBody(slow.URL), cookie)
	if ev := conn.mustNext(); ev.name != "step" {
		t.Fatalf("first event = %+v, want the connect step", ev)
	}
	<-arrived
	select {
	case e.keepAlive <- time.Now():
	case <-time.After(sseDeadline):
		t.Fatalf("no keep-alive receiver while the probe runs")
	}
	if ev := conn.mustNext(); ev.comment == "" || ev.name != "" {
		t.Fatalf("event during the probe = %+v, want a keep-alive comment", ev)
	}
}
