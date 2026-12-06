// Contract: the UI handler serves existing files with the right cache
// policy, falls back to index.html for client routes, never answers /api
// or /mcp paths with HTML, accepts only GET and HEAD, reports a missing build as 404, and sits behind
// the Host check like every other route.
// Defect: a wrong cache header makes browsers keep a stale entry page or
// refetch hashed assets; an HTML answer for an API path hides API errors
// from the client; a UI route that skips the Host check opens it to DNS
// rebinding.
// No stronger test covers this: the Host tests mount only a dummy route.
package httpserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// uiFS holds a built-app fixture with an entry page, a hashed asset, and a root file.
var uiFS = fstest.MapFS{
	"index.html":           {Data: []byte("INDEX-PAGE")},
	"assets/app-abc123.js": {Data: []byte("ASSET-JS")},
	"favicon.svg":          {Data: []byte("FAVICON-SVG")},
}

// uiHandlerFor builds the full handler with ui; every host passes before setup.
func uiHandlerFor(ui fstest.MapFS) http.Handler {
	return New(
		Config{PublicURL: "http://localhost:8080"},
		Deps{
			SetupDone: func() bool { return false },
			UI:        ui,
			// Mount registers the same method-less patterns as the real gateway, so a
			// UI pattern that conflicts with them panics here instead of at startup.
			Mount: func(mux *http.ServeMux) {
				mux.HandleFunc("/mcp", func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusNoContent)
				})
				mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusNoContent)
				})
			},
		},
	)
}

func TestUIHandler(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		status int
		body   string
		cache  string
	}{
		{"root serves index", "GET", "/", 200, "INDEX-PAGE", "no-cache"},
		{"client route serves index", "GET", "/servers/abc", 200, "INDEX-PAGE", "no-cache"},
		{"index path serves index without redirect", "GET", "/index.html", 200, "INDEX-PAGE", "no-cache"},
		{"hashed asset is immutable", "GET", "/assets/app-abc123.js", 200, "ASSET-JS", "public, max-age=31536000, immutable"},
		{"root file is not cached", "GET", "/favicon.svg", 200, "FAVICON-SVG", "no-cache"},
		{"unknown api path is not found", "GET", "/api/nope", 404, "", ""},
		{"api root is not found", "GET", "/api", 404, "", ""},
		{"unknown mcp path is not found", "GET", "/mcp/x", 404, "", ""},
		{"post to an unknown api path is not found", "POST", "/api/nope", 404, "", ""},
		{"delete on an unknown mcp path is not found", "DELETE", "/mcp/x", 404, "", ""},
		{"head root", "HEAD", "/", 200, "", "no-cache"},
		{"mounted mcp route wins over the UI", "POST", "/mcp", 204, "", ""},
		{"mounted api route wins over the UI", "GET", "/api/v1/x", 204, "", ""},
		{"post to a client route is rejected", "POST", "/servers/abc", 405, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// rec records the response; req is the request under test.
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			uiHandlerFor(uiFS).ServeHTTP(rec, req)
			// res holds the recorded response; body holds its payload.
			res := rec.Result()
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", res.StatusCode, tc.status)
			}
			// A 404 body is library text, so it only must not be the entry page.
			if tc.status == 404 && strings.Contains(string(body), "INDEX-PAGE") {
				t.Errorf("404 body is the entry page: %q", body)
			}
			// A HEAD response carries no body, so only a 200 GET compares it.
			if tc.method == "GET" && tc.status == 200 && string(body) != tc.body {
				t.Errorf("body = %q, want %q", body, tc.body)
			}
			if got := res.Header.Get("Cache-Control"); got != tc.cache {
				t.Errorf("Cache-Control = %q, want %q", got, tc.cache)
			}
		})
	}
}

func TestUIHandlerMissingBuild(t *testing.T) {
	// rec records the response of an app without index.html.
	rec := httptest.NewRecorder()
	uiHandlerFor(fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestUIHandlerHostCheck(t *testing.T) {
	// handler enforces the Host check because setup is done.
	handler := New(
		Config{PublicURL: "http://localhost:8080"},
		Deps{SetupDone: func() bool { return true }, UI: uiFS},
	)
	// req carries a host outside the allow list.
	req := httptest.NewRequest("GET", "/", nil)
	req.Host = "evil.example"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}
