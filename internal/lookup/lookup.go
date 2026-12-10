// Package lookup queries public package and image registries for the
// autocomplete suggestions of the Add server wizard: npm package names, npm
// and PyPI versions, Docker Hub image names, and OCI image tags. It imports no
// internal package. Stored registry credentials go only to the registry host
// and its HTTPS token realm, and never into an error value or a log line.
package lookup

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	// maxBody is the largest response body that a lookup reads.
	maxBody = 16 << 20
	// maxSearch is the number of name suggestions that a search returns.
	maxSearch = 20
	// maxValues is the number of version or tag suggestions that a lookup returns.
	maxValues = 50
	// maxDetail is the longest description, in runes, that a suggestion carries.
	maxDetail = 120
	// maxPages is the number of tag list pages that ImageTags follows.
	maxPages = 10
	// userAgent identifies the gateway to the registries.
	userAgent = "signalbox"
)

// ErrUnavailable is wrapped by every lookup failure other than a 404: a
// network error, a timeout, a 429 or 5xx status, an unexpected body, or a
// body over the size limit.
var ErrUnavailable = errors.New("lookup: registry unavailable")

// Item is one suggestion.
type Item struct {
	// Value is the name, version, or tag to insert.
	Value string
	// Detail is a description or the dist-tag names of a version; empty when none.
	Detail string
}

// Credential is a registry login that ImageTags may send to the registry.
type Credential struct {
	// Username is the registry user name.
	Username string
	// Password is the registry password.
	Password string
}

// Client queries public package and image registries; the zero value uses
// the public registry URLs and a client that honors proxy env variables.
type Client struct {
	// HTTP sends the requests; nil uses a client over http.DefaultTransport.
	HTTP *http.Client
	// NPM is the npm registry URL; empty means https://registry.npmjs.org.
	NPM string
	// PyPI is the PyPI URL; empty means https://pypi.org.
	PyPI string
	// DockerHub is the Docker Hub web URL; empty means https://hub.docker.com.
	DockerHub string
	// Registry returns the OCI base URL of a registry host; nil means
	// "https://"+host, and docker.io means https://registry-1.docker.io.
	Registry func(host string) string
}

// orDefault returns value, or def when value is empty.
func orDefault(value, def string) string {
	if value == "" {
		return def
	}
	return value
}

// send issues one GET request with the gateway headers; set adds more headers.
// It never follows a redirect: a credentialed request must stay on its host.
func (c Client) send(ctx context.Context, rawURL string, set func(*http.Request)) (*http.Response, error) {
	// req holds the request.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	req.Header.Set("User-Agent", userAgent)
	if set != nil {
		set(req)
	}
	// hc holds a copy of the client that refuses redirects.
	hc := http.Client{Transport: http.DefaultTransport}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return res, nil
}

// readJSON decodes the body of a 200 response into v and closes the body. A
// body over maxBody is an error.
func readJSON(res *http.Response, v any) error {
	defer res.Body.Close()
	// raw holds at most one byte more than the limit, to detect an overflow.
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if len(raw) > maxBody {
		return fmt.Errorf("%w: response too large", ErrUnavailable)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%w: invalid response: %v", ErrUnavailable, err)
	}
	return nil
}

// getJSON fetches rawURL and decodes a 200 body into v. It returns false and
// no error for a 404, and an ErrUnavailable error for any other status.
func (c Client) getJSON(ctx context.Context, rawURL, accept string, v any) (bool, error) {
	res, err := c.send(ctx, rawURL, func(r *http.Request) { r.Header.Set("Accept", accept) })
	if err != nil {
		return false, err
	}
	switch res.StatusCode {
	case http.StatusOK:
		return true, readJSON(res, v)
	case http.StatusNotFound:
		res.Body.Close()
		return false, nil
	}
	res.Body.Close()
	return false, fmt.Errorf("%w: status %d", ErrUnavailable, res.StatusCode)
}

// truncate cuts s to at most n runes.
func truncate(s string, n int) string {
	// r holds the runes of s.
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// NPMPackages returns up to 20 npm packages that match query, in registry
// relevance order, with their descriptions.
func (c Client) NPMPackages(ctx context.Context, query string) ([]Item, error) {
	// out holds the search response.
	var out struct {
		Objects []struct {
			Package struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"package"`
		} `json:"objects"`
	}
	// u is the search URL.
	u := orDefault(c.NPM, "https://registry.npmjs.org") + "/-/v1/search?size=20&text=" + url.QueryEscape(query)
	if _, err := c.getJSON(ctx, u, "application/json", &out); err != nil {
		return nil, err
	}
	// items holds the suggestions.
	var items []Item
	for _, o := range out.Objects {
		if o.Package.Name != "" && len(items) < maxSearch {
			items = append(items, Item{Value: o.Package.Name, Detail: truncate(o.Package.Description, maxDetail)})
		}
	}
	return items, nil
}

// pep503 is the run of characters that PEP 503 folds to one dash.
var pep503 = regexp.MustCompile(`[-_.]+`)

// PackageVersions returns up to 50 versions of one package, newest first,
// that start with prefix. ecosystem is "npm" or "pypi". An unknown package
// returns no versions.
func (c Client) PackageVersions(ctx context.Context, ecosystem, name, prefix string) ([]Item, error) {
	switch ecosystem {
	case "npm":
		return c.npmVersions(ctx, name, prefix)
	case "pypi":
		return c.pypiVersions(ctx, name, prefix)
	}
	return nil, fmt.Errorf("lookup: unknown ecosystem %q", ecosystem)
}

// npmVersions lists the versions of one npm package from its abbreviated
// packument. The version of the latest dist-tag comes first.
func (c Client) npmVersions(ctx context.Context, name, prefix string) ([]Item, error) {
	// doc holds the abbreviated packument.
	var doc struct {
		DistTags map[string]string          `json:"dist-tags"`
		Versions map[string]json.RawMessage `json:"versions"`
	}
	// u is the packument URL; PathEscape turns the slash of a scoped name into %2F.
	u := orDefault(c.NPM, "https://registry.npmjs.org") + "/" + url.PathEscape(name)
	if _, err := c.getJSON(ctx, u, "application/vnd.npm.install-v1+json", &doc); err != nil {
		return nil, err
	}
	// values holds the versions that start with prefix.
	var values []string
	for v := range doc.Versions {
		if strings.HasPrefix(v, prefix) {
			values = append(values, v)
		}
	}
	// tags maps a version to the sorted names of the dist-tags that point to it.
	tags := map[string][]string{}
	for tag, v := range doc.DistTags {
		tags[v] = append(tags[v], tag)
	}
	return rank(values, doc.DistTags["latest"], func(v string) string {
		slices.Sort(tags[v])
		return strings.Join(tags[v], ", ")
	}), nil
}

// pypiVersions lists the versions of one PyPI project from the JSON simple API.
func (c Client) pypiVersions(ctx context.Context, name, prefix string) ([]Item, error) {
	// norm holds the PEP 503 normalized project name, without extras.
	norm, _, _ := strings.Cut(name, "[")
	norm = strings.ToLower(pep503.ReplaceAllString(norm, "-"))
	// doc holds the simple project page.
	var doc struct {
		Versions []string `json:"versions"`
	}
	// u is the project page URL.
	u := orDefault(c.PyPI, "https://pypi.org") + "/simple/" + url.PathEscape(norm) + "/"
	if _, err := c.getJSON(ctx, u, "application/vnd.pypi.simple.v1+json", &doc); err != nil {
		return nil, err
	}
	// values holds the versions that start with prefix.
	var values []string
	for _, v := range doc.Versions {
		if strings.HasPrefix(v, prefix) {
			values = append(values, v)
		}
	}
	return rank(values, "", nil), nil
}

// Images returns up to 20 Docker Hub repositories that match query, in
// registry relevance order. Official images have bare names.
func (c Client) Images(ctx context.Context, query string) ([]Item, error) {
	// out holds the search response.
	var out struct {
		Results []struct {
			Name        string `json:"repo_name"`
			Description string `json:"short_description"`
		} `json:"results"`
	}
	// u is the search URL.
	u := orDefault(c.DockerHub, "https://hub.docker.com") + "/v2/search/repositories/?page_size=20&query=" + url.QueryEscape(query)
	if _, err := c.getJSON(ctx, u, "application/json", &out); err != nil {
		return nil, err
	}
	// items holds the suggestions.
	var items []Item
	for _, r := range out.Results {
		if r.Name != "" && len(items) < maxSearch {
			items = append(items, Item{Value: r.Name, Detail: truncate(r.Description, maxDetail)})
		}
	}
	return items, nil
}

// versionRe splits a version into an optional v, the numeric core, and a suffix.
var versionRe = regexp.MustCompile(`^[vV]?(\d+(?:\.\d+)*)(.*)$`)

// version is a value split for ordering.
type version struct {
	// value is the original text.
	value string
	// core holds the numbers of the numeric core without leading zeros, as text so that any length compares.
	core []string
	// suffix is the text after the core.
	suffix string
	// like reports whether value looks like a version.
	like bool
}

// parseVersion splits value into its numeric core and suffix.
func parseVersion(value string) version {
	// m holds the regexp groups.
	m := versionRe.FindStringSubmatch(value)
	if m == nil {
		return version{value: value}
	}
	// core holds the numbers of the dotted core.
	core := strings.Split(m[1], ".")
	for i, n := range core {
		if n = strings.TrimLeft(n, "0"); n == "" {
			n = "0"
		}
		core[i] = n
	}
	return version{value: value, core: core, suffix: m[2], like: true}
}

// compareNumbers compares two numbers written without leading zeros.
func compareNumbers(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// compareVersions orders values: version-like values first, higher cores
// first (a core that is a prefix of another comes first), an empty suffix
// before other suffixes, then the other values by text.
func compareVersions(a, b version) int {
	if a.like != b.like {
		if a.like {
			return -1
		}
		return 1
	}
	if !a.like {
		return strings.Compare(a.value, b.value)
	}
	for i := 0; i < len(a.core) && i < len(b.core); i++ {
		if c := compareNumbers(a.core[i], b.core[i]); c != 0 {
			return -c
		}
	}
	if len(a.core) != len(b.core) {
		return len(a.core) - len(b.core)
	}
	if a.suffix != b.suffix {
		if a.suffix == "" {
			return -1
		}
		if b.suffix == "" {
			return 1
		}
		return strings.Compare(a.suffix, b.suffix)
	}
	return strings.Compare(a.value, b.value)
}

// rank sorts values, puts first at the front when present, caps the list at
// 50, and builds the items; detail may be nil.
func rank(values []string, first string, detail func(string) string) []Item {
	// parsed holds the values split for ordering.
	parsed := make([]version, len(values))
	for i, v := range values {
		parsed[i] = parseVersion(v)
	}
	slices.SortFunc(parsed, func(a, b version) int {
		if (a.value == first) != (b.value == first) {
			if a.value == first {
				return -1
			}
			return 1
		}
		return compareVersions(a, b)
	})
	if len(parsed) > maxValues {
		parsed = parsed[:maxValues]
	}
	// items holds the ranked suggestions.
	var items []Item
	for _, p := range parsed {
		// it holds one suggestion.
		it := Item{Value: p.value}
		if detail != nil {
			it.Detail = detail(p.value)
		}
		items = append(items, it)
	}
	return items
}

// registryBase returns the OCI base URL of host without a trailing slash.
func (c Client) registryBase(host string) string {
	// base holds the URL of the host.
	var base string
	switch {
	case c.Registry != nil:
		base = c.Registry(host)
	case host == "docker.io":
		base = "https://registry-1.docker.io"
	default:
		base = "https://" + host
	}
	return strings.TrimRight(base, "/")
}

// challenge is one parsed WWW-Authenticate value.
type challenge struct {
	// scheme is the lower-case auth scheme, such as bearer or basic.
	scheme string
	// params holds the lower-case parameter names with their unquoted values.
	params map[string]string
}

// paramRe matches one name="quoted value" or name=token parameter.
var paramRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9_-]*)\s*=\s*(?:"((?:[^"\\]|\\.)*)"|([^\s,"]+))`)

// parseChallenge parses one WWW-Authenticate header value.
func parseChallenge(v string) challenge {
	// scheme and rest hold the two parts of the value.
	scheme, rest, _ := strings.Cut(strings.TrimSpace(v), " ")
	// ch holds the result.
	ch := challenge{scheme: strings.ToLower(scheme), params: map[string]string{}}
	// m holds one parameter match.
	for _, m := range paramRe.FindAllStringSubmatch(rest, -1) {
		// val holds the quoted or bare value.
		val := m[3]
		if m[2] != "" {
			val = strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(m[2])
		}
		ch.params[strings.ToLower(m[1])] = val
	}
	return ch
}

// nextRe matches the target of a Link header with rel="next".
var nextRe = regexp.MustCompile(`<([^>]*)>\s*;[^,]*\brel="?next"?`)

// ImageTags returns up to 50 tags of the repository path on host that start
// with prefix: latest first, then version-like tags newest first. cred may be
// nil. A missing or inaccessible repository returns no tags.
func (c Client) ImageTags(ctx context.Context, host, path string, cred *Credential, prefix string) ([]Item, error) {
	// base is the OCI base URL; page is the next tag list URL.
	base := c.registryBase(host)
	page := base + "/v2/" + path + "/tags/list?n=1000"
	// baseURL anchors the Link targets.
	baseURL, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid registry URL", ErrUnavailable)
	}
	// authz holds the Authorization header value once the registry asked for one.
	var authz string
	// retried reports that the credential flow already ran.
	var retried bool
	// all holds every tag of the followed pages.
	var all []string
	for n := 0; n < maxPages && page != ""; n++ {
		res, err := c.send(ctx, page, func(r *http.Request) {
			r.Header.Set("Accept", "application/json")
			if authz != "" {
				r.Header.Set("Authorization", authz)
			}
		})
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusUnauthorized && !retried {
			retried = true
			// challenges holds the offered auth schemes.
			challenges := res.Header.Values("Www-Authenticate")
			res.Body.Close()
			authz, err = c.authorize(ctx, baseURL, path, cred, challenges)
			if err != nil {
				return nil, err
			}
			if authz == "" {
				return nil, nil
			}
			n--
			continue
		}
		switch res.StatusCode {
		case http.StatusOK:
		case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
			res.Body.Close()
			return nil, nil
		default:
			res.Body.Close()
			return nil, fmt.Errorf("%w: status %d", ErrUnavailable, res.StatusCode)
		}
		// list holds one page of tags.
		var list struct {
			Tags []string `json:"tags"`
		}
		// link holds the Link header of the page.
		link := res.Header.Get("Link")
		if err := readJSON(res, &list); err != nil {
			return nil, err
		}
		all = append(all, list.Tags...)
		page = nextPage(baseURL, link)
	}
	// values holds the tags that start with prefix, without signature and attestation tags.
	var values []string
	for _, t := range all {
		if strings.HasPrefix(t, prefix) && !strings.HasPrefix(t, "sha256-") {
			values = append(values, t)
		}
	}
	return rank(values, "latest", nil), nil
}

// nextPage returns the rel="next" target of a Link header, resolved against
// base, or "" when there is none or the target leaves the registry host.
func nextPage(base *url.URL, link string) string {
	// m holds the next link match.
	m := nextRe.FindStringSubmatch(link)
	if m == nil {
		return ""
	}
	// ref holds the target.
	ref, err := url.Parse(m[1])
	if err != nil {
		return ""
	}
	// next holds the resolved target.
	next := base.ResolveReference(ref)
	if next.Scheme != base.Scheme || next.Host != base.Host {
		return ""
	}
	return next.String()
}

// authorize answers the challenges of a 401 and returns the Authorization
// header value, or "" when no usable scheme exists. A Bearer token request
// carries the credential only when the realm is an https URL; a Basic answer
// goes only to the https registry host.
func (c Client) authorize(ctx context.Context, base *url.URL, path string, cred *Credential, values []string) (string, error) {
	for _, v := range values {
		// ch holds one offered challenge.
		ch := parseChallenge(v)
		switch {
		case ch.scheme == "bearer":
			// realm is where the token comes from.
			realm, err := url.Parse(ch.params["realm"])
			if err != nil || realm.Scheme != "https" || realm.Host == "" || realm.User != nil {
				continue
			}
			return c.bearer(ctx, realm, ch, path, cred)
		case ch.scheme == "basic" && cred != nil && base.Scheme == "https":
			return "Basic " + base64.StdEncoding.EncodeToString([]byte(cred.Username+":"+cred.Password)), nil
		}
	}
	return "", nil
}

// bearer fetches a token from realm and returns the Authorization header
// value. A token request that the realm rejects returns "".
func (c Client) bearer(ctx context.Context, realm *url.URL, ch challenge, path string, cred *Credential) (string, error) {
	// q holds the token request query.
	q := realm.Query()
	if s := ch.params["service"]; s != "" {
		q.Set("service", s)
	}
	// scope defaults to pull access to the repository.
	scope := ch.params["scope"]
	if scope == "" {
		scope = "repository:" + path + ":pull"
	}
	q.Set("scope", scope)
	// target is the token URL.
	target := *realm
	target.RawQuery = q.Encode()
	res, err := c.send(ctx, target.String(), func(r *http.Request) {
		r.Header.Set("Accept", "application/json")
		if cred != nil {
			r.SetBasicAuth(cred.Username, cred.Password)
		}
	})
	if err != nil {
		return "", err
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		res.Body.Close()
		return "", nil
	default:
		res.Body.Close()
		return "", fmt.Errorf("%w: token status %d", ErrUnavailable, res.StatusCode)
	}
	// tok holds the token response.
	var tok struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := readJSON(res, &tok); err != nil {
		return "", err
	}
	// token is the issued token.
	token := tok.Token
	if token == "" {
		token = tok.AccessToken
	}
	if token == "" {
		return "", nil
	}
	return "Bearer " + token, nil
}
