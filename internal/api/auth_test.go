// Contract: the admin API lets setup run exactly once with the OWASP
// Argon2id parameters, issues a hardened session cookie on login, revokes
// the session on logout, rejects every operation behind the session cookie
// without one, and rejects cross-origin writes.
// Defect: a second setup that replaces the admin, a cookie without
// HttpOnly/SameSite=Strict (or Secure over https), a logout that leaves the
// session valid, an operation registered without the Security requirement,
// or a missing cross-origin guard would give an attacker admin access.
// No stronger existing test covers this: the httpserver tests stop below
// the API, and no other package knows the admin session.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestSetup_RunsOnceWithOWASPParameters(t *testing.T) {
	e := newEnv(t)
	// body holds a valid setup request.
	body := map[string]string{"password": "a-long-enough-password", "publicURL": "https://box.example"}
	if r := e.do(http.MethodPost, "/api/v1/auth/setup", body, ""); r.status != http.StatusNoContent {
		t.Fatalf("setup status = %d, want 204: %s", r.status, r.body)
	}
	if !e.setupDone.Load() {
		t.Fatalf("setup did not mark setup done for the Host check")
	}
	// again holds the second setup attempt with another URL.
	again := map[string]string{"password": "another-long-password", "publicURL": "https://evil.example"}
	if r := e.do(http.MethodPost, "/api/v1/auth/setup", again, ""); r.status != http.StatusConflict {
		t.Fatalf("second setup status = %d, want 409", r.status)
	}
	// admin holds the stored admin row.
	admin, err := e.st.GetAdminUser(e.ctx)
	if err != nil {
		t.Fatalf("GetAdminUser() = %v", err)
	}
	if !strings.HasPrefix(string(admin.PasswordHash), "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("stored hash = %q, want argon2id v=19 m=19456,t=2,p=1 prefix", admin.PasswordHash)
	}
	if strings.Contains(string(admin.PasswordHash), "a-long-enough-password") {
		t.Fatalf("stored hash contains the password")
	}
	// url holds the stored public URL.
	url, err := e.st.GetSetting(e.ctx, "public_url")
	if err != nil || url != "https://box.example" {
		t.Fatalf("public_url = %q, %v; want https://box.example", url, err)
	}
	// short holds a password under the 12 character minimum.
	short := map[string]string{"password": "short", "publicURL": "https://box.example"}
	if r := e.do(http.MethodPost, "/api/v1/auth/setup", short, ""); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("short password status = %d, want 422", r.status)
	}
}

func TestSession_LoginCookieLogoutRevoke(t *testing.T) {
	e := newEnv(t)
	e.admin()
	if r := e.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"password": "wrong-password-here"}, ""); r.status != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", r.status)
	}
	// cases holds the public URL and the expected Secure attribute.
	for _, c := range []struct {
		url    string
		secure bool
	}{{"http://127.0.0.1:8080", false}, {"https://127.0.0.1", true}} {
		if err := e.st.SetSetting(e.ctx, "public_url", c.url); err != nil {
			t.Fatalf("SetSetting() = %v", err)
		}
		// r holds the login response.
		r := e.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"password": testPassword}, "")
		if r.status != http.StatusNoContent {
			t.Fatalf("login status = %d, want 204: %s", r.status, r.body)
		}
		// cookie holds the session cookie.
		var cookie *http.Cookie
		// ck holds one response cookie.
		for _, ck := range (&http.Response{Header: r.header}).Cookies() {
			if ck.Name == "sb_session" {
				cookie = ck
			}
		}
		if cookie == nil {
			t.Fatalf("no sb_session cookie for %s", c.url)
		}
		if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Secure != c.secure || cookie.MaxAge != 604800 {
			t.Fatalf("cookie for %s = HttpOnly %v SameSite %v Secure %v MaxAge %d, want true Strict %v 604800",
				c.url, cookie.HttpOnly, cookie.SameSite, cookie.Secure, cookie.MaxAge, c.secure)
		}
		// The database keeps only the hash of the cookie value.
		if _, err := e.st.GetAdminSession(e.ctx, cookie.Value); err != sql.ErrNoRows {
			t.Fatalf("raw cookie value is a stored session ID: err = %v", err)
		}
		if r := e.do(http.MethodGet, "/api/v1/auth/me", nil, cookie.Value); r.status != http.StatusOK {
			t.Fatalf("me status = %d, want 200", r.status)
		}
		if r := e.do(http.MethodPost, "/api/v1/auth/logout", nil, cookie.Value); r.status != http.StatusNoContent {
			t.Fatalf("logout status = %d, want 204", r.status)
		}
		if r := e.do(http.MethodGet, "/api/v1/auth/me", nil, cookie.Value); r.status != http.StatusUnauthorized {
			t.Fatalf("me after logout status = %d, want 401", r.status)
		}
	}
}

func TestProtectedOperations_RequireSession(t *testing.T) {
	e := newEnv(t)
	e.admin()
	// doc holds the published OpenAPI document.
	doc := e.do(http.MethodGet, "/api/v1/openapi.json", nil, "")
	if doc.status != http.StatusOK {
		t.Fatalf("openapi.json status = %d, want 200 without a session", doc.status)
	}
	// spec holds the paths and their methods.
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	doc.decode(t, &spec)
	// public holds the operations that need no session.
	public := map[string]bool{"POST /auth/setup": true, "POST /auth/login": true}
	// checked counts the protected operations that the loop sent.
	checked := 0
	// path and methods hold one documented path.
	for path, methods := range spec.Paths {
		// method holds one documented HTTP method.
		for method := range methods {
			// key names the operation.
			key := strings.ToUpper(method) + " " + path
			if public[key] {
				continue
			}
			// r holds the response of the request without a cookie.
			r := e.do(strings.ToUpper(method), "/api/v1"+strings.ReplaceAll(strings.ReplaceAll(path, "{id}", "x"), "{name}", "x"), nil, "forged-cookie")
			if r.status != http.StatusUnauthorized {
				t.Fatalf("%s status = %d, want 401", key, r.status)
			}
			checked++
		}
	}
	if checked < 25 {
		t.Fatalf("checked %d protected operations, want at least 25", checked)
	}
}

func TestCrossOriginWriteRejected(t *testing.T) {
	e := newEnv(t)
	e.admin()
	// r holds a login with the right password from a cross-site page.
	r := e.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"password": testPassword}, "", "Sec-Fetch-Site", "cross-site")
	if r.status != http.StatusForbidden {
		t.Fatalf("cross-site login status = %d, want 403", r.status)
	}
	if got := r.header.Get("Set-Cookie"); got != "" {
		t.Fatalf("cross-site login set a cookie: %q", got)
	}
	// n holds the number of stored sessions.
	var n int
	db, err := sql.Open("sqlite", "file:"+e.dbPath()+"?mode=ro")
	if err != nil {
		t.Fatalf("open db = %v", err)
	}
	defer db.Close()
	if err := db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM admin_sessions").Scan(&n); err != nil || n != 0 {
		t.Fatalf("sessions = %d, %v; want 0", n, err)
	}
}
