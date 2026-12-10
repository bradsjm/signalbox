// Contract: no admin API response and no activity event ever contains a
// secret value, and a secret that a server spec or a registry credential
// references cannot be deleted; the list names both kinds of users.
// Defect: a response type that echoes the value, an activity summary that
// copies it, or a delete that ignores references would leak credentials or
// break running servers; a list without the registry users offers a delete
// that the API refuses.
// No stronger existing test covers this: the vault tests stop at the store
// and never see HTTP bodies or activity rows.
package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
)

func TestSecrets_NeverReturnValues_DeleteWhileReferenced(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// first and second hold the secret values before and after the update.
	const first, second = "sk-live-FIRST-9f3a", "sk-live-SECOND-77c1"
	// sec holds the created secret metadata.
	var sec struct {
		ID     string   `json:"id"`
		UsedBy []string `json:"usedBy"`
	}
	r := e.do(http.MethodPost, "/api/v1/secrets", map[string]string{"name": "api key", "value": first}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create secret status = %d: %s", r.status, r.body)
	}
	r.decode(t, &sec)
	if r := e.do(http.MethodPost, "/api/v1/secrets", map[string]string{"name": "api key", "value": "x"}, cookie); r.status != http.StatusConflict {
		t.Fatalf("duplicate name status = %d, want 409", r.status)
	}
	// spec holds a remote spec whose header and bearer auth use the secret.
	spec := echoSpec("http://127.0.0.1:1/mcp")
	remote := spec["remote"].(map[string]any)
	remote["headers"] = []any{map[string]any{"name": "X-Api-Key", "secretId": sec.ID}}
	remote["auth"] = map[string]any{"type": "bearer", "secretId": sec.ID}
	// created holds the server that references the secret.
	r = e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "uses-secret", "displayName": "Uses", "enabled": false, "profileIds": []string{}, "spec": spec,
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create server status = %d: %s", r.status, r.body)
	}
	// srv holds the created server ID.
	var srv struct {
		ID string `json:"id"`
	}
	r.decode(t, &srv)
	if r := e.do(http.MethodDelete, "/api/v1/secrets/"+sec.ID, nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("delete referenced secret status = %d, want 409", r.status)
	}
	if r := e.do(http.MethodPut, "/api/v1/secrets/"+sec.ID+"/value", map[string]string{"value": second}, cookie); r.status != http.StatusOK {
		t.Fatalf("update value status = %d: %s", r.status, r.body)
	}
	if r := e.do(http.MethodPatch, "/api/v1/secrets/"+sec.ID, map[string]string{"name": "renamed key"}, cookie); r.status != http.StatusOK {
		t.Fatalf("rename status = %d: %s", r.status, r.body)
	}
	// list holds the secret list.
	var list []struct {
		Name   string   `json:"name"`
		UsedBy []string `json:"usedBy"`
	}
	e.do(http.MethodGet, "/api/v1/secrets", nil, cookie).decode(t, &list)
	if len(list) != 1 || list[0].Name != "renamed key" || len(list[0].UsedBy) != 1 || list[0].UsedBy[0] != "uses-secret" {
		t.Fatalf("secret list = %+v, want one renamed key used by uses-secret", list)
	}
	e.do(http.MethodGet, "/api/v1/servers/"+srv.ID, nil, cookie)
	e.do(http.MethodGet, "/api/v1/servers", nil, cookie)
	// The server goes away, so the secret is free to delete.
	if r := e.do(http.MethodDelete, "/api/v1/servers/"+srv.ID, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete server status = %d", r.status)
	}
	// cred holds a registry credential that uses the secret as its password.
	var cred struct {
		ID string `json:"id"`
	}
	e.do(http.MethodPost, "/api/v1/registries", map[string]string{"registry": "ghcr.io", "username": "u", "secretId": sec.ID}, cookie).decode(t, &cred)
	// regList holds the secret list with the registry users.
	var regList []struct {
		UsedBy           []string `json:"usedBy"`
		UsedByRegistries []string `json:"usedByRegistries"`
	}
	e.do(http.MethodGet, "/api/v1/secrets", nil, cookie).decode(t, &regList)
	if len(regList) != 1 || len(regList[0].UsedBy) != 0 || len(regList[0].UsedByRegistries) != 1 || regList[0].UsedByRegistries[0] != "ghcr.io" {
		t.Fatalf("secret list = %+v, want no server and the registry ghcr.io", regList)
	}
	if r := e.do(http.MethodDelete, "/api/v1/secrets/"+sec.ID, nil, cookie); r.status != http.StatusConflict {
		t.Fatalf("delete secret of a registry credential status = %d, want 409", r.status)
	}
	if r := e.do(http.MethodDelete, "/api/v1/registries/"+cred.ID, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete registry credential status = %d", r.status)
	}
	if r := e.do(http.MethodDelete, "/api/v1/secrets/"+sec.ID, nil, cookie); r.status != http.StatusNoContent {
		t.Fatalf("delete free secret status = %d, want 204", r.status)
	}
	e.noneOf(first, second)
	// db reads the activity rows directly.
	db, err := sql.Open("sqlite", "file:"+e.dbPath()+"?mode=ro")
	if err != nil {
		t.Fatalf("open db = %v", err)
	}
	defer db.Close()
	rows, err := db.QueryContext(context.Background(), "SELECT type, subject_id, summary FROM activity_events")
	if err != nil {
		t.Fatalf("query activity = %v", err)
	}
	defer rows.Close()
	// types holds the event type of each subject ID.
	types := map[string]bool{}
	for rows.Next() {
		var typ, subject, summary string
		if err := rows.Scan(&typ, &subject, &summary); err != nil {
			t.Fatalf("scan = %v", err)
		}
		if strings.Contains(summary, first) || strings.Contains(summary, second) {
			t.Fatalf("activity summary %q holds a secret value", summary)
		}
		types[typ+":"+subject] = true
	}
	// want holds the events that the mutations must have written.
	for _, want := range []string{"secret.created:" + sec.ID, "server.created:" + srv.ID, "secret.deleted:" + sec.ID, "server.deleted:" + srv.ID} {
		if !types[want] {
			t.Fatalf("missing activity event %s in %v", want, types)
		}
	}
}
