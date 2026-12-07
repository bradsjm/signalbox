// Command load is the load smoke test of scripts/acceptance.sh. It opens 100 modern MCP client
// sessions to the gateway, runs echo calls against the three upstream kinds, measures the
// gateway overhead against a direct connection to the remote echo server, and checks that the
// call log recorded every gateway call.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxOverhead is the p95 overhead limit of the gateway in milliseconds.
const maxOverhead = 20.0

// recordLimit bounds the wait for the call log to catch up.
const recordLimit = 10 * time.Second

// bearerTransport adds one Authorization header to every request; an empty token adds none.
type bearerTransport struct {
	// base sends the request.
	base http.RoundTripper
	// token is the client token.
	token string
}

// RoundTrip implements http.RoundTripper.
func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// dup carries the request with the bearer token.
	dup := r.Clone(r.Context())
	if b.token != "" {
		dup.Header.Set("Authorization", "Bearer "+b.token)
	}
	return b.base.RoundTrip(dup)
}

// main runs the three call batches, compares the latencies, and checks the call log.
func main() {
	// url is the gateway /mcp URL.
	url := flag.String("url", "", "gateway /mcp URL")
	// token is the bearer token of client acc-full.
	token := flag.String("token", "", "bearer token of the client acc-full")
	// direct is the URL of the remote echo server, without the gateway.
	direct := flag.String("direct", "", "direct URL of the remote echo server")
	// calls is the number of calls per batch.
	calls := flag.Int("calls", 300, "calls per batch")
	// concurrency is the number of sessions and parallel calls.
	concurrency := flag.Int("concurrency", 100, "sessions and parallel calls")
	flag.Parse()
	if *url == "" || *token == "" || *direct == "" {
		fmt.Fprintln(os.Stderr, "load: -url, -token, and -direct are required")
		os.Exit(2)
	}
	// code is the exit code.
	code, err := run(*url, *token, *direct, *calls, *concurrency)
	if err != nil {
		fmt.Fprintln(os.Stderr, "load:", err)
		code = 1
	}
	os.Exit(code)
}

// run executes the batches and returns the exit code: 1 for a failed call, a missing record, or an
// overhead at or above the limit.
func run(url, token, direct string, calls, concurrency int) (int, error) {
	// ctx bounds the whole run.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	// admin reads the call summary.
	admin, err := newAdmin(strings.TrimSuffix(url, "/mcp"))
	if err != nil {
		return 1, err
	}
	// before is the acc-full call count before the batches.
	before, err := admin.fullCount()
	if err != nil {
		return 1, err
	}
	// gateway holds the sessions to the gateway.
	gateway, err := connect(ctx, url, token, concurrency)
	if err != nil {
		return 1, err
	}
	// remote holds the sessions to the remote echo server.
	remote, err := connect(ctx, direct, "", concurrency)
	if err != nil {
		return 1, err
	}
	// tools spreads batch 1 evenly over the three upstream kinds.
	tools := []string{"acc-stdio__echo", "acc-http__echo", "acc-remote__echo"}
	// failed counts calls that errored or returned another text.
	failed := 0
	// n counts the gateway calls.
	n := 0
	// batch1 calls the three kinds through the gateway.
	_, f := batch(ctx, gateway, calls, "mixed", func(i int) string { return tools[i%len(tools)] })
	failed, n = failed+f, n+calls
	// directTimes holds the latencies of the direct calls.
	directTimes, f := batch(ctx, remote, calls, "direct", func(int) string { return "echo" })
	failed += f
	// gatewayTimes holds the latencies of the remote calls through the gateway.
	gatewayTimes, f := batch(ctx, gateway, calls, "remote", func(int) string { return "acc-remote__echo" })
	failed, n = failed+f, n+calls

	// deadline ends the wait for the call log.
	deadline := time.Now().Add(recordLimit)
	// grown is the count growth of acc-full.
	grown := int64(0)
	for {
		// after is the current acc-full count.
		after, err := admin.fullCount()
		if err != nil {
			return 1, err
		}
		grown = after - before
		if grown >= int64(n) || time.Now().After(deadline) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	// missing is the number of calls without a record.
	missing := max(int64(n)-grown, 0)
	// pDirect and pGateway are the p95 latencies in milliseconds.
	pDirect, pGateway := p95(directTimes), p95(gatewayTimes)
	overhead := pGateway - pDirect
	fmt.Printf("calls=%d lost=%d p95_direct_ms=%.0f p95_gateway_ms=%.0f overhead_p95_ms=%.0f\n",
		n, int64(failed)+missing, pDirect, pGateway, overhead)
	if failed > 0 || grown != int64(n) || overhead >= maxOverhead {
		fmt.Fprintf(os.Stderr, "load: failed=%d recorded=%d want=%d overhead=%.1f limit=%.0f\n", failed, grown, n, overhead, maxOverhead)
		return 1, nil
	}
	return 0, nil
}

// connect opens count modern client sessions to one MCP endpoint.
func connect(ctx context.Context, endpoint, token string, count int) ([]*mcp.ClientSession, error) {
	// sessions collects the open sessions.
	sessions := make([]*mcp.ClientSession, count)
	// errs collects connect errors per session.
	errs := make([]error, count)
	// base keeps one idle connection per session, so the calls measure the gateway and not
	// connection setup on the published port.
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.MaxIdleConns = count
	base.MaxIdleConnsPerHost = count
	// wg waits for all connects.
	var wg sync.WaitGroup
	for i := range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// c is the MCP client.
			c := mcp.NewClient(&mcp.Implementation{Name: "acc-load", Version: "1.0"}, nil)
			sessions[i], errs[i] = c.Connect(ctx, &mcp.StreamableClientTransport{
				Endpoint:   endpoint,
				HTTPClient: &http.Client{Transport: bearerTransport{base: base, token: token}},
			}, nil)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("connect %s: %w", endpoint, err)
		}
	}
	return sessions, nil
}

// batch runs calls echo calls with one worker per session and returns the latencies in
// milliseconds and the number of failed calls. Call i uses the tool pick(i) and a unique message.
func batch(ctx context.Context, sessions []*mcp.ClientSession, calls int, label string, pick func(int) string) ([]float64, int) {
	// times holds the latency of each call, negative for a failed call.
	times := make([]float64, calls)
	// wg waits for all workers.
	var wg sync.WaitGroup
	for w := range sessions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// i walks the calls of worker w: w, w+len, w+2len, and so on.
			for i := w; i < calls; i += len(sessions) {
				// message is unique per batch and call.
				message := fmt.Sprintf("%s-%d", label, i)
				// start is the call start time.
				start := time.Now()
				// res is the call result.
				res, err := sessions[w].CallTool(ctx, &mcp.CallToolParams{Name: pick(i), Arguments: map[string]any{"text": message}})
				// elapsed is the call duration in milliseconds.
				elapsed := float64(time.Since(start)) / float64(time.Millisecond)
				if err != nil || res.IsError || len(res.Content) == 0 {
					times[i] = -1
					continue
				}
				// text is the first content block.
				text, ok := res.Content[0].(*mcp.TextContent)
				if !ok || text.Text != message {
					times[i] = -1
					continue
				}
				times[i] = elapsed
			}
		}()
	}
	wg.Wait()
	// ok holds the latencies of the successful calls.
	var ok []float64
	for _, v := range times {
		if v >= 0 {
			ok = append(ok, v)
		}
	}
	return ok, calls - len(ok)
}

// p95 returns the 95th percentile of values by the nearest-rank method; empty input gives 0.
func p95(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	// sorted is an ordered copy.
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	// rank is the 1-based nearest rank.
	rank := (len(sorted)*95 + 99) / 100
	return sorted[rank-1]
}

// adminClient reads the admin API with a session cookie.
type adminClient struct {
	// base is the gateway base URL.
	base string
	// http carries the cookie jar.
	http *http.Client
	// clientID is the ID of client acc-full.
	clientID string
}

// newAdmin logs in with SB_ACC_ADMIN_PASSWORD and finds the ID of client acc-full.
func newAdmin(base string) (*adminClient, error) {
	// jar keeps the session cookie.
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	// a is the client under construction.
	a := &adminClient{base: base, http: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	// login is the login payload.
	login, _ := json.Marshal(map[string]string{"password": os.Getenv("SB_ACC_ADMIN_PASSWORD")})
	if _, err := a.request(http.MethodPost, "/api/v1/auth/login", login); err != nil {
		return nil, err
	}
	// body is the client list.
	body, err := a.request(http.MethodGet, "/api/v1/clients", nil)
	if err != nil {
		return nil, err
	}
	// clients is the decoded client list.
	var clients []struct {
		// ID is the client ID.
		ID string `json:"id"`
		// Name is the client name.
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &clients); err != nil {
		return nil, err
	}
	for _, c := range clients {
		if c.Name == "acc-full" {
			a.clientID = c.ID
		}
	}
	if a.clientID == "" {
		return nil, fmt.Errorf("client acc-full not found")
	}
	return a, nil
}

// request sends one admin request and returns the body; a status of 300 or more is an error.
func (a *adminClient) request(method, path string, payload []byte) ([]byte, error) {
	// req is the request to send.
	req, err := http.NewRequest(method, a.base+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// resp is the response.
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// body is the response body.
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s status %d: %s", method, path, resp.StatusCode, body)
	}
	return body, nil
}

// fullCount returns the number of calls of client acc-full in the one-hour summary.
func (a *adminClient) fullCount() (int64, error) {
	// body is the summary response.
	body, err := a.request(http.MethodGet, "/api/v1/calls/summary?window=1h&groupBy=client", nil)
	if err != nil {
		return 0, err
	}
	// summary is the decoded summary.
	var summary struct {
		// Items are the per-client rows.
		Items []struct {
			// ClientID is the row client.
			ClientID string `json:"clientId"`
			// Calls is the call count.
			Calls int64 `json:"calls"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &summary); err != nil {
		return 0, err
	}
	for _, item := range summary.Items {
		if item.ClientID == a.clientID {
			return item.Calls, nil
		}
	}
	return 0, nil
}
