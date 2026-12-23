// Snippet prefill operation of the admin API: it reads a pasted `docker run`,
// `npx`, or `uvx` command, a URL, or an MCP JSON config and returns a server
// definition for the Add server wizard (TDS section 6.4.5). The operation
// stores nothing and never runs the command.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"

	"signalbox/internal/upstream"
)

// errSnippetUnrecognized reports a snippet that is not one of the supported formats.
var errSnippetUnrecognized = errors.New("snippet is not recognized")

// snippetUnrecognizedMessage is the 422 text for a snippet that is not recognized.
const snippetUnrecognizedMessage = "Signalbox did not recognize the snippet. Paste a docker run, npx, or uvx command, a URL, or an MCP JSON config."

// secretNamePattern matches env and header names whose values are secrets. The
// `pat` part matches only as a whole word, so PATH is not a secret.
var secretNamePattern = regexp.MustCompile(`(?i)(token|key|secret|password|(^|[^a-z])pat($|[^a-z]))`)

// variableRefPattern matches an environment variable reference, `${NAME}`, or a
// placeholder such as `${input:token}`.
var variableRefPattern = regexp.MustCompile(`\$\{[^}]+\}`)

// slugInvalidPattern matches each run of characters that a slug cannot hold.
var slugInvalidPattern = regexp.MustCompile(`[^a-z0-9-]+`)

// dockerValueFlags holds the `docker run` options that take a value, by their
// long name; the short names map to these through dockerShortFlags.
var dockerValueFlags = map[string]bool{
	"--env": true, "--volume": true, "--publish": true, "--network": true, "--net": true, "--name": true,
	"--user": true, "--workdir": true, "--memory": true, "--cpus": true, "--label": true, "--hostname": true,
	"--entrypoint": true, "--env-file": true, "--mount": true, "--platform": true, "--pull": true,
	"--restart": true, "--add-host": true, "--cap-add": true, "--cap-drop": true, "--device": true,
	"--dns": true, "--expose": true, "--group-add": true, "--ipc": true, "--log-driver": true,
	"--log-opt": true, "--pid": true, "--security-opt": true, "--shm-size": true, "--tmpfs": true,
	"--ulimit": true, "--volumes-from": true, "--cpu-shares": true, "--attach": true, "--gpus": true,
	"--runtime": true, "--health-cmd": true, "--health-interval": true, "--health-timeout": true,
	"--health-retries": true, "--health-start-period": true, "--memory-swap": true,
	"--memory-reservation": true, "--memory-swappiness": true, "--cpuset-cpus": true, "--cpuset-mems": true,
	"--cpu-period": true, "--cpu-quota": true, "--sysctl": true, "--cidfile": true, "--domainname": true,
	"--ip": true, "--ip6": true, "--link": true, "--mac-address": true, "--stop-signal": true,
	"--stop-timeout": true, "--storage-opt": true, "--userns": true, "--uts": true, "--cgroupns": true,
	"--cgroup-parent": true, "--isolation": true, "--blkio-weight": true, "--device-cgroup-rule": true,
	"--dns-option": true, "--dns-search": true, "--label-file": true, "--network-alias": true,
	"--oom-score-adj": true, "--pids-limit": true, "--detach-keys": true, "--annotation": true,
}

// dockerShortFlags maps the short `docker run` options that take a value to their long names.
var dockerShortFlags = map[string]string{
	"-e": "--env", "-v": "--volume", "-p": "--publish", "-u": "--user", "-w": "--workdir",
	"-m": "--memory", "-l": "--label", "-h": "--hostname", "-a": "--attach", "-c": "--cpu-shares",
}

// packageValueFlags holds the `npx` and `uvx` options that take a value in
// the next word; the parser skips the value with the option.
var packageValueFlags = map[string]bool{
	"-p": true, "--package": true, "--from": true, "--with": true, "-w": true, "--with-editable": true,
	"--with-requirements": true, "--python": true, "--index": true, "--index-url": true,
	"--extra-index-url": true, "--default-index": true, "--constraints": true, "--overrides": true,
}

// volumeNamePattern matches a Docker named volume; every other mount source is a host path.
var volumeNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// ParseSnippetBody is the parse-server-snippet request body.
type ParseSnippetBody struct {
	// Text is the pasted command, URL, or JSON config.
	Text string `json:"text" minLength:"1" maxLength:"20000"`
}

// ParseSnippetInput is the parse-server-snippet request.
type ParseSnippetInput struct {
	// Body holds the pasted text.
	Body ParseSnippetBody
}

// SnippetResult is the server definition that a snippet describes.
type SnippetResult struct {
	// Kind is the server kind of the spec.
	Kind string `json:"kind" enum:"container-stdio,container-http,package,remote"`
	// Slug is the suggested server slug.
	Slug string `json:"slug"`
	// DisplayName is the suggested server name.
	DisplayName string `json:"displayName"`
	// Spec is the server definition; entries in SecretEnv have no value and no secret ID yet.
	Spec upstream.ServerSpec `json:"spec"`
	// SecretEnv lists the env variable and header names whose values the admin must pick as secrets.
	SecretEnv []string `json:"secretEnv"`
	// Warnings lists the parts of the snippet that Signalbox ignored.
	Warnings []string `json:"warnings"`
}

// ParseSnippetOutput wraps the parsed snippet.
type ParseSnippetOutput struct {
	// Body holds the server definition.
	Body SnippetResult
}

// registerSnippet registers the /servers/parse-snippet operation.
func (s *service) registerSnippet(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "parse-server-snippet", Method: http.MethodPost, Path: "/servers/parse-snippet",
		Summary: "Read a pasted command or config into a server definition", Tags: []string{"servers"}, Security: authed,
		Errors: []int{http.StatusUnprocessableEntity},
	}, s.parseServerSnippet)
}

// parseServerSnippet handles parse-server-snippet.
func (s *service) parseServerSnippet(_ context.Context, in *ParseSnippetInput) (*ParseSnippetOutput, error) {
	// result holds the parsed definition.
	result, err := parseSnippet(in.Body.Text)
	if err != nil {
		return nil, fieldError("body.text", snippetUnrecognizedMessage)
	}
	return &ParseSnippetOutput{Body: *result}, nil
}

// snippetBuilder collects the spec, the secret names, and the warnings of one snippet.
type snippetBuilder struct {
	// spec is the server definition under construction.
	spec upstream.ServerSpec
	// name is the source name that the slug comes from.
	name string
	// secretEnv holds the names that need a secret.
	secretEnv []string
	// warnings holds the ignored parts.
	warnings []string
	// mounts holds the container mounts.
	mounts []upstream.Mount
	// network is the container network mode.
	network string
}

// newSnippetBuilder returns a builder with empty lists.
func newSnippetBuilder() *snippetBuilder {
	return &snippetBuilder{network: upstream.NetworkFull, mounts: []upstream.Mount{}, secretEnv: []string{}, warnings: []string{}}
}

// warnf records one ignored part.
func (b *snippetBuilder) warnf(format string, args ...any) {
	b.warnings = append(b.warnings, fmt.Sprintf(format, args...))
}

// ignored records an ignored option.
func (b *snippetBuilder) ignored(flag string) {
	b.warnf("Ignored option %q.", flag)
}

// plain returns a value that Signalbox cannot expand and warns when it holds a variable.
func (b *snippetBuilder) plain(value string) string {
	if variableRefPattern.MatchString(value) {
		b.warnf("The value %q holds a variable that Signalbox does not expand.", value)
	}
	return value
}

// isSecret reports whether a value must come from a secret: its name looks
// secret, it references a variable, or it is empty.
func isSecret(name, value string) bool {
	return value == "" || secretNamePattern.MatchString(name) || variableRefPattern.MatchString(value)
}

// addEnv adds one container environment variable.
func (b *snippetBuilder) addEnv(name, value string) {
	if !upstreamEnvName.MatchString(name) {
		b.warnf("Ignored environment variable %q.", name)
		return
	}
	// v holds the new entry.
	v := upstream.EnvVar{Name: name, Literal: value}
	if isSecret(name, value) {
		v = upstream.EnvVar{Name: name}
		b.secretEnv = append(b.secretEnv, name)
	}
	b.spec.Env = append(b.spec.Env, v)
}

// upstreamEnvName matches a valid environment variable name.
var upstreamEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// upstreamHeaderName matches a valid HTTP header name.
var upstreamHeaderName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// addHeader adds one remote header. An Authorization header with a bearer
// value becomes bearer authentication, because the gateway reserves the header.
func (b *snippetBuilder) addHeader(name, value string) {
	if strings.EqualFold(name, "authorization") {
		if len(value) > 7 && strings.EqualFold(value[:7], "bearer ") {
			b.spec.Remote.Auth = upstream.RemoteAuth{Type: upstream.AuthTypeBearer}
			b.secretEnv = append(b.secretEnv, name)
			return
		}
		b.warnf("Ignored header %q.", name)
		return
	}
	// lowered holds the name for the reserved prefix check.
	lowered := strings.ToLower(name)
	if !upstreamHeaderName.MatchString(name) || strings.HasPrefix(lowered, "mcp-") ||
		lowered == "host" || lowered == "content-length" || lowered == "transfer-encoding" || lowered == "connection" {
		b.warnf("Ignored header %q.", name)
		return
	}
	// h holds the new entry.
	h := upstream.HeaderVar{Name: name, Literal: value}
	if isSecret(name, value) {
		h = upstream.HeaderVar{Name: name}
		b.secretEnv = append(b.secretEnv, name)
	}
	b.spec.Remote.Headers = append(b.spec.Remote.Headers, h)
}

// finish completes the spec and returns the result.
func (b *snippetBuilder) finish(displayName string) *SnippetResult {
	if b.spec.Env == nil {
		b.spec.Env = []upstream.EnvVar{}
	}
	b.spec.ApplyDefaults()
	if b.spec.Runtime != nil {
		b.spec.Runtime.Network = b.network
		b.spec.Runtime.Mounts = b.mounts
	}
	// name holds the source name for the slug; a host name keeps its start.
	name := b.name
	if b.spec.Kind != upstream.KindRemote {
		name = trimServerPrefix(name)
	}
	if displayName == "" {
		displayName = name
	}
	return &SnippetResult{
		Kind: b.spec.Kind, Slug: slugFromName(name), DisplayName: displayName,
		Spec: b.spec, SecretEnv: b.secretEnv, Warnings: b.warnings,
	}
}

// serverPrefixPattern matches the start of an image or package name that says
// only that it is a server, for example "mcp-server-".
var serverPrefixPattern = regexp.MustCompile(`(?i)^(?:mcp[-_])?server[-_]`)

// trimServerPrefix removes the generic server start of an image or package
// name, because the slug is a part of every tool name. A name with nothing
// after that start stays as it is. slugFromSource in
// web/src/features/wizard/server-form.ts applies the same rule.
func trimServerPrefix(name string) string {
	// rest holds the name without the generic start.
	if rest := serverPrefixPattern.ReplaceAllString(name, ""); rest != "" {
		return rest
	}
	return name
}

// slugFromName turns a source name into a slug of the server slug pattern.
func slugFromName(name string) string {
	// slug holds the lower case name with invalid runs replaced.
	slug := strings.TrimLeft(slugInvalidPattern.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(slug) > 32 {
		slug = slug[:32]
	}
	if slug == "" {
		return "server"
	}
	return slug
}

// parseSnippet reads one pasted snippet. It returns errSnippetUnrecognized
// for text that is not a supported format.
func parseSnippet(text string) (*SnippetResult, error) {
	// trimmed holds the snippet without surrounding space.
	trimmed := strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(trimmed, "{"):
		return parseSnippetJSON(trimmed)
	case strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://"):
		return parseSnippetURL(trimmed)
	}
	// argv holds the shell words of the command.
	argv, err := shellWords(trimmed)
	if err != nil {
		return nil, err
	}
	return parseSnippetArgv(argv, nil, "")
}

// parseSnippetURL reads a remote server URL.
func parseSnippetURL(text string) (*SnippetResult, error) {
	// b holds the remote definition.
	b, err := remoteBuilder(text)
	if err != nil {
		return nil, err
	}
	return b.finish(""), nil
}

// remoteBuilder returns a builder for the remote server at a URL.
func remoteBuilder(text string) (*snippetBuilder, error) {
	// u holds the parsed URL.
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.ContainsAny(text, " \t\r\n") {
		return nil, errSnippetUnrecognized
	}
	// b holds the definition under construction.
	b := newSnippetBuilder()
	b.spec = upstream.ServerSpec{Kind: upstream.KindRemote, Remote: &upstream.RemoteSource{
		URL: text, Transport: upstream.TransportAuto, Headers: []upstream.HeaderVar{}, Auth: upstream.RemoteAuth{Type: upstream.AuthTypeNone},
	}}
	b.name = u.Hostname()
	return b, nil
}

// envPair is one environment variable or header of a JSON config.
type envPair struct {
	// name is the variable or header name.
	name string
	// value is its value.
	value string
}

// parseSnippetArgv reads a command line. hostEnv holds the process environment
// of a JSON config, which supplies the values of `docker run -e NAME`; display
// is the display name to use, or empty for the source name.
func parseSnippetArgv(argv []string, hostEnv []envPair, display string) (*SnippetResult, error) {
	if len(argv) == 0 {
		return nil, errSnippetUnrecognized
	}
	// b holds the definition under construction.
	b := newSnippetBuilder()
	switch argv[0] {
	case "docker":
		if len(argv) < 2 || argv[1] != "run" {
			return nil, errSnippetUnrecognized
		}
		if err := b.dockerRun(argv[2:], hostEnv); err != nil {
			return nil, err
		}
	case "npx", "uvx":
		if err := b.packageRun(argv[0], argv[1:]); err != nil {
			return nil, err
		}
		// pair holds one environment variable of the config.
		for _, pair := range hostEnv {
			b.addEnv(pair.name, pair.value)
		}
	default:
		return nil, errSnippetUnrecognized
	}
	return b.finish(display), nil
}

// dockerRun reads the arguments after `docker run`.
func (b *snippetBuilder) dockerRun(args []string, hostEnv []envPair) error {
	// used holds the names of the config variables that a `-e NAME` passes on.
	used := map[string]bool{}
	for i := 0; i < len(args); i++ {
		// arg holds the current word.
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return b.dockerImage(arg, args[i+1:], hostEnv, used)
		}
		// flag is the option name; value its attached value, when hasValue.
		flag, value, hasValue := arg, "", false
		if strings.HasPrefix(arg, "--") {
			flag, value, hasValue = strings.Cut(arg, "=")
		} else if len(arg) > 2 {
			if _, takes := dockerShortFlags[arg[:2]]; takes {
				flag, value, hasValue = arg[:2], arg[2:], true
			} else {
				// A group such as -it holds several flags without values.
				for _, c := range arg[1:] {
					if c != 'i' && c != 't' {
						b.ignored("-" + string(c))
					}
				}
				continue
			}
		}
		// long is the canonical option name.
		long := flag
		if mapped, ok := dockerShortFlags[flag]; ok {
			long = mapped
		}
		if dockerValueFlags[long] && !hasValue {
			if i+1 >= len(args) {
				return errSnippetUnrecognized
			}
			i++
			value = args[i]
		}
		switch long {
		case "--env":
			b.dockerEnv(value, hostEnv, used)
		case "--volume":
			b.dockerMount(value)
		case "--network", "--net":
			if value == "none" {
				b.network = upstream.NetworkNone
			} else {
				b.ignored(flag)
			}
		case "--publish", "--rm", "--interactive", "--tty", "-i", "-t":
		default:
			b.ignored(flag)
		}
	}
	return errSnippetUnrecognized
}

// dockerImage sets the image and its arguments, and warns about config
// variables that no `-e NAME` passed to the container.
func (b *snippetBuilder) dockerImage(image string, rest []string, hostEnv []envPair, used map[string]bool) error {
	// args holds the container arguments.
	args := make([]string, 0, len(rest))
	// word holds one argument.
	for _, word := range rest {
		args = append(args, b.plain(word))
	}
	b.spec.Kind = upstream.KindContainerStdio
	b.spec.Container = &upstream.ContainerSource{Image: b.plain(image), Args: args}
	// base holds the image name without registry path, tag, and digest.
	base := image[strings.LastIndex(image, "/")+1:]
	base, _, _ = strings.Cut(base, "@")
	base, _, _ = strings.Cut(base, ":")
	b.name = base
	// pair holds one environment variable of the config.
	for _, pair := range hostEnv {
		if !used[pair.name] {
			b.warnf("Ignored environment variable %q.", pair.name)
		}
	}
	return nil
}

// dockerEnv reads the value of one `-e` option.
func (b *snippetBuilder) dockerEnv(option string, hostEnv []envPair, used map[string]bool) {
	// name and value are the two sides of NAME=value.
	name, value, hasValue := strings.Cut(option, "=")
	if !hasValue {
		// pair holds one environment variable of the config.
		for _, pair := range hostEnv {
			if pair.name == name {
				value = pair.value
				used[name] = true
			}
		}
	}
	b.addEnv(name, value)
}

// dockerMount reads the value of one `-v` option: source:target[:options].
func (b *snippetBuilder) dockerMount(option string) {
	// parts holds source, target, and options.
	parts := strings.SplitN(option, ":", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		b.ignored("--volume")
		return
	}
	// mount holds the new mount; a volume name makes a volume, every other source a bind.
	mount := upstream.Mount{Type: "volume", Source: parts[0], Target: b.plain(parts[1])}
	if !volumeNamePattern.MatchString(parts[0]) {
		mount.Type = "bind"
		// Docker needs an absolute host path; ~, $HOME, and relative paths do not work.
		if !strings.HasPrefix(parts[0], "/") {
			b.warnf("The mount source %q is not an absolute path. Enter the full host path.", parts[0])
		} else {
			mount.Source = b.plain(parts[0])
		}
	}
	if len(parts) == 3 {
		// opt holds one comma-separated mount option.
		for _, opt := range strings.Split(parts[2], ",") {
			if opt == "ro" {
				mount.ReadOnly = true
			}
		}
	}
	b.mounts = append(b.mounts, mount)
}

// packageRun reads the arguments after `npx` or `uvx`. The uvx Python option
// (`--python X`, `--python=X`, `-p X`) selects the runtime version when X is a
// supported Python version; any other value gives a warning.
func (b *snippetBuilder) packageRun(runner string, args []string) error {
	// skip is true when the word is the value of the option before it.
	skip := false
	// python holds the value of the uvx Python option, or "" without one.
	python := ""
	for i, arg := range args {
		if skip {
			skip = false
			continue
		}
		if runner == "uvx" && (arg == "--python" || arg == "-p") {
			if i+1 < len(args) {
				python = args[i+1]
			}
			skip = true
			continue
		}
		// value holds the value of a `--python=X` option.
		if value, ok := strings.CutPrefix(arg, "--python="); ok && runner == "uvx" {
			python = value
			continue
		}
		if strings.HasPrefix(arg, "-") {
			if arg != "-y" && arg != "--yes" {
				b.ignored(arg)
			}
			skip = packageValueFlags[arg]
			continue
		}
		// name and version are the two parts of the package argument.
		name, version := arg, ""
		// ecosystem is npm for npx and pypi for uvx.
		ecosystem := upstream.EcosystemNPM
		if runner == "uvx" {
			ecosystem = upstream.EcosystemPyPI
			if n, v, ok := strings.Cut(arg, "=="); ok {
				name, version = n, v
			} else if at := strings.LastIndex(arg, "@"); at > 0 {
				name, version = arg[:at], arg[at+1:]
			}
		} else if at := strings.LastIndex(arg, "@"); at > 0 {
			name, version = arg[:at], arg[at+1:]
		}
		if version == "latest" {
			version = ""
		}
		// rest holds the package arguments.
		rest := make([]string, 0, len(args)-i-1)
		// word holds one argument.
		for _, word := range args[i+1:] {
			rest = append(rest, b.plain(word))
		}
		// runtime holds the runtime version of a supported uvx Python option.
		runtime := ""
		if python != "" {
			if upstream.SupportsRuntimeVersion(upstream.EcosystemPyPI, "python"+python) {
				runtime = "python" + python
			} else {
				b.warnf("Python version %q is not available. The server uses the default version.", python)
			}
		}
		b.spec.Kind = upstream.KindPackage
		b.spec.Package = &upstream.PackageSource{Ecosystem: ecosystem, Name: name, Version: version, RuntimeVersion: runtime, Args: rest}
		b.name = name[strings.LastIndex(name, "/")+1:]
		return nil
	}
	return errSnippetUnrecognized
}

// shellWords splits one command line into words with the shell grammar. It
// accepts quoting, escapes, line continuations, and `$NAME` or `${NAME}`
// references, which stay in the word as `${NAME}`, and a leading ~, which stays
// as written. It rejects everything else that a shell would run or expand.
func shellWords(text string) ([]string, error) {
	// file holds the parsed script.
	file, err := syntax.NewParser(syntax.Variant(syntax.LangPOSIX)).Parse(strings.NewReader(text), "")
	if err != nil || len(file.Stmts) != 1 {
		return nil, errSnippetUnrecognized
	}
	// stmt holds the only statement.
	stmt := file.Stmts[0]
	// call holds the simple command.
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || stmt.Negated || stmt.Background || len(stmt.Redirs) > 0 || len(call.Assigns) > 0 {
		return nil, errSnippetUnrecognized
	}
	// cfg expands each variable to its own reference text and has no command substitution.
	cfg := &expand.Config{Env: expand.FuncEnviron(func(name string) string { return "${" + name + "}" })}
	// words holds the expanded words.
	words := make([]string, 0, len(call.Args))
	// arg holds one word of the command.
	for _, arg := range call.Args {
		if !simpleWord(arg) {
			return nil, errSnippetUnrecognized
		}
		// A leading unquoted ~ stays literal: an escape stops the tilde expansion of Literal.
		if lit, ok := arg.Parts[0].(*syntax.Lit); ok && strings.HasPrefix(lit.Value, "~") {
			lit.Value = `\` + lit.Value
		}
		// text holds the word without quotes and escapes.
		text, err := expand.Literal(cfg, arg)
		if err != nil {
			return nil, errSnippetUnrecognized
		}
		words = append(words, text)
	}
	return words, nil
}

// simpleWord reports whether a word holds only literals, quotes, and plain
// `$NAME` or `${NAME}` references.
func simpleWord(w *syntax.Word) bool {
	// simple stays true until a node of another kind appears.
	simple := true
	syntax.Walk(w, func(n syntax.Node) bool {
		switch n := n.(type) {
		case nil, *syntax.Word, *syntax.Lit:
		case *syntax.SglQuoted:
			simple = simple && !n.Dollar
		case *syntax.DblQuoted:
			simple = simple && !n.Dollar
		case *syntax.ParamExp:
			simple = simple && n.Param != nil && upstreamEnvName.MatchString(n.Param.Value) && !n.Excl && !n.Length &&
				!n.Width && !n.IsSet && n.Index == nil && n.Slice == nil && n.Repl == nil && n.Exp == nil &&
				n.Names == 0 && n.Flags == nil
		default:
			simple = false
		}
		return simple
	})
	return simple
}

// jsonEntry holds one server entry of an MCP JSON config.
type jsonEntry struct {
	// Command is the program to run.
	Command string `json:"command"`
	// Args holds the program arguments.
	Args []string `json:"args"`
	// Env holds the process environment.
	Env json.RawMessage `json:"env"`
	// URL is the remote server URL.
	URL string `json:"url"`
	// Type is the transport of a remote entry: http, streamable-http, or sse.
	Type string `json:"type"`
	// Headers holds the HTTP headers of a remote entry.
	Headers json.RawMessage `json:"headers"`
}

// parseSnippetJSON reads an MCP JSON config: a `mcpServers` or `servers`
// object (Claude, Cursor, and VS Code), or one server object.
func parseSnippetJSON(text string) (*SnippetResult, error) {
	// fields holds the top-level members.
	_, fields, err := orderedObject(json.RawMessage(text))
	if err != nil {
		return nil, errSnippetUnrecognized
	}
	// entry holds the server object, name its key, and extra the other entries.
	entry, name, extra := json.RawMessage(text), "", 0
	for _, container := range []string{"mcpServers", "servers"} {
		raw, ok := fields[container]
		if !ok {
			continue
		}
		// names and servers hold the entries of the container.
		names, servers, err := orderedObject(raw)
		if err != nil || len(names) == 0 {
			return nil, errSnippetUnrecognized
		}
		entry, name, extra = servers[names[0]], names[0], len(names)-1
		break
	}
	// e holds the typed entry.
	var e jsonEntry
	if err := json.Unmarshal(entry, &e); err != nil {
		return nil, errSnippetUnrecognized
	}
	// env and headers hold the entry maps in document order.
	env, err := orderedStrings(e.Env)
	if err != nil {
		return nil, errSnippetUnrecognized
	}
	headers, err := orderedStrings(e.Headers)
	if err != nil {
		return nil, errSnippetUnrecognized
	}
	// result holds the parsed server.
	var result *SnippetResult
	switch {
	case e.Command != "":
		result, err = parseSnippetArgv(append([]string{e.Command}, e.Args...), env, name)
	case e.URL != "":
		// b holds the remote definition.
		var b *snippetBuilder
		if b, err = remoteBuilder(e.URL); err == nil {
			b.spec.Remote.Transport = jsonTransport(e.Type)
			// h holds one header of the entry.
			for _, h := range headers {
				b.addHeader(h.name, h.value)
			}
			result = b.finish(name)
		}
	default:
		return nil, errSnippetUnrecognized
	}
	if err != nil {
		return nil, err
	}
	if extra > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("The snippet has %d servers. Signalbox used the first one.", extra+1))
	}
	return result, nil
}

// jsonTransport maps the type of a JSON config entry to a spec transport.
func jsonTransport(kind string) string {
	switch kind {
	case "sse":
		return upstream.TransportSSE
	case "http", "streamable-http":
		return upstream.TransportStreamableHTTP
	}
	return upstream.TransportAuto
}

// orderedObject decodes a JSON object into its keys in document order and its raw members.
func orderedObject(raw json.RawMessage) ([]string, map[string]json.RawMessage, error) {
	// dec reads the object token by token to keep the key order.
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, nil, errSnippetUnrecognized
	}
	// keys and members hold the result.
	keys, members := []string{}, map[string]json.RawMessage{}
	for dec.More() {
		// tok holds the key token.
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		// key holds the key text.
		key, _ := tok.(string)
		// value holds the member.
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, nil, err
		}
		if _, seen := members[key]; !seen {
			keys = append(keys, key)
		}
		members[key] = value
	}
	return keys, members, nil
}

// orderedStrings decodes a JSON object of strings in document order; an
// absent or null object gives no pairs.
func orderedStrings(raw json.RawMessage) ([]envPair, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	// keys and members hold the object.
	keys, members, err := orderedObject(raw)
	if err != nil {
		return nil, err
	}
	// pairs holds the result.
	pairs := make([]envPair, 0, len(keys))
	// key holds one member name.
	for _, key := range keys {
		// value holds the member text.
		var value string
		if err := json.Unmarshal(members[key], &value); err != nil {
			return nil, err
		}
		pairs = append(pairs, envPair{name: key, value: value})
	}
	return pairs, nil
}
