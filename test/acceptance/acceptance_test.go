//go:build acceptance

// Contract: against a running Signalbox Compose stack, a modern and a legacy MCP client list and
// call tools of a container stdio, a container HTTP, and a remote upstream through /mcp with
// prefixed, unique, ordered names (A1, A2); no admin API response and no database file holds a
// stored secret value (A4); a client sees only its profile tools and a call outside the profile
// fails and is recorded as denied (A6); an elicitation of a modern and of a legacy upstream
// reaches both client eras (A9);
// after a gateway restart the servers return to Ready without action (A7).
// Defect it catches: a stack that starts but cannot reach an upstream kind from inside
// containers, an unprefixed or unstable tool list, a secret that leaks to the API or to disk, a
// profile that leaks tools, a lost elicitation answer, or a restart that leaves servers stopped.
// Why no stronger test covers it: internal/gateway tests run in process with fixtures; only this
// suite crosses the real image, the mounted Docker socket or dind daemon, and container networking.
//
// The tests share one stack and run in file order through scripts/acceptance.sh, which sets the
// SB_ACC_* variables. TestAcceptanceSetup creates the data; later tests read it from SB_ACC_STATE.
package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// secretValue is the plaintext of the secret that A4 searches for.
const secretValue = "acc-secret-value-5d1c"

// readyLimit bounds the wait for servers to reach Ready.
const readyLimit = 180 * time.Second

// servers lists the three upstream slugs in creation order.
var servers = []string{"acc-stdio", "acc-http", "acc-remote"}

// state holds what TestAcceptanceSetup saves for the later tests.
type state struct {
	// FullToken is the bearer token of client acc-full.
	FullToken string `json:"fullToken"`
	// LimitedToken is the bearer token of client acc-limited.
	LimitedToken string `json:"limitedToken"`
	// LimitedID is the ID of client acc-limited.
	LimitedID string `json:"limitedId"`
}

// envOrSkip returns an SB_ACC_* variable; it skips the test when SB_ACC_URL is unset and fails on
// another missing variable.
func envOrSkip(t *testing.T, name string) string {
	t.Helper()
	if os.Getenv("SB_ACC_URL") == "" {
		t.Skip("SB_ACC_URL is not set")
	}
	// value holds the variable content.
	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("%s is not set", name)
	}
	return value
}

// admin is an admin API client with a session cookie.
type admin struct {
	// base is the gateway base URL without a trailing slash.
	base string
	// http carries the cookie jar.
	http *http.Client
}

// newAdmin logs in with the admin password and returns the client.
func newAdmin(t *testing.T) *admin {
	t.Helper()
	// jar keeps the session cookie.
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New() = %v", err)
	}
	// a is the client under construction.
	a := &admin{base: strings.TrimRight(envOrSkip(t, "SB_ACC_URL"), "/"), http: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	// status is the login response status.
	status, body := a.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"password": envOrSkip(t, "SB_ACC_ADMIN_PASSWORD")})
	if status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("login status = %d, body %s", status, body)
	}
	return a
}

// do sends one admin API request and returns the status and the body; a transport error fails the test.
func (a *admin) do(t *testing.T, method, path string, payload any) (int, []byte) {
	t.Helper()
	// reader holds the JSON request body, nil for none.
	var reader io.Reader
	if payload != nil {
		// raw is the encoded payload.
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s %s = %v", method, path, err)
		}
		reader = bytes.NewReader(raw)
	}
	// req is the request to send.
	req, err := http.NewRequest(method, a.base+path, reader)
	if err != nil {
		t.Fatalf("NewRequest(%s %s) = %v", method, path, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// resp is the response.
	resp, err := a.http.Do(req)
	if err != nil {
		t.Fatalf("%s %s = %v", method, path, err)
	}
	defer resp.Body.Close()
	// body is the full response body.
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s = %v", method, path, err)
	}
	return resp.StatusCode, body
}

// create posts a payload, requires status 201 or 200, and decodes the response into out.
func (a *admin) create(t *testing.T, path string, payload, out any) {
	t.Helper()
	// status is the create response status.
	status, body := a.do(t, http.MethodPost, path, payload)
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("POST %s status = %d, body %s", path, status, body)
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("decode POST %s = %v, body %s", path, err, body)
	}
}

// get requests a path, requires status 200, and decodes the response into out.
func (a *admin) get(t *testing.T, path string, out any) []byte {
	t.Helper()
	// status is the response status.
	status, body := a.do(t, http.MethodGet, path, nil)
	if status != http.StatusOK {
		t.Fatalf("GET %s status = %d, body %s", path, status, body)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			t.Fatalf("decode GET %s = %v, body %s", path, err, body)
		}
	}
	return body
}

// apiServer is the part of a server response that the suite reads.
type apiServer struct {
	// ID is the server ID.
	ID string `json:"id"`
	// Slug is the server slug.
	Slug string `json:"slug"`
	// Status is the supervisor status.
	Status struct {
		// State is the supervisor state.
		State string `json:"state"`
	} `json:"status"`
}

// waitReady polls the server list until all three acc- servers are Ready, within readyLimit.
func (a *admin) waitReady(t *testing.T) {
	t.Helper()
	// deadline ends the wait.
	deadline := time.Now().Add(readyLimit)
	// last describes the latest states for the failure message.
	var last string
	for time.Now().Before(deadline) {
		// list holds the current servers.
		var list []apiServer
		a.get(t, "/api/v1/servers", &list)
		// ready counts the acc- servers in Ready.
		ready := 0
		// states collects slug=state pairs.
		var states []string
		for _, s := range list {
			if slices.Contains(servers, s.Slug) {
				states = append(states, s.Slug+"="+s.Status.State)
				if s.Status.State == "Ready" {
					ready++
				}
			}
		}
		last = strings.Join(states, " ")
		if ready == len(servers) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("servers not Ready within %s: %s", readyLimit, last)
}

// statePath returns the state file path.
func statePath(t *testing.T) string {
	return envOrSkip(t, "SB_ACC_STATE")
}

// loadState reads the state that TestAcceptanceSetup saved.
func loadState(t *testing.T) state {
	t.Helper()
	// raw is the state file content.
	raw, err := os.ReadFile(statePath(t))
	if err != nil {
		t.Fatalf("read state = %v", err)
	}
	// st is the decoded state.
	var st state
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatalf("decode state = %v", err)
	}
	return st
}

// TestAcceptanceSetup creates the secret, the three servers, the profile, and the two clients,
// saves the client tokens, and waits until all servers are Ready.
func TestAcceptanceSetup(t *testing.T) {
	// a is the logged-in admin client.
	a := newAdmin(t)
	// image is the echo fixture image that the container servers run.
	image := envOrSkip(t, "SB_ACC_ECHO_IMAGE")
	// remoteURL is the remote echo server URL as the gateway sees it.
	remoteURL := envOrSkip(t, "SB_ACC_REMOTE_URL")
	// st collects the state to save.
	var st state

	// secret is the created secret.
	var secret struct {
		// ID is the secret ID.
		ID string `json:"id"`
	}
	a.create(t, "/api/v1/secrets", map[string]string{"name": "acc-secret", "value": secretValue}, &secret)

	// httpArgs starts the echo fixture in HTTP mode.
	httpArgs := []string{"-transport", "http", "-addr", ":8080", "-path", "/mcp"}
	// specs maps each slug to its server spec.
	specs := map[string]map[string]any{
		"acc-stdio": {"kind": "container-stdio", "env": []map[string]string{{"name": "ECHO_TOKEN", "secretId": secret.ID}},
			// acc-stdio speaks only the legacy protocol, so A9 also covers a legacy upstream.
			"container": map[string]any{"image": image, "args": []string{"-transport", "stdio", "-era", "legacy"}}},
		"acc-http": {"kind": "container-http", "env": []map[string]string{},
			"container": map[string]any{"image": image, "args": httpArgs, "port": 8080, "path": "/mcp"}},
		"acc-remote": {"kind": "remote", "env": []map[string]string{},
			"remote": map[string]any{"url": remoteURL, "transport": "auto", "headers": []map[string]string{}, "auth": map[string]string{"type": "none"}}},
	}
	// ids maps each slug to its server ID.
	ids := map[string]string{}
	for _, slug := range servers {
		// created is the created server.
		var created apiServer
		a.create(t, "/api/v1/servers", map[string]any{
			"slug": slug, "displayName": slug, "enabled": true, "profileIds": []string{}, "spec": specs[slug],
		}, &created)
		ids[slug] = created.ID
	}

	// profile is the created acc-limited profile.
	var profile struct {
		// ID is the profile ID.
		ID string `json:"id"`
	}
	a.create(t, "/api/v1/profiles", map[string]any{
		"name": "acc-limited", "rules": []map[string]string{{"kind": "tool", "serverId": ids["acc-http"], "toolName": "echo"}},
	}, &profile)

	// client is a created client with its token.
	type client struct {
		// ID is the client ID.
		ID string `json:"id"`
		// Token is the bearer token.
		Token string `json:"token"`
	}
	// full is client acc-full on the default profile.
	var full client
	a.create(t, "/api/v1/clients", map[string]string{"name": "acc-full", "profileId": "default"}, &full)
	// limited is client acc-limited on the limited profile.
	var limited client
	a.create(t, "/api/v1/clients", map[string]string{"name": "acc-limited", "profileId": profile.ID}, &limited)
	st = state{FullToken: full.Token, LimitedToken: limited.Token, LimitedID: limited.ID}
	// raw is the encoded state.
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatalf("marshal state = %v", err)
	}
	if err := os.WriteFile(statePath(t), raw, 0o600); err != nil {
		t.Fatalf("write state = %v", err)
	}

	a.waitReady(t)
}

// bearerTransport adds one Authorization header to every request.
type bearerTransport struct {
	// token is the client token.
	token string
}

// RoundTrip implements http.RoundTripper.
func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// dup carries the request with the bearer token.
	dup := r.Clone(r.Context())
	dup.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(dup)
}

// dial connects one MCP client session to /mcp; era is "modern" or "legacy".
func dial(t *testing.T, era, token string, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	// c is the MCP client.
	c := mcp.NewClient(&mcp.Implementation{Name: "acc-client", Version: "1.0"}, opts)
	// sessionOpts pins the legacy protocol version; modern uses the SDK default.
	var sessionOpts *mcp.ClientSessionOptions
	if era == "legacy" {
		sessionOpts = &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"}
	}
	// ctx bounds the connect.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// cs is the connected session.
	cs, err := c.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   strings.TrimRight(envOrSkip(t, "SB_ACC_URL"), "/") + "/mcp",
		HTTPClient: &http.Client{Transport: bearerTransport{token: token}},
	}, sessionOpts)
	if err != nil {
		t.Fatalf("%s Connect() = %v", era, err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// toolNames lists the tool names of a session in the order the gateway returns them.
func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	// ctx bounds the list.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// res is the list result.
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools() = %v", err)
	}
	// names collects the tool names.
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// callText calls one tool and returns the first text content; a call error or an isError result fails the test.
func callText(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	// ctx bounds the call.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// res is the call result.
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s) = %v", name, err)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("CallTool(%s) isError=%v content=%v", name, res.IsError, res.Content)
	}
	// text is the first content block.
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("CallTool(%s) content[0] = %T, want text", name, res.Content[0])
	}
	return text.Text
}

// TestAcceptanceA1A2 lists and calls all three upstream kinds in both client eras and checks the names.
func TestAcceptanceA1A2(t *testing.T) {
	// st holds the client tokens.
	st := loadState(t)
	for _, era := range []string{"modern", "legacy"} {
		t.Run(era, func(t *testing.T) {
			// cs is the acc-full session.
			cs := dial(t, era, st.FullToken, nil)
			// first and second are two list results; the order must match.
			first, second := toolNames(t, cs), toolNames(t, cs)
			if !slices.Equal(first, second) {
				t.Fatalf("list order differs: %v vs %v", first, second)
			}
			// seen detects duplicate names.
			seen := map[string]bool{}
			for _, name := range first {
				if seen[name] {
					t.Fatalf("duplicate tool name %q in %v", name, first)
				}
				seen[name] = true
			}
			for _, slug := range servers {
				// want is the exposed echo tool name of this server.
				want := slug + "__echo"
				if !seen[want] {
					t.Fatalf("tool %q missing in %v", want, first)
				}
				// message is unique per era and server.
				message := "hello-" + era + "-" + slug
				if got := callText(t, cs, want, map[string]any{"text": message}); got != message {
					t.Fatalf("%s echo = %q, want %q", want, got, message)
				}
			}
			// every exposed name carries a server prefix.
			for _, name := range first {
				if !strings.Contains(name, "__") {
					t.Fatalf("tool name %q has no server prefix", name)
				}
			}
		})
	}
}

// TestAcceptanceA4 checks that no API response and no database file holds the secret value.
func TestAcceptanceA4(t *testing.T) {
	// a is the logged-in admin client.
	a := newAdmin(t)
	// dir holds copies of the database files.
	dir := envOrSkip(t, "SB_ACC_DB_DIR")
	// bodies collects the API response bodies.
	var bodies [][]byte
	bodies = append(bodies, a.get(t, "/api/v1/secrets", nil))
	// list holds the servers.
	var list []apiServer
	bodies = append(bodies, a.get(t, "/api/v1/servers", &list))
	// detailed counts the acc- servers that were fetched one by one.
	detailed := 0
	for _, s := range list {
		if slices.Contains(servers, s.Slug) {
			bodies = append(bodies, a.get(t, "/api/v1/servers/"+s.ID, nil))
			detailed++
		}
	}
	if detailed != len(servers) {
		t.Fatalf("fetched %d acc- servers, want %d", detailed, len(servers))
	}
	// secrets is the secrets response that must name the secret but not its value.
	if !bytes.Contains(bodies[0], []byte("acc-secret")) {
		t.Fatalf("secrets response lacks the secret name: %s", bodies[0])
	}
	for _, body := range bodies {
		if bytes.Contains(body, []byte(secretValue)) {
			t.Fatalf("API response holds the secret value: %s", body)
		}
	}
	// files are the copied database files.
	files, err := filepath.Glob(filepath.Join(dir, "signalbox.db*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no database files in %s (err %v)", dir, err)
	}
	// sawServer is true when the files hold the server rows, so the search covers real data.
	sawServer := false
	for _, file := range files {
		// data is the file content.
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s = %v", file, err)
		}
		if bytes.Contains(data, []byte(secretValue)) {
			t.Fatalf("%s holds the secret value in plaintext", file)
		}
		sawServer = sawServer || bytes.Contains(data, []byte("acc-stdio"))
	}
	if !sawServer {
		t.Fatalf("database files in %s do not hold the acc- servers; the copy is stale or incomplete", dir)
	}
}

// TestAcceptanceA6 checks that acc-limited sees one tool, a call outside the profile fails, and the
// call is recorded as denied.
func TestAcceptanceA6(t *testing.T) {
	// st holds the client tokens and IDs.
	st := loadState(t)
	// cs is the acc-limited session.
	cs := dial(t, "modern", st.LimitedToken, nil)
	if got := toolNames(t, cs); !slices.Equal(got, []string{"acc-http__echo"}) {
		t.Fatalf("limited tools = %v, want [acc-http__echo]", got)
	}
	// res is the result of the call outside the profile.
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "acc-remote__echo", Arguments: map[string]any{"text": "x"}})
	if err == nil && (res == nil || !res.IsError) {
		t.Fatalf("call outside the profile succeeded: %+v", res)
	}
	// a is the logged-in admin client.
	a := newAdmin(t)
	// deadline ends the poll.
	deadline := time.Now().Add(5 * time.Second)
	// names holds the denied call names of the last poll.
	var names []string
	for {
		// page is the call list.
		var page struct {
			// Items are the call records.
			Items []struct {
				// Name is the exposed tool name.
				Name string `json:"name"`
			} `json:"items"`
		}
		a.get(t, "/api/v1/calls?outcome=denied&clientId="+st.LimitedID, &page)
		names = nil
		for _, item := range page.Items {
			names = append(names, item.Name)
		}
		if slices.Equal(names, []string{"acc-remote__echo"}) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("denied calls = %v, want [acc-remote__echo]", names)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestAcceptanceA9 completes an elicitation call through both client eras against a modern
// upstream (acc-http, MRTR pass-through) and a legacy upstream (acc-stdio, elicitation/create
// bridged to MRTR).
func TestAcceptanceA9(t *testing.T) {
	// st holds the client tokens.
	st := loadState(t)
	for _, era := range []string{"modern", "legacy"} {
		for _, slug := range []string{"acc-http", "acc-stdio"} {
			t.Run(era+"/"+slug, func(t *testing.T) {
				// cs answers the elicitation with the name Ada.
				cs := dial(t, era, st.FullToken, &mcp.ClientOptions{
					ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
						return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"name": "Ada"}}, nil
					},
				})
				if got := callText(t, cs, slug+"__ask_name", map[string]any{}); got != "Hello Ada" {
					t.Fatalf("%s %s ask_name = %q, want Hello Ada", era, slug, got)
				}
			})
		}
	}
}

// TestAcceptanceA7 runs after the script restarted the gateway: the servers return to Ready and
// serve calls again. The script checks the orphan removal with the docker CLI.
func TestAcceptanceA7(t *testing.T) {
	// st holds the client tokens.
	st := loadState(t)
	// a is the logged-in admin client.
	a := newAdmin(t)
	a.waitReady(t)
	// cs is a modern acc-full session.
	cs := dial(t, "modern", st.FullToken, nil)
	for _, slug := range servers {
		// message is unique per server.
		message := fmt.Sprintf("restart-%s", slug)
		if got := callText(t, cs, slug+"__echo", map[string]any{"text": message}); got != message {
			t.Fatalf("%s echo after restart = %q, want %q", slug, got, message)
		}
	}
}
