// Command mrtr is M0 spike 3. It checks MRTR pass-through from TDS section
// 5.2.5 with go-sdk v1.9.0: a modern upstream asks for input, the gateway
// passes the input request through with a wrapped HMAC requestState, and
// modern and legacy downstream clients complete the call. It also checks the
// per-request clientCapabilities override toward the upstream.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// failures counts failed checks.
var failures int

// check prints one result line and counts failures.
func check(name string, ok bool, detail string) {
	status := "PASS"
	if !ok {
		status = "FAIL"
		failures++
	}
	fmt.Printf("%s  %-48s %s\n", status, name, detail)
}

// hmacKey is the spike HMAC key. The gateway derives it from the master key.
var hmacKey = []byte("spike-key-0123456789abcdef012345")

// state is the payload that the gateway wraps into requestState.
type state struct {
	// V is the format version.
	V int `json:"v"`
	// Sid is the upstream server ID.
	Sid string `json:"sid"`
	// Cid is the downstream client ID.
	Cid string `json:"cid"`
	// M is the method.
	M string `json:"m"`
	// N is the exposed name.
	N string `json:"n"`
	// Rs is the upstream requestState.
	Rs string `json:"rs"`
	// Exp is the expiry in Unix seconds.
	Exp int64 `json:"exp"`
}

// seal encodes s as base64url JSON plus an HMAC-SHA256 tag.
func seal(s state) string {
	b, _ := json.Marshal(s)
	p := base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, hmacKey)
	m.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// open verifies the tag and the bindings and returns the payload.
func open(tok, cid, method, name string) (state, error) {
	var s state
	p, tag, ok := strings.Cut(tok, ".")
	if !ok {
		return s, errors.New("malformed requestState")
	}
	m := hmac.New(sha256.New, hmacKey)
	m.Write([]byte(p))
	want := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	if !hmac.Equal([]byte(tag), []byte(want)) {
		return s, errors.New("bad requestState tag")
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil || json.Unmarshal(b, &s) != nil {
		return s, errors.New("bad requestState payload")
	}
	if s.Cid != cid || s.M != method || s.N != name || time.Now().Unix() > s.Exp {
		return s, errors.New("requestState binding mismatch or expired")
	}
	return s, nil
}

// upstreamSawCaps records the elicitation capability that the upstream saw on each first call.
var upstreamSawCaps []bool

// newUpstream builds a modern upstream with one tool that asks for a name.
func newUpstream() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "1"}, nil)
	s.AddTool(&mcp.Tool{Name: "greet", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if len(req.Params.InputResponses) == 0 {
				// caps is the per-request client capability set.
				caps := req.ClientCapabilities()
				hasElicit := caps != nil && caps.Elicitation != nil
				upstreamSawCaps = append(upstreamSawCaps, hasElicit)
				if !hasElicit {
					return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "fallback: no elicitation"}}}, nil
				}
				return &mcp.CallToolResult{
					InputRequests: mcp.InputRequestMap{"user_name": &mcp.ElicitParams{
						Message: "What's your name?",
						RequestedSchema: &jsonschema.Schema{Type: "object",
							Properties: map[string]*jsonschema.Schema{"name": {Type: "string"}}},
					}},
					RequestState: "upstream-step-1",
				}, nil
			}
			if req.Params.RequestState != "upstream-step-1" {
				return nil, fmt.Errorf("upstream got requestState %q", req.Params.RequestState)
			}
			// er is the elicitation answer.
			er, _ := req.Params.InputResponses["user_name"].(*mcp.ElicitResult)
			if er == nil {
				return nil, errors.New("missing user_name response")
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("Hello %v", er.Content["name"])}}}, nil
		})
	return s
}

// newGateway builds one profile server whose tool forwards to the upstream session.
func newGateway(up *mcp.ClientSession) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "signalbox", Version: "spike"}, nil)
	s.AddTool(&mcp.Tool{Name: "up__greet", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			// cid stands in for the authenticated client ID.
			cid := "client-1"
			// upState is the upstream requestState from the wrapped state.
			upState := ""
			if req.Params.RequestState != "" {
				st, err := open(req.Params.RequestState, cid, "tools/call", "up__greet")
				if err != nil {
					return nil, err
				}
				upState = st.Rs
			}
			// meta overrides the clientCapabilities that the SDK client adds.
			meta := mcp.Meta{}
			if caps := req.ClientCapabilities(); caps != nil {
				meta[mcp.MetaKeyClientCapabilities] = caps
			} else {
				meta[mcp.MetaKeyClientCapabilities] = &mcp.ClientCapabilities{}
			}
			res, err := up.CallTool(ctx, &mcp.CallToolParams{
				Meta: meta, Name: "greet", Arguments: req.Params.Arguments,
				InputResponses: req.Params.InputResponses, RequestState: upState,
			})
			if err != nil {
				return nil, err
			}
			if res.NeedsInput() {
				return &mcp.CallToolResult{
					InputRequests: res.InputRequests,
					RequestState: seal(state{V: 1, Sid: "up", Cid: cid, M: "tools/call", N: "up__greet",
						Rs: res.RequestState, Exp: time.Now().Add(10 * time.Minute).Unix()}),
				}, nil
			}
			return res, nil
		})
	return s
}

// main runs the checks.
func main() {
	// ctx bounds the spike.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	upSrv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return newUpstream() },
		&mcp.StreamableHTTPOptions{Stateless: true}))
	defer upSrv.Close()

	// upClient is the gateway's upstream client with automatic MRTR off.
	upClient := mcp.NewClient(&mcp.Implementation{Name: "signalbox", Version: "spike"},
		&mcp.ClientOptions{MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true}})
	up, err := upClient.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: upSrv.URL}, nil)
	if err != nil {
		fmt.Println("FAIL upstream connect:", err)
		os.Exit(1)
	}
	check("upstream connects modern", up.InitializeResult().ProtocolVersion == "2026-07-28", up.InitializeResult().ProtocolVersion)

	gw := newGateway(up)
	modernH := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return gw }, &mcp.StreamableHTTPOptions{Stateless: true})
	legacyH := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return gw }, nil)
	gwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("MCP-Protocol-Version") >= "2026-07-28" {
			modernH.ServeHTTP(w, r)
			return
		}
		legacyH.ServeHTTP(w, r)
	}))
	defer gwSrv.Close()

	// answer is the elicitation handler of the downstream user.
	answer := func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"name": "Ada"}}, nil
	}
	for _, era := range []string{"", "2025-11-25"} {
		label := map[string]string{"": "modern", "2025-11-25": "legacy"}[era]
		c := mcp.NewClient(&mcp.Implementation{Name: label, Version: "1"}, &mcp.ClientOptions{ElicitationHandler: answer})
		cs, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: gwSrv.URL}, &mcp.ClientSessionOptions{ProtocolVersion: era})
		if err != nil {
			check(label+" downstream connects", false, err.Error())
			continue
		}
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "up__greet"})
		got := ""
		if err == nil && len(res.Content) > 0 {
			got = res.Content[0].(*mcp.TextContent).Text
		}
		check(label+" downstream completes MRTR call", got == "Hello Ada", fmt.Sprintf("%q %s", got, errS(err)))
		_ = cs.Close()
	}

	// A modern client without elicitation: the upstream must see no elicitation capability.
	c := mcp.NewClient(&mcp.Implementation{Name: "no-elicit", Version: "1"}, nil)
	cs, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: gwSrv.URL}, nil)
	if err == nil {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "up__greet"})
		got := ""
		if err == nil && len(res.Content) > 0 {
			got = res.Content[0].(*mcp.TextContent).Text
		}
		check("no-elicitation client: upstream uses fallback", got == "fallback: no elicitation", fmt.Sprintf("%q %s", got, errS(err)))
		_ = cs.Close()
	}
	check("upstream saw caps per client", fmt.Sprint(upstreamSawCaps) == "[true true false]", fmt.Sprint(upstreamSawCaps))

	// Manual modern client: get the raw input-required result, then tamper with the state.
	mc := mcp.NewClient(&mcp.Implementation{Name: "manual", Version: "1"},
		&mcp.ClientOptions{ElicitationHandler: answer, MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true}})
	ms, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: gwSrv.URL}, nil)
	if err == nil {
		first, err := ms.CallTool(ctx, &mcp.CallToolParams{Name: "up__greet"})
		ok := err == nil && first.NeedsInput() && strings.Contains(first.RequestState, ".")
		check("downstream sees wrapped requestState", ok, firstN(fmt.Sprint(first.RequestState), 40))
		if ok {
			resp := mcp.InputResponseMap{"user_name": &mcp.ElicitResult{Action: "accept", Content: map[string]any{"name": "Eve"}}}
			bad := first.RequestState[:len(first.RequestState)-2] + "xx"
			_, err := ms.CallTool(ctx, &mcp.CallToolParams{Name: "up__greet", InputResponses: resp, RequestState: bad})
			check("tampered requestState is rejected", err != nil, firstN(errS(err), 80))
			_, err = ms.CallTool(ctx, &mcp.CallToolParams{Name: "other", InputResponses: resp, RequestState: first.RequestState})
			check("state replay on another tool is rejected", err != nil, firstN(errS(err), 80))
			good, err := ms.CallTool(ctx, &mcp.CallToolParams{Name: "up__greet", InputResponses: resp, RequestState: first.RequestState})
			got := ""
			if err == nil && len(good.Content) > 0 {
				got = good.Content[0].(*mcp.TextContent).Text
			}
			check("manual retry with valid state completes", got == "Hello Eve", fmt.Sprintf("%q %s", got, errS(err)))
		}
		_ = ms.Close()
	}
	if failures > 0 {
		fmt.Printf("\n%d check(s) failed\n", failures)
		os.Exit(1)
	}
	fmt.Println("\nall checks passed")
}

// errS formats an error.
func errS(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// firstN caps s at n characters.
func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
