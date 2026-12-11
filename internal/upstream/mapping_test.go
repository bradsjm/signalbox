// Contract: ServerSpec maps onto the docker container spec and remote HTTP
// transports exactly per TDS section 5.3.1, with secrets resolved through
// the resolver and a missing secret reported as NeedsConfig.
// Defect: a wrong image, command line, cache volume, or header would start
// a broken container or leak a request without auth.
// No stronger test covers this: docker unit tests cover the policy, not the
// ServerSpec mapping.
//
// Contract (npm install output): the npm runner installs the package with
// foreground scripts and stdout sent to stderr, then runs it, so an install
// script failure reaches the stderr tail and stdout carries only MCP.
// Defect: npx --silent hid a failed postinstall, and the user saw only EOF
// with "no stderr".
// No stronger test covers this: docker integration tests use echo-mcp
// images, not the npm runner.
//
// Contract (image variants): the full variant drops "-slim" from the runner
// image tag; slim or empty keeps it.
// Defect: a full selection that still starts the slim image keeps failing
// packages that need xz or git.
// No stronger test covers this: the same table-driven mapping test.
//
// Contract (runner images): the runner image table has exactly the runtime
// versions of the PackageSource.RuntimeVersion enum, each default is a version
// of its own ecosystem, and a runtime version selects its image.
// Defect: an enum value without a table row starts a container with an empty
// image; a row without an enum value can never be selected.
// No stronger test covers this: the OpenAPI enum comes from the struct tag,
// and nothing else compares it with the table.
//
// Contract (headerTransport): configured secret headers and the bearer token
// go only to the configured origin, never to a redirect target.
// Defect: a 307 redirect to another origin received Authorization and the
// custom secret header.
// No stronger test covers this: dial tests use stub transports and never
// follow a redirect.
package upstream

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// staticResolver returns literal values for known IDs and fails otherwise.
func staticResolver(ctx context.Context, id string) (string, error) {
	switch id {
	case "sec-bearer":
		return "bearer-token", nil
	case "sec-env":
		return "env-value", nil
	default:
		return "", errors.New("no such secret")
	}
}

// npmScript is the expected npm runner script, written out independently of
// the production constant.
const npmScript = `npm exec --yes --foreground-scripts --package="$0" -- true 1>&2 && exec npx --yes "$0" "$@"`

func TestMapToContainerKinds(t *testing.T) {
	// env holds resolved environment entries for the container kinds.
	env := []string{"PLAIN=yes"}
	// cases holds kind, spec, and the expected container fields.
	cases := []struct {
		// name identifies the kind under test.
		name string
		// spec is the validated ServerSpec.
		spec ServerSpec
		// wantImage is the expected container image.
		wantImage string
		// wantEntrypoint is the expected entrypoint override, nil for the image entrypoint.
		wantEntrypoint []string
		// wantCmd is the expected container command line.
		wantCmd []string
		// wantCache is the expected cache volume, empty for none.
		wantCache string
		// wantPort is the expected HTTP port.
		wantPort int
		// wantEnv holds expected KEY=value entries in order.
		wantEnv []string
	}{
		{
			name: "stdio",
			spec: ServerSpec{Kind: KindContainerStdio,
				Container: &ContainerSource{Image: "example.com/mcp:1", Command: []string{"/bin/run"}, Args: []string{"--x"}},
				Runtime:   &ContainerRuntime{CPUs: 2, MemoryMiB: 512, Network: NetworkFull}},
			wantImage:      "example.com/mcp:1",
			wantEntrypoint: []string{"/bin/run"},
			wantCmd:        []string{"--x"},
			wantEnv:        []string{"PLAIN=yes"},
		},
		{
			name: "stdio without command keeps the image entrypoint",
			spec: ServerSpec{Kind: KindContainerStdio,
				Container: &ContainerSource{Image: "example.com/mcp:1", Args: []string{"--x"}},
				Runtime:   &ContainerRuntime{CPUs: 2, MemoryMiB: 512, Network: NetworkFull}},
			wantImage: "example.com/mcp:1",
			wantCmd:   []string{"--x"},
		},
		{
			name: "http",
			spec: ServerSpec{Kind: KindContainerHTTP,
				Container: &ContainerSource{Image: "example.com/mcp:1", Port: 8080},
				Runtime:   &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "example.com/mcp:1",
			wantPort:  8080,
			wantEnv:   []string{"PLAIN=yes"},
		},
		{
			name: "npm",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemNPM, Name: "pkg", Version: "2.0.0", Args: []string{"--x"}},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "node:26-slim",
			wantCmd:   []string{"sh", "-c", npmScript, "pkg@2.0.0", "--x"},
			wantCache: "sb-cache-slug",
			wantEnv: []string{"PLAIN=yes", "HOME=/tmp",
				"NPM_CONFIG_CACHE=/cache/npm", "NPM_CONFIG_UPDATE_NOTIFIER=false"},
		},
		{
			name: "npm full image",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemNPM, Name: "pkg", RuntimeVersion: "node24", ImageVariant: ImageVariantFull},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "node:24",
			wantCmd:   []string{"sh", "-c", npmScript, "pkg"},
			wantCache: "sb-cache-slug",
		},
		{
			name: "npm explicit slim image",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemNPM, Name: "pkg", ImageVariant: ImageVariantSlim},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "node:26-slim",
			wantCache: "sb-cache-slug",
		},
		{
			name: "pypi full image",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemPyPI, Name: "pkg", ImageVariant: ImageVariantFull},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "ghcr.io/astral-sh/uv:python3.13-bookworm",
			wantCmd:   []string{"uvx", "pkg"},
			wantCache: "sb-cache-slug",
		},
		{
			name: "npm runtime version",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemNPM, Name: "pkg", RuntimeVersion: "node22"},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "node:22-slim",
			wantCmd:   []string{"sh", "-c", npmScript, "pkg"},
			wantCache: "sb-cache-slug",
		},
		{
			name: "pypi runtime version",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemPyPI, Name: "pkg", RuntimeVersion: "python3.10"},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "ghcr.io/astral-sh/uv:python3.10-bookworm-slim",
			wantCmd:   []string{"uvx", "pkg"},
			wantCache: "sb-cache-slug",
		},
		{
			name: "npm latest",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemNPM, Name: "pkg"},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "node:26-slim",
			wantCmd:   []string{"sh", "-c", npmScript, "pkg"},
			wantCache: "sb-cache-slug",
		},
		{
			name: "pypi latest has no pin",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemPyPI, Name: "pkg", Version: "Latest"},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "ghcr.io/astral-sh/uv:python3.13-bookworm-slim",
			wantCmd:   []string{"uvx", "pkg"},
			wantCache: "sb-cache-slug",
		},
		{
			name: "pypi empty version has no pin",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemPyPI, Name: "pkg"},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "ghcr.io/astral-sh/uv:python3.13-bookworm-slim",
			wantCmd:   []string{"uvx", "pkg"},
			wantCache: "sb-cache-slug",
		},
		{
			name: "pypi",
			spec: ServerSpec{Kind: KindPackage,
				Package: &PackageSource{Ecosystem: EcosystemPyPI, Name: "pkg", Version: "3.1.4"},
				Runtime: &ContainerRuntime{CPUs: 1, MemoryMiB: 1024, Network: NetworkFull}},
			wantImage: "ghcr.io/astral-sh/uv:python3.13-bookworm-slim",
			wantCmd:   []string{"uvx", "pkg==3.1.4"},
			wantCache: "sb-cache-slug",
			wantEnv: []string{"PLAIN=yes", "HOME=/tmp",
				"UV_CACHE_DIR=/cache/uv", "UV_TOOL_DIR=/cache/uv-tools", "UV_NO_PROGRESS=1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// got holds the mapped container spec.
			got := mapToContainer("slug", "1", tc.spec, env)
			if got.Image != tc.wantImage {
				t.Fatalf("Image = %q, want %q", got.Image, tc.wantImage)
			}
			if strings.Join(got.Entrypoint, " ") != strings.Join(tc.wantEntrypoint, " ") {
				t.Fatalf("Entrypoint = %q, want %q", got.Entrypoint, tc.wantEntrypoint)
			}
			if tc.wantCmd != nil && strings.Join(got.Cmd, " ") != strings.Join(tc.wantCmd, " ") {
				t.Fatalf("Cmd = %q, want %q", got.Cmd, tc.wantCmd)
			}
			if got.CacheVolume != tc.wantCache {
				t.Fatalf("CacheVolume = %q, want %q", got.CacheVolume, tc.wantCache)
			}
			if got.HTTPPort != tc.wantPort {
				t.Fatalf("HTTPPort = %d, want %d", got.HTTPPort, tc.wantPort)
			}
			if tc.wantEnv != nil && strings.Join(got.Env, "\n") != strings.Join(tc.wantEnv, "\n") {
				t.Fatalf("Env = %q, want %q", got.Env, tc.wantEnv)
			}
			if got.Slug != "slug" || got.Revision != "1" {
				t.Fatalf("Slug/Revision = %q/%q, want slug/1", got.Slug, got.Revision)
			}
		})
	}
}

func TestResolveEnvSecret(t *testing.T) {
	// ctx bounds the resolution.
	ctx := context.Background()
	// spec holds env with one literal and one secret reference.
	spec := []EnvVar{{Name: "A", Literal: "1"}, {Name: "B", SecretID: "sec-env"}}
	// got holds the resolved entries.
	got, err := resolveEnv(ctx, spec, staticResolver)
	if err != nil {
		t.Fatalf("resolveEnv() = %v, want nil", err)
	}
	if strings.Join(got, "\n") != "A=1\nB=env-value" {
		t.Fatalf("resolveEnv() = %q, want A=1 and B=env-value", got)
	}
	// missing holds env with an unknown secret.
	missing := []EnvVar{{Name: "B", SecretID: "no-such"}}
	// err holds the resolution outcome for the missing secret.
	_, err = resolveEnv(ctx, missing, staticResolver)
	// ncfg reports the NeedsConfig classification.
	var ncfg *errNeedsConfig
	if !errors.As(err, &ncfg) {
		t.Fatalf("resolveEnv() = %v, want *errNeedsConfig", err)
	}
}

func TestResolveHeaders(t *testing.T) {
	// ctx bounds the resolution.
	ctx := context.Background()
	// remote holds headers with a literal and a bearer secret.
	remote := &RemoteSource{
		URL: "https://mcp.example.com/mcp", Transport: TransportAuto,
		Headers: []HeaderVar{{Name: "X-Tenant", Literal: "t"}, {Name: "X-Key", SecretID: "sec-env"}},
		Auth:    RemoteAuth{Type: AuthTypeBearer, SecretID: "sec-bearer"},
	}
	// header holds the resolved headers; bearer holds the token value.
	header, bearer, err := resolveHeaders(ctx, remote, staticResolver)
	if err != nil {
		t.Fatalf("resolveHeaders() = %v, want nil", err)
	}
	if bearer != "bearer-token" {
		t.Fatalf("bearer = %q, want bearer-token", bearer)
	}
	if header.Get("X-Tenant") != "t" || header.Get("X-Key") != "env-value" {
		t.Fatalf("headers = %v, want X-Tenant t and X-Key env-value", header)
	}
	// rt holds the transport with the resolved credentials.
	rt := &headerTransport{header: header, bearer: bearer, origin: originKey(&url.URL{Scheme: "https", Host: "mcp.example.com"})}
	// req holds a request to an upstream endpoint.
	req, _ := http.NewRequest(http.MethodPost, "https://mcp.example.com/mcp", nil)
	// out holds the cloned request after RoundTrip preparation.
	out := req.Clone(req.Context())
	out.Header = make(http.Header)
	// Send through the transport with a stub base that records the request.
	var seen http.Header
	stub := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		seen = r.Header
		return &http.Response{StatusCode: 200, Header: make(http.Header)}, nil
	})
	rt.base = stub
	_, _ = rt.RoundTrip(out)
	if seen.Get("Authorization") != "Bearer bearer-token" {
		t.Fatalf("Authorization = %q, want Bearer bearer-token", seen.Get("Authorization"))
	}
	if seen.Get("X-Key") != "env-value" {
		t.Fatalf("X-Key = %q, want env-value", seen.Get("X-Key"))
	}
	// bad holds a remote with a missing bearer secret.
	bad := &RemoteSource{URL: "https://mcp.example.com/mcp", Transport: TransportAuto, Auth: RemoteAuth{Type: AuthTypeBearer, SecretID: "no-such"}}
	// err holds the resolution outcome for the missing secret.
	_, _, err = resolveHeaders(ctx, bad, staticResolver)
	// ncfg reports the NeedsConfig classification.
	var ncfg *errNeedsConfig
	if !errors.As(err, &ncfg) {
		t.Fatalf("resolveHeaders() = %v, want *errNeedsConfig", err)
	}
}

// errDiscoverBoom is the scripted non-timeout discovery failure.
var errDiscoverBoom = errors.New("boom: connection refused")

// TestDiscoverLoopReportsRealError prefers the last real discovery error
// over attempt timeouts when the readiness window expires, and surfaces
// the attempt timeout when every attempt timed out.
func TestDiscoverLoopReportsRealError(t *testing.T) {
	// connect fails twice with a real error, then hangs until cancelled.
	calls := 0
	connect := func(ctx context.Context) (*mcp.ClientSession, error) {
		calls++
		if calls <= 2 {
			return nil, errDiscoverBoom
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	// readyCtx bounds the window short for the test.
	readyCtx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	_, err := discoverLoop(context.Background(), readyCtx, "http://x/mcp", 2*time.Millisecond, time.Millisecond, nil, connect)
	if !errors.Is(err, errDiscoverBoom) {
		t.Fatalf("discoverLoop() = %v, want the real error", err)
	}
	// connectHangs always blocks until the attempt times out.
	connectHangs := func(ctx context.Context) (*mcp.ClientSession, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	// timeoutCtx bounds the all-timeout window.
	timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer timeoutCancel()
	_, err = discoverLoop(context.Background(), timeoutCtx, "http://x/mcp", 2*time.Millisecond, time.Millisecond, nil, connectHangs)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("discoverLoop() = %v, want the attempt timeout", err)
	}
}

// TestStderrTail keeps the last 50 lines capped at 4096 bytes.
func TestStderrTail(t *testing.T) {
	// lines holds 60 numbered lines; only the last 50 survive.
	var lines []string
	for i := range 60 {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	// want holds lines 10 through 59 joined.
	var want []string
	for i := 10; i < 60; i++ {
		want = append(want, fmt.Sprintf("line %d", i))
	}
	if got := stderrTail(lines); got != strings.Join(want, "\n") {
		t.Fatalf("stderrTail() has %d lines, want the last 50", len(strings.Split(got, "\n")))
	}
	// big holds one 5000-byte line; the tail keeps the last 4096 bytes.
	big := strings.Repeat("x", 5000)
	if got := stderrTail([]string{big}); len(got) != 4096 {
		t.Fatalf("len(stderrTail(big)) = %d, want 4096", len(got))
	}
	if got := stderrTail(nil); got != "no stderr" {
		t.Fatalf("stderrTail(nil) = %q, want no stderr", got)
	}
}

// roundTripperFunc adapts a function to http.RoundTripper.
type roundTripperFunc func(*http.Request) (*http.Response, error)

// RoundTrip calls the adapted function.
func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestDialFailureKeepsMultilineReason stores the full stderr tail in the
// status reason instead of only its first line.
func TestDialFailureKeepsMultilineReason(t *testing.T) {
	// fx holds the manager with a failing dial.
	fx := newTestFixture(t)
	fx.manager.dialFn = func(context.Context, serverRow, *supervisor) (dialResult, error) {
		fx.dials <- 1
		return dialResult{}, errors.New("upstream: connect \"x\": boom (stderr: line1\nline2\nline3)")
	}
	// ctx ends with the test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := fx.manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer func() {
		_ = fx.manager.Stop(context.Background())
	}()
	fx.waitDial(t)
	fx.waitState(t, StateFailed)
	// got holds the Failed status with the full stderr tail.
	got, ok := fx.manager.Status("s1")
	if !ok {
		t.Fatalf("Status(s1) missing")
	}
	for _, line := range []string{"line1", "line2", "line3"} {
		if !strings.Contains(got.Reason, line) {
			t.Fatalf("Status.Reason = %q, want it to contain %q", got.Reason, line)
		}
	}
}

// TestHeaderTransportSameOriginOnly sends secret headers and the bearer
// token only to the configured origin. Contract: they never leave it.
// Defect: a 307 redirect to another origin received the Authorization
// header and the custom secret header.
func TestHeaderTransportSameOriginOnly(t *testing.T) {
	// seen receives the headers of the request that reached the other origin.
	seen := make(chan http.Header, 1)
	// other records the request headers of the redirect target.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Clone()
	}))
	defer other.Close()
	// direct receives the headers of requests to the first server.
	direct := make(chan http.Header, 1)
	// first serves /direct itself and redirects /redirect to the other server.
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, other.URL+"/x", http.StatusTemporaryRedirect)
			return
		}
		direct <- r.Header.Clone()
	}))
	defer first.Close()
	// client sends through the transport bound to the first origin.
	client := &http.Client{Transport: &headerTransport{
		header: http.Header{"X-Secret": {"s3cret"}},
		bearer: "tok",
		origin: strings.ToLower(first.URL),
	}}
	// get sends one GET and drains the response.
	get := func(url string) {
		resp, err := client.Get(url)
		if err != nil {
			t.Fatalf("GET %s = %v, want nil", url, err)
		}
		_ = resp.Body.Close()
	}
	get(first.URL + "/direct")
	// got holds the headers the configured origin received.
	got := <-direct
	if got.Get("Authorization") != "Bearer tok" || got.Get("X-Secret") != "s3cret" {
		t.Fatalf("direct headers = %v, want Authorization and X-Secret", got)
	}
	get(first.URL + "/redirect")
	// leaked holds the headers the other origin received.
	leaked := <-seen
	if leaked.Get("Authorization") != "" || leaked.Get("X-Secret") != "" {
		t.Fatalf("redirect target headers = %v, want no Authorization and no X-Secret", leaked)
	}
}

func TestRunnerImagesMatchRuntimeVersionEnum(t *testing.T) {
	// tag holds the struct field of the runtime version.
	tag, ok := reflect.TypeOf(PackageSource{}).FieldByName("RuntimeVersion")
	if !ok {
		t.Fatal("PackageSource has no RuntimeVersion field")
	}
	// enum holds the sorted enum values of the API schema.
	enum := strings.Split(tag.Tag.Get("enum"), ",")
	slices.Sort(enum)
	// keys holds the sorted runtime versions of the image table.
	keys := slices.Sorted(maps.Keys(runnerImages))
	if !slices.Equal(enum, keys) {
		t.Fatalf("enum = %v, runnerImages keys = %v; want equal", enum, keys)
	}
	for ecosystem, version := range defaultRuntimeVersion {
		if !SupportsRuntimeVersion(ecosystem, version) {
			t.Fatalf("default %q of %s is not a runtime version of that ecosystem", version, ecosystem)
		}
	}
	if len(defaultRuntimeVersion) != 2 {
		t.Fatalf("defaultRuntimeVersion has %d ecosystems, want 2", len(defaultRuntimeVersion))
	}
}
