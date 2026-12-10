// Contract: parse-server-snippet turns a pasted docker run, npx, or uvx
// command, a URL, or an MCP JSON config (Claude, Cursor, VS Code) into the
// server definition the wizard needs: kind, slug, spec, the names that need a
// secret (with no value kept), and warnings for ignored parts. Shell syntax
// that runs or expands anything other than $NAME references, and text that is
// no supported format, give 422 on body.text.
// Defect: a parser that evaluates `$(...)`, keeps a secret value in the spec,
// reads a `docker run` option value as the image, reads an npx or uvx option
// value as the package, expands ~, makes a home path a named volume, or loses
// quoting breaks the wizard prefill or leaks a pasted token into the form. A
// parser that drops the uvx Python option, or accepts an unsupported version,
// starts the server on the wrong Python.
// No stronger existing test covers this: the spec tests start from a ServerSpec.
package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

// rt is the default container runtime of a snippet spec, as JSON, with a network and mounts.
func rt(network, mounts string) string {
	return `"runtime":{"cpus":1,"memoryMiB":1024,"network":"` + network + `","mounts":` + mounts + `,"readOnlyRootFs":false,"keepDefaultCapabilities":false}`
}

func TestParseSnippet(t *testing.T) {
	// cases holds each snippet with the exact result fields.
	cases := []struct {
		name, text  string
		kind, slug  string
		displayName string
		spec        string
		secrets     []string
		warnings    []string
	}{
		{
			name:        "docker run with env, mount, network, ignored flags",
			text:        "docker run -i --rm -e GITHUB_PERSONAL_ACCESS_TOKEN -e LOG=debug -e PATH=/bin -v /data:/work:ro -v cache:/c --network none -p 8080:80 --name x ghcr.io/acme/GitHub-MCP:1.2 stdio --verbose",
			kind:        "container-stdio",
			slug:        "github-mcp",
			displayName: "GitHub-MCP",
			spec: `{"kind":"container-stdio","container":{"image":"ghcr.io/acme/GitHub-MCP:1.2","args":["stdio","--verbose"]},` +
				`"env":[{"name":"GITHUB_PERSONAL_ACCESS_TOKEN"},{"name":"LOG","literal":"debug"},{"name":"PATH","literal":"/bin"}],` +
				rt("none", `[{"type":"bind","source":"/data","target":"/work","readOnly":true},{"type":"volume","source":"cache","target":"/c","readOnly":false}]`) + `}`,
			secrets:  []string{"GITHUB_PERSONAL_ACCESS_TOKEN"},
			warnings: []string{`Ignored option "--name".`},
		},
		{
			name: "docker run multi-line with quotes and variable reference",
			text: "docker run -it \\\n  -e \"API_KEY=$MY_KEY\" \\\n  -e 'MSG=hello world' --cpus=2 -d \\\n  img",
			kind: "container-stdio", slug: "img", displayName: "img",
			spec: `{"kind":"container-stdio","container":{"image":"img","args":[]},"env":[{"name":"API_KEY"},{"name":"MSG","literal":"hello world"}],` +
				rt("network", `[]`) + `}`,
			secrets:  []string{"API_KEY"},
			warnings: []string{`Ignored option "--cpus".`, `Ignored option "-d".`},
		},
		{
			name: "docker run with digest image and network mode other than none",
			text: "docker run -e EMPTY= --network host localhost:5000/team/Fetch_Tool@sha256:abc",
			kind: "container-stdio", slug: "fetch-tool", displayName: "Fetch_Tool",
			spec:     `{"kind":"container-stdio","container":{"image":"localhost:5000/team/Fetch_Tool@sha256:abc","args":[]},"env":[{"name":"EMPTY"}],` + rt("network", `[]`) + `}`,
			secrets:  []string{"EMPTY"},
			warnings: []string{`Ignored option "--network".`},
		},
		{
			name: "npx scoped package with version",
			text: "npx -y @modelcontextprotocol/server-filesystem@1.0.3 /tmp \"my dir\"",
			kind: "package", slug: "server-filesystem", displayName: "server-filesystem",
			spec: `{"kind":"package","package":{"ecosystem":"npm","name":"@modelcontextprotocol/server-filesystem","version":"1.0.3","args":["/tmp","my dir"]},"env":[],` +
				rt("network", `[]`) + `}`,
		},
		{
			name: "npx latest with ignored runner flag",
			text: "npx --no-install pkg@latest",
			kind: "package", slug: "pkg", displayName: "pkg",
			spec:     `{"kind":"package","package":{"ecosystem":"npm","name":"pkg","version":"","args":[]},"env":[],` + rt("network", `[]`) + `}`,
			warnings: []string{`Ignored option "--no-install".`},
		},
		{
			name: "docker run with home, variable, and relative mount sources and an unknown value option",
			text: "docker run --gpus all -v ~/data:/data -v $HOME/x:/x:ro -v ./rel:/r -v /srv/$P:/p img",
			kind: "container-stdio", slug: "img", displayName: "img",
			spec: `{"kind":"container-stdio","container":{"image":"img","args":[]},"env":[],` +
				rt("network", `[{"type":"bind","source":"~/data","target":"/data","readOnly":false},{"type":"bind","source":"${HOME}/x","target":"/x","readOnly":true},{"type":"bind","source":"./rel","target":"/r","readOnly":false},{"type":"bind","source":"/srv/${P}","target":"/p","readOnly":false}]`) + `}`,
			warnings: []string{
				`Ignored option "--gpus".`,
				`The mount source "~/data" is not an absolute path. Enter the full host path.`,
				`The mount source "${HOME}/x" is not an absolute path. Enter the full host path.`,
				`The mount source "./rel" is not an absolute path. Enter the full host path.`,
				`The value "/srv/${P}" holds a variable that Signalbox does not expand.`,
			},
		},
		{
			name: "npx with a home path argument and a package option",
			text: "npx -p other server-filesystem ~/Documents",
			kind: "package", slug: "server-filesystem", displayName: "server-filesystem",
			spec:     `{"kind":"package","package":{"ecosystem":"npm","name":"server-filesystem","version":"","args":["~/Documents"]},"env":[],` + rt("network", `[]`) + `}`,
			warnings: []string{`Ignored option "-p".`},
		},
		{
			name: "uvx with value options before the package",
			text: "uvx --python 3.12 --from mcp-x mcp-x-server",
			kind: "package", slug: "mcp-x-server", displayName: "mcp-x-server",
			spec:     `{"kind":"package","package":{"ecosystem":"pypi","name":"mcp-x-server","version":"","runtimeVersion":"python3.12","args":[]},"env":[],` + rt("network", `[]`) + `}`,
			warnings: []string{`Ignored option "--from".`},
		},
		{
			name: "uvx with an inline python option",
			text: "uvx --python=3.11 pkg",
			kind: "package", slug: "pkg", displayName: "pkg",
			spec: `{"kind":"package","package":{"ecosystem":"pypi","name":"pkg","version":"","runtimeVersion":"python3.11","args":[]},"env":[],` + rt("network", `[]`) + `}`,
		},
		{
			name: "uvx with the short python option",
			text: "uvx -p 3.14 pkg",
			kind: "package", slug: "pkg", displayName: "pkg",
			spec: `{"kind":"package","package":{"ecosystem":"pypi","name":"pkg","version":"","runtimeVersion":"python3.14","args":[]},"env":[],` + rt("network", `[]`) + `}`,
		},
		{
			name: "uvx with an unsupported python version",
			text: "uvx --python 3.9 pkg",
			kind: "package", slug: "pkg", displayName: "pkg",
			spec:     `{"kind":"package","package":{"ecosystem":"pypi","name":"pkg","version":"","args":[]},"env":[],` + rt("network", `[]`) + `}`,
			warnings: []string{`Python version "3.9" is not available. The server uses the default version.`},
		},
		{
			name: "uvx with pinned version",
			text: "uvx mcp-server-fetch==0.6.2 --ignore-robots-txt",
			kind: "package", slug: "mcp-server-fetch", displayName: "mcp-server-fetch",
			spec: `{"kind":"package","package":{"ecosystem":"pypi","name":"mcp-server-fetch","version":"0.6.2","args":["--ignore-robots-txt"]},"env":[],` +
				rt("network", `[]`) + `}`,
		},
		{
			name: "url",
			text: "  https://mcp.example.com/mcp\n",
			kind: "remote", slug: "mcp-example-com", displayName: "mcp.example.com",
			spec: `{"kind":"remote","remote":{"url":"https://mcp.example.com/mcp","transport":"auto","headers":[],"auth":{"type":"none"}},"env":[]}`,
		},
		{
			name: "claude config with two servers",
			text: `{"mcpServers":{"github":{"command":"npx","args":["-y","@acme/gh-mcp"],"env":{"GITHUB_TOKEN":"ghp_marker","REGION":"eu"}},"other":{"url":"https://o.test/mcp"}}}`,
			kind: "package", slug: "gh-mcp", displayName: "github",
			spec: `{"kind":"package","package":{"ecosystem":"npm","name":"@acme/gh-mcp","version":"","args":[]},"env":[{"name":"GITHUB_TOKEN"},{"name":"REGION","literal":"eu"}],` +
				rt("network", `[]`) + `}`,
			secrets:  []string{"GITHUB_TOKEN"},
			warnings: []string{"The snippet has 2 servers. Signalbox used the first one."},
		},
		{
			name: "docker config takes -e values from env",
			text: `{"mcpServers":{"gh":{"command":"docker","args":["run","-i","--rm","-e","GITHUB_TOKEN","-e","MODE","img"],"env":{"GITHUB_TOKEN":"ghp_marker","MODE":"ro","UNUSED":"1"}}}}`,
			kind: "container-stdio", slug: "img", displayName: "gh",
			spec: `{"kind":"container-stdio","container":{"image":"img","args":[]},"env":[{"name":"GITHUB_TOKEN"},{"name":"MODE","literal":"ro"}],` +
				rt("network", `[]`) + `}`,
			secrets:  []string{"GITHUB_TOKEN"},
			warnings: []string{`Ignored environment variable "UNUSED".`},
		},
		{
			name: "vs code remote with bearer and headers",
			text: `{"servers":{"api":{"type":"http","url":"https://x.test/mcp","headers":{"Authorization":"Bearer ${input:tok}","X-Org":"acme","X-Api-Key":"k","Host":"h"}}}}`,
			kind: "remote", slug: "x-test", displayName: "api",
			spec:     `{"kind":"remote","remote":{"url":"https://x.test/mcp","transport":"streamable-http","headers":[{"name":"X-Org","literal":"acme"},{"name":"X-Api-Key"}],"auth":{"type":"bearer"}},"env":[]}`,
			secrets:  []string{"Authorization", "X-Api-Key"},
			warnings: []string{`Ignored header "Host".`},
		},
		{
			name: "single server object",
			text: `{"command":"uvx","args":["pkg"]}`,
			kind: "package", slug: "pkg", displayName: "pkg",
			spec: `{"kind":"package","package":{"ecosystem":"pypi","name":"pkg","version":"","args":[]},"env":[],` + rt("network", `[]`) + `}`,
		},
	}
	// c holds one snippet case.
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseSnippet(c.text)
			if err != nil {
				t.Fatalf("parseSnippet() = %v", err)
			}
			if got.Kind != c.kind || got.Slug != c.slug || got.DisplayName != c.displayName {
				t.Errorf("kind, slug, name = %q, %q, %q; want %q, %q, %q", got.Kind, got.Slug, got.DisplayName, c.kind, c.slug, c.displayName)
			}
			// raw holds the spec as JSON.
			raw, err := json.Marshal(got.Spec)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != c.spec {
				t.Errorf("spec =\n%s\nwant\n%s", raw, c.spec)
			}
			if !reflect.DeepEqual(append([]string{}, got.SecretEnv...), append([]string{}, c.secrets...)) {
				t.Errorf("secretEnv = %v, want %v", got.SecretEnv, c.secrets)
			}
			if !reflect.DeepEqual(append([]string{}, got.Warnings...), append([]string{}, c.warnings...)) {
				t.Errorf("warnings = %q, want %q", got.Warnings, c.warnings)
			}
			if got.SecretEnv == nil || got.Warnings == nil {
				t.Errorf("secretEnv and warnings must be empty lists, got %v and %v", got.SecretEnv, got.Warnings)
			}
		})
	}
}

func TestParseSnippet_Rejected(t *testing.T) {
	// inputs holds snippets that are no supported format or use shell features.
	inputs := map[string]string{
		"plain text":           "hello world",
		"other docker verb":    "docker ps",
		"no package":           "npx -y",
		"no image":             "docker run -i --rm",
		"missing option value": "docker run -e",
		"command substitution": "docker run -e T=$(cat ~/.token) img",
		"backticks":            "npx `id`",
		"default expansion":    "docker run -e T=${X:-a} img",
		"arithmetic":           "npx $((1+2))",
		"pipe":                 "docker run img | sh",
		"two commands":         "npx a; npx b",
		"two lines":            "npx a\nnpx b",
		"env prefix":           "FOO=1 npx pkg",
		"redirect":             "npx pkg > out",
		"background":           "npx pkg &",
		"special parameter":    "npx $1",
		"other scheme":         "ftp://x.test/mcp",
		"bad json":             `{"mcpServers": `,
		"empty servers":        `{"mcpServers":{}}`,
		"command not mapped":   `{"command":"node","args":["x.js"]}`,
		"no command or url":    `{"foo":1}`,
		"json other scheme":    `{"url":"ws://x.test/mcp"}`,
		"env not strings":      `{"command":"npx","args":["p"],"env":{"A":1}}`,
	}
	// text holds one rejected snippet.
	for name, text := range inputs {
		if got, err := parseSnippet(text); err == nil {
			t.Errorf("%s: parseSnippet(%q) = %+v, want an error", name, text, got)
		}
	}
}

func TestParseServerSnippet_API(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	if r := e.do(http.MethodPost, "/api/v1/servers/parse-snippet", map[string]any{"text": "npx -y pkg"}, ""); r.status != http.StatusUnauthorized {
		t.Fatalf("without a session status = %d, want 401", r.status)
	}
	// ok holds the response for a valid snippet.
	ok := e.do(http.MethodPost, "/api/v1/servers/parse-snippet", map[string]any{"text": "npx -y pkg"}, cookie)
	if ok.status != http.StatusOK {
		t.Fatalf("valid snippet status = %d, want 200: %s", ok.status, ok.body)
	}
	// body holds the decoded result.
	var body struct {
		Kind      string   `json:"kind"`
		Slug      string   `json:"slug"`
		SecretEnv []string `json:"secretEnv"`
		Warnings  []string `json:"warnings"`
	}
	ok.decode(t, &body)
	if body.Kind != "package" || body.Slug != "pkg" || body.SecretEnv == nil || body.Warnings == nil {
		t.Fatalf("body = %+v, want kind package, slug pkg, and empty lists", body)
	}
	// bad holds the response for text that is no snippet.
	bad := e.do(http.MethodPost, "/api/v1/servers/parse-snippet", map[string]any{"text": "hello"}, cookie)
	if bad.status != http.StatusUnprocessableEntity || !reflect.DeepEqual(bad.locations(t), []string{"body.text"}) {
		t.Fatalf("invalid snippet = %d %s, want 422 on body.text", bad.status, bad.body)
	}
	if want := "Signalbox did not recognize the snippet. Paste a docker run, npx, or uvx command, a URL, or an MCP JSON config."; !bytes.Contains(bad.body, []byte(want)) {
		t.Fatalf("invalid snippet body = %s, want message %q", bad.body, want)
	}
	// long holds text over the 20000 character limit.
	long := make([]byte, 20001)
	for i := range long {
		long[i] = 'a'
	}
	if r := e.do(http.MethodPost, "/api/v1/servers/parse-snippet", map[string]any{"text": string(long)}, cookie); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("text over the limit status = %d, want 422", r.status)
	}
}
