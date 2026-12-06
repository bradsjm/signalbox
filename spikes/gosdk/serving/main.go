// Command serving is M0 spike 2. It builds the Signalbox downstream design
// from TDS section 5.2 with go-sdk v1.9.0 and checks it with real modern and
// legacy clients over HTTP: era routing, bearer auth, one mcp.Server per
// profile, list_changed delivery, session binding, cancellation, sync cost,
// and bad-schema handling.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// failures counts failed checks; main exits non-zero when it is not zero.
var failures int

// check prints one result line and counts failures.
func check(name string, ok bool, detail string) {
	status := "PASS"
	if !ok {
		status = "FAIL"
		failures++
	}
	fmt.Printf("%s  %-44s %s\n", status, name, detail)
}

// gateway is the minimal downstream side of the design.
type gateway struct {
	// servers maps a profile name to its profile server.
	servers map[string]*mcp.Server
	// tokens maps a bearer token to a client ID.
	tokens map[string]string
	// mu guards profileOf.
	mu sync.Mutex
	// profileOf maps a client ID to its profile name.
	profileOf map[string]string
	// sessionClient maps a legacy session ID to its client ID.
	sessionClient sync.Map
	// cancelled counts slow-tool handlers that saw context cancellation.
	cancelled atomic.Int32
}

// newGateway builds two profile servers and two clients.
func newGateway() *gateway {
	g := &gateway{
		servers:   map[string]*mcp.Server{},
		tokens:    map[string]string{"tokA": "clientA", "tokB": "clientB"},
		profileOf: map[string]string{"clientA": "A", "clientB": "B"},
	}
	for _, p := range []string{"A", "B"} {
		// s is the profile server for profile p.
		s := mcp.NewServer(&mcp.Implementation{Name: "signalbox", Version: "spike"}, nil)
		// track records which client owns each session, for session closing.
		s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
			return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
				if ex := req.GetExtra(); ex != nil && ex.TokenInfo != nil && req.GetSession() != nil {
					if id := req.GetSession().ID(); id != "" {
						g.sessionClient.Store(id, ex.TokenInfo.UserID)
					}
				}
				return next(ctx, method, req)
			}
		})
		s.AddTool(&mcp.Tool{Name: strings.ToLower(p) + "__echo", InputSchema: json.RawMessage(`{"type":"object"}`)}, echo)
		s.AddTool(&mcp.Tool{Name: strings.ToLower(p) + "__slow", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				select {
				case <-ctx.Done():
					g.cancelled.Add(1)
					return nil, ctx.Err()
				case <-time.After(5 * time.Second):
					return text("slow done"), nil
				}
			})
		g.servers[p] = s
	}
	return g
}

// echo is a raw tool handler that returns its arguments.
func echo(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return text("echo " + string(req.Params.Arguments)), nil
}

// text builds a text tool result.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// getServer returns the profile server of the authenticated client.
func (g *gateway) getServer(r *http.Request) *mcp.Server {
	ti := auth.TokenInfoFromContext(r.Context())
	if ti == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.servers[g.profileOf[ti.UserID]]
}

// handler builds /mcp: auth, then the era router, then one of two handlers.
func (g *gateway) handler(propagate bool, allowNoExp bool) http.Handler {
	// modern serves 2026-07-28 without sessions.
	modern := mcp.NewStreamableHTTPHandler(g.getServer, &mcp.StreamableHTTPOptions{
		Stateless: true, PropagateRequestCancellation: propagate,
	})
	// legacy serves 2025-11-25 and earlier with sessions.
	legacy := mcp.NewStreamableHTTPHandler(g.getServer, &mcp.StreamableHTTPOptions{SessionTimeout: 30 * time.Minute})
	// router picks the handler from the MCP-Protocol-Version header.
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("MCP-Protocol-Version") >= "2026-07-28" {
			modern.ServeHTTP(w, r)
			return
		}
		legacy.ServeHTTP(w, r)
	})
	// verifier looks up static client tokens.
	verifier := func(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		id, ok := g.tokens[token]
		if !ok {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{UserID: id}, nil
	}
	return auth.RequireBearerToken(verifier, &auth.RequireBearerTokenOptions{AllowMissingExpiration: allowNoExp})(router)
}

// bearer adds an Authorization header to each request.
type bearer struct {
	// token is the client token.
	token string
}

// RoundTrip implements http.RoundTripper.
func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// connect opens a client session. version "" means modern-first.
func connect(ctx context.Context, url, token, version string, onChange func()) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "spike-client", Version: "1"}, &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) { onChange() },
	})
	return c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: bearer{token}}},
		&mcp.ClientSessionOptions{ProtocolVersion: version})
}

// toolNames lists the tool names of a session.
func toolNames(ctx context.Context, cs *mcp.ClientSession) []string {
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		return []string{"error: " + err.Error()}
	}
	// names collects the names.
	names := []string{}
	for _, t := range res.Tools {
		names = append(names, t.Name)
	}
	return names
}

// main runs all checks.
func main() {
	// ctx bounds the spike.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	g := newGateway()
	srv := httptest.NewServer(g.handler(true, true))
	defer srv.Close()
	url := srv.URL + "/mcp"

	// Notification counters for each client session.
	var nModernA, nLegacyA, nModernB, nLegacyB atomic.Int32
	modernA, err := connect(ctx, url, "tokA", "", func() { nModernA.Add(1) })
	check("modern client connects (server/discover)", err == nil, errStr(err))
	legacyA, err := connect(ctx, url, "tokA", "2025-11-25", func() { nLegacyA.Add(1) })
	check("legacy client connects (initialize)", err == nil, errStr(err))
	modernB, err := connect(ctx, url, "tokB", "", func() { nModernB.Add(1) })
	check("modern client B connects", err == nil, errStr(err))
	legacyB, err := connect(ctx, url, "tokB", "2025-11-25", func() { nLegacyB.Add(1) })
	check("legacy client B connects", err == nil, errStr(err))
	if failures > 0 {
		os.Exit(1)
	}
	check("modern era negotiated", modernA.InitializeResult().ProtocolVersion == "2026-07-28", modernA.InitializeResult().ProtocolVersion)
	check("legacy era negotiated", legacyA.InitializeResult().ProtocolVersion == "2025-11-25", legacyA.InitializeResult().ProtocolVersion)

	// Profile isolation: each client sees only its profile tools.
	check("modern A sees profile A tools", fmt.Sprint(toolNames(ctx, modernA)) == "[a__echo a__slow]", fmt.Sprint(toolNames(ctx, modernA)))
	check("legacy B sees profile B tools", fmt.Sprint(toolNames(ctx, legacyB)) == "[b__echo b__slow]", fmt.Sprint(toolNames(ctx, legacyB)))
	_, err = modernA.CallTool(ctx, &mcp.CallToolParams{Name: "b__echo"})
	check("modern A cannot call a profile B tool", err != nil, errStr(err))

	// list_changed: AddTool on profile A notifies only profile A sessions.
	time.Sleep(300 * time.Millisecond) // let the listen stream open
	g.servers["A"].AddTool(&mcp.Tool{Name: "a__new", InputSchema: json.RawMessage(`{"type":"object"}`)}, echo)
	time.Sleep(1500 * time.Millisecond)
	check("list_changed reaches modern A (listen)", nModernA.Load() > 0, fmt.Sprint(nModernA.Load()))
	check("list_changed reaches legacy A (GET stream)", nLegacyA.Load() > 0, fmt.Sprint(nLegacyA.Load()))
	check("no list_changed for profile B sessions", nModernB.Load() == 0 && nLegacyB.Load() == 0,
		fmt.Sprintf("modernB=%d legacyB=%d", nModernB.Load(), nLegacyB.Load()))
	check("modern A sees the new tool", strings.Contains(fmt.Sprint(toolNames(ctx, modernA)), "a__new"), "")

	// Session binding: client B cannot use client A's legacy session.
	code, _ := rawPost(url, "tokB", legacyA.ID(), "2025-11-25", `{"jsonrpc":"2.0","id":9,"method":"tools/list"}`)
	check("legacy session rejects another token", code == 403 || code == 404 || code == 401, fmt.Sprint("HTTP ", code))

	// Profile move: close client A's legacy sessions; the client must reconnect.
	g.mu.Lock()
	g.profileOf["clientA"] = "B"
	g.mu.Unlock()
	closed := 0
	for ss := range g.servers["A"].Sessions() {
		if v, ok := g.sessionClient.Load(ss.ID()); ok && v == "clientA" && ss.ID() != "" {
			_ = ss.Close()
			closed++
		}
	}
	_, err = legacyA.ListTools(ctx, nil)
	check("closed legacy session fails on next call", err != nil, fmt.Sprintf("closed=%d err=%s", closed, errStr(err)))
	check("modern A uses new profile at once", fmt.Sprint(toolNames(ctx, modernA)) == "[b__echo b__slow]", fmt.Sprint(toolNames(ctx, modernA)))
	legacyA2, err := connect(ctx, url, "tokA", "2025-11-25", func() {})
	check("legacy A reconnects to new profile", err == nil && fmt.Sprint(toolNames(ctx, legacyA2)) == "[b__echo b__slow]", errStr(err))

	// Cancellation with PropagateRequestCancellation true.
	before := g.cancelled.Load()
	cctx, ccancel := context.WithTimeout(ctx, 300*time.Millisecond)
	_, _ = modernB.CallTool(cctx, &mcp.CallToolParams{Name: "b__slow"})
	ccancel()
	time.Sleep(500 * time.Millisecond)
	check("modern cancel reaches handler (propagate=true)", g.cancelled.Load() > before, fmt.Sprint(g.cancelled.Load()-before))

	// Cancellation with the default (false), on a second gateway.
	g2 := newGateway()
	srv2 := httptest.NewServer(g2.handler(false, true))
	defer srv2.Close()
	m2, err := connect(ctx, srv2.URL+"/mcp", "tokB", "", func() {})
	if err == nil {
		cctx, ccancel := context.WithTimeout(ctx, 300*time.Millisecond)
		_, _ = m2.CallTool(cctx, &mcp.CallToolParams{Name: "b__slow"})
		ccancel()
		time.Sleep(500 * time.Millisecond)
		check("default propagate=false: handler not cancelled", g2.cancelled.Load() == 0, fmt.Sprint("cancelled=", g2.cancelled.Load()))
		_ = m2.Close()
	}

	// Token without expiry and the default auth options.
	srv3 := httptest.NewServer(newGateway().handler(true, false))
	defer srv3.Close()
	code, hdr := rawPost(srv3.URL+"/mcp", "tokA", "", "2026-07-28", discoverBody)
	check("AllowMissingExpiration=false rejects static token", code == 401, fmt.Sprintf("HTTP %d %s", code, hdr))
	code, hdr = rawPost(url, "", "", "2026-07-28", discoverBody)
	check("missing token: 401", code == 401, fmt.Sprintf("WWW-Authenticate=%q", hdr))
	code, hdr = rawPost(url, "bad", "", "2026-07-28", discoverBody)
	check("bad token: 401", code == 401, fmt.Sprintf("WWW-Authenticate=%q", hdr))

	// Sync cost: 500 tools into a fresh profile server, then list them.
	big := mcp.NewServer(&mcp.Implementation{Name: "signalbox", Version: "spike"}, nil)
	schema := json.RawMessage(`{"type":"object","properties":{"q":{"type":"string","description":"query text"},"limit":{"type":"integer"}},"required":["q"]}`)
	t0 := time.Now()
	for i := range 500 {
		big.AddTool(&mcp.Tool{Name: fmt.Sprintf("srv%02d__tool_%03d", i%20, i), Description: strings.Repeat("Does a thing. ", 10), InputSchema: schema}, echo)
	}
	syncDur := time.Since(t0)
	g.mu.Lock()
	g.servers["C"] = big
	g.profileOf["clientB"] = "C"
	g.mu.Unlock()
	t1 := time.Now()
	lres, err := modernB.ListTools(ctx, nil)
	listDur := time.Since(t1)
	n := 0
	if err == nil {
		n = len(lres.Tools)
	}
	check("500 tools: AddTool sync", syncDur < time.Second, syncDur.Round(time.Millisecond).String())
	check("500 tools: tools/list (modern, one page)", err == nil && n == 500 && lres.NextCursor == "",
		fmt.Sprintf("%s, %d tools, cursor=%q", listDur.Round(time.Millisecond), n, lres.NextCursor))

	// Bad upstream schema: AddTool panics; recover catches it.
	msg := tryAdd(big, &mcp.Tool{Name: "bad__tool", InputSchema: json.RawMessage(`{"type":"string"}`)})
	check("AddTool panics on non-object schema", msg != "", msg)
	msg = tryAdd(big, &mcp.Tool{Name: "bad__tool2", InputSchema: json.RawMessage(`{"type":"object"`)})
	check("AddTool panics on malformed schema JSON", msg != "", msg)

	for _, cs := range []*mcp.ClientSession{modernA, modernB, legacyB, legacyA2} {
		_ = cs.Close()
	}
	if failures > 0 {
		fmt.Printf("\n%d check(s) failed\n", failures)
		os.Exit(1)
	}
	fmt.Println("\nall checks passed")
}

// discoverBody is a modern server/discover request.
const discoverBody = `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"raw","version":"1"}}}}`

// rawPost sends one JSON-RPC POST and returns the status and the WWW-Authenticate header.
func rawPost(url, token, session, version, body string) (int, string) {
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", version)
	if strings.Contains(body, `"server/discover"`) {
		req.Header.Set("Mcp-Method", "server/discover")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, resp.Header.Get("WWW-Authenticate")
}

// tryAdd calls AddTool and returns the panic message, or "" when it does not panic.
func tryAdd(s *mcp.Server, t *mcp.Tool) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = firstN(fmt.Sprint(r), 90)
		}
	}()
	s.AddTool(t, echo)
	return ""
}

// errStr formats an error for a result line.
func errStr(err error) string {
	if err == nil {
		return ""
	}
	var e interface{ Unwrap() error }
	if errors.As(err, &e) {
		return firstN(err.Error(), 90)
	}
	return firstN(err.Error(), 90)
}

// firstN caps s at n characters.
func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
