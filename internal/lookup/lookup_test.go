// Contract: the lookups turn registry responses into ordered, capped
// suggestions and fail with ErrUnavailable when the registry cannot answer;
// a stored registry credential reaches only the registry host and an https
// token realm.
// Defect: a wrong version order (25 after 25.2.1, rc before the release), a
// list over the cap, signature tags in the list, a 404 reported as a failure,
// a body over the limit accepted, or a credential sent to an http realm, to a
// Link target on another host, or in the tags request instead of the token
// request.
// No stronger test covers this: the API tests use one fake registry flow and
// do not check ordering or the credential boundary per host.
package lookup

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// values returns the Value of every item.
func values(items []Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Value)
	}
	return out
}

// jsonHandler answers every request with the JSON of v.
func jsonHandler(v any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(v)
	})
}

// statusHandler answers every request with status.
func statusHandler(status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
}

func TestPackageVersions_OrderPrefixAndCap(t *testing.T) {
	srv := httptest.NewServer(jsonHandler(map[string]any{
		"versions": []string{"1.0", "2.0.0rc1", "25.2.1", "v26", "25", "main", "25.2", "2.0.0", "25.10", "alpha", "2.0.0a1", "010.1"},
	}))
	defer srv.Close()
	c := Client{PyPI: srv.URL}
	got, err := c.PackageVersions(context.Background(), "pypi", "pkg", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"v26", "25", "25.10", "25.2", "25.2.1", "010.1", "2.0.0", "2.0.0a1", "2.0.0rc1", "1.0", "alpha", "main"}
	if !slices.Equal(values(got), want) {
		t.Fatalf("order = %v, want %v", values(got), want)
	}
	got, err = c.PackageVersions(context.Background(), "pypi", "pkg", "25.2")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"25.2", "25.2.1"}; !slices.Equal(values(got), want) {
		t.Fatalf("prefix 25.2 = %v, want %v", values(got), want)
	}

	// 60 versions give a list of 50: the highest ones.
	many := make([]string, 0, 60)
	for i := range 60 {
		many = append(many, fmt.Sprintf("1.%d", i))
	}
	big := httptest.NewServer(jsonHandler(map[string]any{"versions": many}))
	defer big.Close()
	got, err = Client{PyPI: big.URL}.PackageVersions(context.Background(), "pypi", "pkg", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 50 || got[0].Value != "1.59" || got[49].Value != "1.10" {
		t.Fatalf("cap = %d items, first %q, last %q; want 50, 1.59, 1.10", len(got), got[0].Value, got[len(got)-1].Value)
	}
}

func TestPackageVersions_NPMScopedNameLatestAndTags(t *testing.T) {
	var uri, accept atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri.Store(r.RequestURI)
		accept.Store(r.Header.Get("Accept"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"dist-tags": map[string]string{"latest": "1.2.0", "next": "2.0.0-beta.1", "stable": "1.2.0"},
			"versions":  map[string]any{"1.2.0": map[string]any{}, "1.10.0": map[string]any{}, "2.0.0-beta.1": map[string]any{}, "0.9.0": map[string]any{}},
		})
	}))
	defer srv.Close()
	c := Client{NPM: srv.URL}
	got, err := c.PackageVersions(context.Background(), "npm", "@acme/pkg", "")
	if err != nil {
		t.Fatal(err)
	}
	if uri.Load() != "/@acme%2Fpkg" {
		t.Fatalf("request URI = %v, want /@acme%%2Fpkg", uri.Load())
	}
	if accept.Load() != "application/vnd.npm.install-v1+json" {
		t.Fatalf("Accept = %v", accept.Load())
	}
	want := []Item{{"1.2.0", "latest, stable"}, {"2.0.0-beta.1", "next"}, {"1.10.0", ""}, {"0.9.0", ""}}
	if !slices.Equal(got, want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	// A prefix that excludes the latest version drops it from the front.
	got, err = c.PackageVersions(context.Background(), "npm", "@acme/pkg", "1.1")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Item{{"1.10.0", ""}}; !slices.Equal(got, want) {
		t.Fatalf("prefix 1.1 = %v, want %v", got, want)
	}
}

func TestPackageVersions_PyPINormalizesName(t *testing.T) {
	var uri, accept atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri.Store(r.RequestURI)
		accept.Store(r.Header.Get("Accept"))
		_ = json.NewEncoder(w).Encode(map[string]any{"versions": []string{"1.0"}})
	}))
	defer srv.Close()
	if _, err := (Client{PyPI: srv.URL}).PackageVersions(context.Background(), "pypi", "Foo_-Bar.baz[extra]", ""); err != nil {
		t.Fatal(err)
	}
	if uri.Load() != "/simple/foo-bar-baz/" {
		t.Fatalf("request URI = %v, want /simple/foo-bar-baz/", uri.Load())
	}
	if accept.Load() != "application/vnd.pypi.simple.v1+json" {
		t.Fatalf("Accept = %v", accept.Load())
	}
}

func TestSearches_OrderCapAndDetail(t *testing.T) {
	// objects holds 25 results; the first has a 130-rune description.
	objects := make([]map[string]any, 0, 25)
	for i := range 25 {
		desc := fmt.Sprintf("d%d", i)
		if i == 0 {
			desc = strings.Repeat("é", 130)
		}
		objects = append(objects, map[string]any{"package": map[string]string{"name": fmt.Sprintf("pkg%d", i), "description": desc}})
	}
	var text atomic.Value
	npm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text.Store(r.URL.Query().Get("text"))
		_ = json.NewEncoder(w).Encode(map[string]any{"objects": objects})
	}))
	defer npm.Close()
	got, err := Client{NPM: npm.URL}.NPMPackages(context.Background(), "a b&c")
	if err != nil {
		t.Fatal(err)
	}
	if text.Load() != "a b&c" {
		t.Fatalf("search text = %v", text.Load())
	}
	if len(got) != 20 || got[0].Value != "pkg0" || got[19].Value != "pkg19" || got[1].Detail != "d1" {
		t.Fatalf("search = %d items, first %v, last %v", len(got), got[0], got[len(got)-1])
	}
	if want := strings.Repeat("é", 120); got[0].Detail != want {
		t.Fatalf("detail has %d runes, want 120", len([]rune(got[0].Detail)))
	}

	hub := httptest.NewServer(jsonHandler(map[string]any{"results": []map[string]string{
		{"repo_name": "nginx", "short_description": "web server"}, {"repo_name": "acme/nginx-x", "short_description": ""},
	}}))
	defer hub.Close()
	imgs, err := Client{DockerHub: hub.URL}.Images(context.Background(), "ngi")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Item{{"nginx", "web server"}, {"acme/nginx-x", ""}}; !slices.Equal(imgs, want) {
		t.Fatalf("images = %v, want %v", imgs, want)
	}
}

func TestLookups_NotFoundEmptyAndFailuresUnavailable(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		status      int
		unavailable bool
	}{{http.StatusNotFound, false}, {http.StatusTooManyRequests, true}, {http.StatusInternalServerError, true}, {http.StatusBadGateway, true}} {
		srv := httptest.NewServer(statusHandler(tc.status))
		c := Client{NPM: srv.URL, PyPI: srv.URL, DockerHub: srv.URL}
		_, e1 := c.NPMPackages(ctx, "ab")
		v, e2 := c.PackageVersions(ctx, "npm", "x", "")
		_, e3 := c.PackageVersions(ctx, "pypi", "x", "")
		_, e4 := c.Images(ctx, "ab")
		srv.Close()
		for _, err := range []error{e1, e2, e3, e4} {
			if errors.Is(err, ErrUnavailable) != tc.unavailable || (!tc.unavailable && err != nil) {
				t.Fatalf("status %d: err = %v, want unavailable=%v", tc.status, err, tc.unavailable)
			}
		}
		if len(v) != 0 {
			t.Fatalf("status %d: items = %v", tc.status, v)
		}
	}
}

func TestLookups_BodyOverLimitIsUnavailable(t *testing.T) {
	// The body is valid JSON that stays valid when cut at the limit, so only the size check rejects it.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"versions":["1.0"]}`)
		_, _ = io.CopyN(w, spaces{}, 17<<20)
	}))
	defer srv.Close()
	_, err := Client{PyPI: srv.URL}.PackageVersions(context.Background(), "pypi", "x", "")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

// spaces is a reader of an endless run of spaces.
type spaces struct{}

// Read fills p with spaces.
func (spaces) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

// tagsJSON is the tag list that the registry tests serve.
var tagsJSON = map[string]any{"name": "acme/x", "tags": []string{"1.2", "latest", "sha256-abc.sig", "1.10", "dev", "1.2.3", "v2", "1.2-alpine"}}

func TestImageTags_OrderFilterAndNotFound(t *testing.T) {
	srv := httptest.NewTLSServer(jsonHandler(tagsJSON))
	defer srv.Close()
	c := Client{HTTP: srv.Client(), Registry: func(string) string { return srv.URL }}
	got, err := c.ImageTags(context.Background(), "ghcr.io", "acme/x", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"latest", "v2", "1.10", "1.2", "1.2-alpine", "1.2.3", "dev"}; !slices.Equal(values(got), want) {
		t.Fatalf("tags = %v, want %v", values(got), want)
	}
	got, err = c.ImageTags(context.Background(), "ghcr.io", "acme/x", nil, "1.")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"1.10", "1.2", "1.2-alpine", "1.2.3"}; !slices.Equal(values(got), want) {
		t.Fatalf("prefix tags = %v, want %v", values(got), want)
	}

	// A registry that has no such repository, or has a 5xx or 429 failure.
	for status, unavailable := range map[int]bool{http.StatusNotFound: false, http.StatusTooManyRequests: true, http.StatusServiceUnavailable: true} {
		bad := httptest.NewTLSServer(statusHandler(status))
		items, err := Client{HTTP: bad.Client(), Registry: func(string) string { return bad.URL }}.ImageTags(context.Background(), "h", "a/b", nil, "")
		bad.Close()
		if errors.Is(err, ErrUnavailable) != unavailable || len(items) != 0 || (!unavailable && err != nil) {
			t.Fatalf("status %d: items %v, err %v", status, items, err)
		}
	}
}

// basicAuth is the Authorization header value for the test credential.
var basicAuth = "Basic " + base64.StdEncoding.EncodeToString([]byte("octo:s3cret"))

func TestImageTags_AuthFlows(t *testing.T) {
	cred := &Credential{Username: "octo", Password: "s3cret"}
	bearer := `Bearer realm="%s/token",service="reg",scope="repository:acme/x:pull"`
	for _, tc := range []struct {
		name      string
		challenge string
		reply     string // token endpoint JSON; "" answers 401
		cred      *Credential
		tokenAuth string // Authorization the token endpoint must see
		wantAuth  string // Authorization the tags endpoint accepts
		wantTags  bool
		wantScope string
	}{
		{"bearer anonymous", bearer, `{"token":"tok"}`, nil, "", "Bearer tok", true, "repository:acme/x:pull"},
		{"bearer with credential", bearer, `{"token":"tok"}`, cred, basicAuth, "Bearer tok", true, "repository:acme/x:pull"},
		{"access_token fallback", bearer, `{"access_token":"tok"}`, nil, "", "Bearer tok", true, "repository:acme/x:pull"},
		{"default scope", `Bearer realm="%s/token",service="reg"`, `{"token":"tok"}`, nil, "", "Bearer tok", true, "repository:acme/x:pull"},
		{"challenge scope wins", `Bearer realm="%s/token",scope="repository:other/y:pull,push"`, `{"token":"tok"}`, nil, "", "Bearer tok", true, "repository:other/y:pull,push"},
		{"token endpoint rejects", bearer, "", cred, basicAuth, "Bearer tok", false, "repository:acme/x:pull"},
		{"token refused by registry", bearer, `{"token":"wrong"}`, nil, "", "Bearer tok", false, "repository:acme/x:pull"},
		{"basic with credential", `Basic realm="r"`, "", cred, "", basicAuth, true, ""},
		{"basic without credential", `Basic realm="r"`, "", nil, "", basicAuth, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tokenAuthSeen, tagsAuthSeen, scope atomic.Value
			tokenAuthSeen.Store("")
			var srv *httptest.Server
			srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					tokenAuthSeen.Store(r.Header.Get("Authorization"))
					scope.Store(r.URL.Query().Get("scope"))
					if tc.reply == "" || (tc.tokenAuth != "" && r.Header.Get("Authorization") != tc.tokenAuth) {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					_, _ = io.WriteString(w, tc.reply)
					return
				}
				if auth := r.Header.Get("Authorization"); auth != "" {
					tagsAuthSeen.Store(auth)
				}
				if r.Header.Get("Authorization") != tc.wantAuth {
					w.Header().Set("WWW-Authenticate", fmt.Sprintf(tc.challenge, srv.URL))
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"tags": []string{"1.0"}})
			}))
			defer srv.Close()
			c := Client{HTTP: srv.Client(), Registry: func(string) string { return srv.URL }}
			got, err := c.ImageTags(context.Background(), "ghcr.io", "acme/x", tc.cred, "")
			if err != nil {
				t.Fatal(err)
			}
			if (len(got) == 1 && got[0].Value == "1.0") != tc.wantTags || len(got) > 1 {
				t.Fatalf("tags = %v, wantTags %v", got, tc.wantTags)
			}
			if tc.wantScope != "" {
				if scope.Load() != tc.wantScope {
					t.Fatalf("token scope = %v, want %q", scope.Load(), tc.wantScope)
				}
			}
			if a := tokenAuthSeen.Load(); tc.cred == nil && a != "" {
				t.Fatalf("token endpoint saw %q without a credential", a)
			}
			// The credential goes to the token endpoint only; the tags endpoint sees only the issued token or the Basic answer.
			if tc.cred != nil && strings.HasPrefix(tc.challenge, "Bearer") {
				if a, ok := tagsAuthSeen.Load().(string); ok && strings.HasPrefix(a, "Basic") {
					t.Fatalf("tags endpoint saw credential %q", a)
				}
			}
		})
	}
}

func TestImageTags_CredentialNeverReachesInsecureRealm(t *testing.T) {
	var realmHits atomic.Int32
	realm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		realmHits.Add(1)
		_, _ = io.WriteString(w, `{"token":"tok"}`)
	}))
	defer realm.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="`+realm.URL+`/token",service="reg"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := Client{HTTP: srv.Client(), Registry: func(string) string { return srv.URL }}
	got, err := c.ImageTags(context.Background(), "ghcr.io", "acme/x", &Credential{"octo", "s3cret"}, "")
	if err != nil || len(got) != 0 {
		t.Fatalf("items %v, err %v; want none", got, err)
	}
	if realmHits.Load() != 0 {
		t.Fatalf("http realm received %d requests, want 0", realmHits.Load())
	}
}

func TestImageTags_RedirectIsNotFollowed(t *testing.T) {
	var otherHits atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		_ = json.NewEncoder(w).Encode(tagsJSON)
	}))
	defer other.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer srv.Close()
	c := Client{HTTP: srv.Client(), Registry: func(string) string { return srv.URL }}
	_, err := c.ImageTags(context.Background(), "ghcr.io", "acme/x", nil, "")
	if !errors.Is(err, ErrUnavailable) || otherHits.Load() != 0 {
		t.Fatalf("err = %v, redirect target hits = %d; want ErrUnavailable and 0", err, otherHits.Load())
	}
}

func TestImageTags_LinkPaging(t *testing.T) {
	// Pages follow a relative Link; a Link to another host is not followed.
	var pages, otherHits atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { otherHits.Add(1) }))
	defer other.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("last") {
		case "":
			w.Header().Set("Link", `</v2/acme/x/tags/list?n=1000&last=a>; rel="next"`)
			_ = json.NewEncoder(w).Encode(map[string]any{"tags": []string{"1.0"}})
		case "a":
			w.Header().Set("Link", `<`+other.URL+`/v2/acme/x/tags/list?last=b>; rel="next"`)
			_ = json.NewEncoder(w).Encode(map[string]any{"tags": []string{"2.0"}})
		}
	}))
	defer srv.Close()
	c := Client{HTTP: srv.Client(), Registry: func(string) string { return srv.URL }}
	got, err := c.ImageTags(context.Background(), "ghcr.io", "acme/x", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"2.0", "1.0"}; !slices.Equal(values(got), want) || otherHits.Load() != 0 {
		t.Fatalf("tags = %v, other host hits = %d; want %v and 0", values(got), otherHits.Load(), want)
	}

	// A registry that always sends a next link is read for 10 pages.
	endless := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := pages.Add(1)
		w.Header().Set("Link", `<`+(&url.URL{Path: r.URL.Path, RawQuery: "p=" + fmt.Sprint(n)}).String()+`>; rel="next"`)
		_ = json.NewEncoder(w).Encode(map[string]any{"tags": []string{fmt.Sprintf("%d.0", n)}})
	}))
	defer endless.Close()
	c = Client{HTTP: endless.Client(), Registry: func(string) string { return endless.URL }}
	got, err = c.ImageTags(context.Background(), "ghcr.io", "acme/x", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if pages.Load() != 10 || len(got) != 10 {
		t.Fatalf("pages read = %d, tags = %d; want 10 and 10", pages.Load(), len(got))
	}
}
