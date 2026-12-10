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
	// short holds a password one character under the 8 character minimum.
	short := map[string]string{"password": "1234567", "publicURL": "https://box.example"}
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

// TestSetupStatus_FollowsAdminExistence checks that the public setup status
// is true before the admin exists and false after, so the web app routes a
// first run to /setup and a later visit to /login. A status that stays true
// would send an installed gateway to the setup page.
func TestSetupStatus_FollowsAdminExistence(t *testing.T) {
	e := newEnv(t)
	// status holds the decoded setup status.
	var status struct {
		Required bool `json:"required"`
	}
	if r := e.do(http.MethodGet, "/api/v1/auth/setup", nil, ""); r.status != http.StatusOK {
		t.Fatalf("status before setup = %d, want 200 without a session", r.status)
	} else {
		r.decode(t, &status)
	}
	if !status.Required {
		t.Fatalf("required before setup = false, want true")
	}
	e.admin()
	e.do(http.MethodGet, "/api/v1/auth/setup", nil, "").decode(t, &status)
	if status.Required {
		t.Fatalf("required after setup = true, want false")
	}
}

// TestPassword_ChangeRevokesOtherSessions checks that a password change
// needs the current password (403 on location body.currentPassword), keeps
// the calling session, revokes every other session, switches login to the
// new password, and records the activity event. A change that keeps old
// sessions alive would leave a stolen session valid after the rotation.
func TestPassword_ChangeRevokesOtherSessions(t *testing.T) {
	e := newEnv(t)
	// current and other hold two live sessions of the admin.
	current, other := e.login(), e.login()
	// newPassword holds the replacement password.
	const newPassword = "another-long-password"
	// wrong holds a change request with a wrong current password.
	wrong := map[string]string{"currentPassword": "not-the-password", "newPassword": newPassword}
	r := e.do(http.MethodPost, "/api/v1/auth/password", wrong, current)
	if r.status != http.StatusForbidden {
		t.Fatalf("wrong current password status = %d, want 403: %s", r.status, r.body)
	}
	if got := r.locations(t); len(got) != 1 || got[0] != "body.currentPassword" {
		t.Fatalf("wrong current password locations = %v, want [body.currentPassword]", got)
	}
	if r := e.do(http.MethodGet, "/api/v1/auth/me", nil, other); r.status != http.StatusOK {
		t.Fatalf("other session after a rejected change = %d, want 200", r.status)
	}
	// short holds a new password one character under the 8 character minimum.
	short := map[string]string{"currentPassword": testPassword, "newPassword": "1234567"}
	if r := e.do(http.MethodPost, "/api/v1/auth/password", short, current); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("short new password status = %d, want 422", r.status)
	}
	// good holds the valid change request.
	good := map[string]string{"currentPassword": testPassword, "newPassword": newPassword}
	if r := e.do(http.MethodPost, "/api/v1/auth/password", good, current); r.status != http.StatusNoContent {
		t.Fatalf("change status = %d, want 204: %s", r.status, r.body)
	}
	if r := e.do(http.MethodGet, "/api/v1/auth/me", nil, current); r.status != http.StatusOK {
		t.Fatalf("current session after change = %d, want 200", r.status)
	}
	if r := e.do(http.MethodGet, "/api/v1/auth/me", nil, other); r.status != http.StatusUnauthorized {
		t.Fatalf("other session after change = %d, want 401", r.status)
	}
	if r := e.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"password": testPassword}, ""); r.status != http.StatusUnauthorized {
		t.Fatalf("login with the old password = %d, want 401", r.status)
	}
	if r := e.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"password": newPassword}, ""); r.status != http.StatusNoContent {
		t.Fatalf("login with the new password = %d, want 204", r.status)
	}
	// events holds the activity events with the password change type.
	var events struct {
		Items []struct {
			Type string `json:"type"`
		} `json:"items"`
	}
	e.do(http.MethodGet, "/api/v1/activity", nil, current).decode(t, &events)
	// n counts the password change events.
	n := 0
	// it holds one activity event.
	for _, it := range events.Items {
		if it.Type == "admin.password_changed" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("admin.password_changed events = %d, want 1", n)
	}
}

// TestSystem_ReportsVersionAndStartTime checks that /system needs a session
// and returns the version and start time that Deps carries. A handler that
// reads another source, or no session check, shows in the literal values.
func TestSystem_ReportsVersionAndStartTime(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	if r := e.do(http.MethodGet, "/api/v1/system", nil, ""); r.status != http.StatusUnauthorized {
		t.Fatalf("system without a session = %d, want 401", r.status)
	}
	// r holds the system response.
	r := e.do(http.MethodGet, "/api/v1/system", nil, cookie)
	if r.status != http.StatusOK {
		t.Fatalf("system status = %d, want 200: %s", r.status, r.body)
	}
	// sys holds the decoded system information.
	var sys map[string]string
	r.decode(t, &sys)
	if sys["version"] != "test-1.2.3" || sys["startedAt"] != "2026-01-02T03:04:05Z" {
		t.Fatalf("system = %v, want version test-1.2.3 and startedAt 2026-01-02T03:04:05Z", sys)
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
	public := map[string]bool{"GET /auth/setup": true, "POST /auth/setup": true, "POST /auth/login": true}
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
