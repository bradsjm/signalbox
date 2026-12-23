// Signalbox tools (TDS section 5.11): the built-in MCP tools that the gateway
// serves in profiles with a Signalbox tools level. This file holds the
// registration, the adapter over the admin handlers, the schema constraints,
// the error mapping, the identifier resolution, and the page tokens. The
// tools of each area live in systools_<area>.go.
package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/gateway"
	"signalbox/internal/policy"
	"signalbox/internal/store"
)

// sysTools runs the Signalbox tools over the admin API handlers in process.
type sysTools struct {
	// s holds the admin handlers with their dependencies.
	s *service
	// api holds the registered operations, whose body schemas the tools
	// validate against for parity with the HTTP path.
	api huma.API
	// now returns the current time; tests keep the real clock.
	now func() time.Time
	// settle bounds the poll interval of the wait for a settled server state.
	settle time.Duration
}

// sysToolSpec is the definition of one Signalbox tool, independent of a service.
type sysToolSpec struct {
	// name is the tool name without the prefix.
	name string
	// level is the lowest level that exposes the tool.
	level string
	// tool holds the title, description, annotations, and schemas; Name is empty.
	tool *mcp.Tool
	// install adds the tool under an exposed name with a handler over t.
	install func(t *sysTools, srv *mcp.Server, exposed string)
}

// NewSystemTools returns the Signalbox tools for Gateway.SetSystemTools. The
// handlers call the admin handlers of a service over deps and validate their
// request bodies with the schemas that adminAPI registered.
func NewSystemTools(adminAPI huma.API, deps Deps) []gateway.SystemTool {
	// t holds the adapter shared by all tools.
	t := &sysTools{s: &service{Deps: deps}, api: adminAPI, now: time.Now, settle: 50 * time.Millisecond}
	// out holds one gateway tool per spec.
	out := make([]gateway.SystemTool, 0, len(sysToolSpecs))
	// spec holds one tool definition.
	for _, spec := range sysToolSpecs {
		// install binds the spec to the adapter.
		install := spec.install
		out = append(out, gateway.SystemTool{Name: spec.name, Level: spec.level, Definition: spec.tool, Install: func(srv *mcp.Server, exposed string) {
			install(t, srv, exposed)
		}})
	}
	return out
}

// systemToolDef returns the definition of one Signalbox tool name without the
// prefix, or nil. The profile preview counts its size.
func systemToolDef(name string) *mcp.Tool {
	// spec holds one tool definition.
	for _, spec := range sysToolSpecs {
		if spec.name == name {
			return spec.tool
		}
	}
	return nil
}

// sysToolSpecs lists the 12 Signalbox tools in the order of TDS section 5.11.
// init fills it: the handlers reach systemToolDef through previewProfile, so
// a variable initializer would form an initialization cycle.
var sysToolSpecs []sysToolSpec

// init fills sysToolSpecs.
func init() {
	sysToolSpecs = []sysToolSpec{
		statusTool, listServersTool, readServerLogsTool, searchCallsTool, listActivityTool,
		listClientsTool, listProfilesTool, controlServerTool,
		saveServerTool, saveClientTool, saveProfileTool, deleteTool,
	}
}

// readOnly returns the annotations of a read tool.
func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}
}

// caller is the client that runs a Signalbox tool, with its profile.
type caller struct {
	// clientID is the client ID.
	clientID string
	// clientName is the client name for the activity summary.
	clientName string
	// profileID is the profile ID of the client.
	profileID string
	// level is the current Signalbox tools level of the profile.
	level string
}

// toolError is a failure whose text the model reads as is: what failed,
// which parameter, and the next action.
type toolError struct {
	// text is the full tool result text.
	text string
}

// Error returns the text.
func (e *toolError) Error() string { return e.text }

// failf returns a toolError with a formatted text.
func failf(format string, args ...any) error {
	return &toolError{text: fmt.Sprintf(format, args...)}
}

// selfProtectionText is the error of a change that would disconnect the caller.
const selfProtectionText = "This change disconnects the calling client. Ask the user to make it in the Signalbox UI, or use a client on another profile."

// defineTool returns the spec of one typed Signalbox tool. The input schema
// comes from In with the constraint tags applied, the output schema from Out.
// The handler run returns the structured output and the text block.
func defineTool[In, Out any](name, level, title, description string, ann *mcp.ToolAnnotations,
	run func(t *sysTools, ctx context.Context, c *caller, in In) (Out, string, error)) sysToolSpec {
	// tool holds the definition shared by every install.
	tool := &mcp.Tool{
		Title: title, Description: description, Annotations: ann,
		InputSchema: toolSchema[In](), OutputSchema: toolSchema[Out](),
	}
	return sysToolSpec{name: name, level: level, tool: tool, install: func(t *sysTools, srv *mcp.Server, exposed string) {
		// named carries the exposed name: the SDK registers by Tool.Name.
		named := *tool
		named.Name = exposed
		mcp.AddTool(srv, &named, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			// zero is the output of a failed call; the SDK sends no structured content then.
			var zero Out
			// c holds the calling client with its current level.
			c, err := t.callerOf(ctx, req, level)
			if err != nil {
				return nil, zero, t.toolErr(name, err)
			}
			// out and text hold the tool result.
			out, text, err := run(t, withClientActor(ctx, c.clientName), c, in)
			if err != nil {
				return nil, zero, t.toolErr(name, err)
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, out, nil
		})
	}}
}

// callerOf returns the client of one tool call and checks that its profile
// still has the level of the tool. The level check covers a level change
// that races with the call.
func (t *sysTools) callerOf(ctx context.Context, req *mcp.CallToolRequest, level string) (*caller, error) {
	// extra holds the bearer identity that the gateway attached.
	extra := req.GetExtra()
	if extra == nil || extra.TokenInfo == nil || extra.TokenInfo.UserID == "" {
		return nil, failf("Signalbox tools need an authenticated client.")
	}
	// client holds the calling client row.
	client, err := t.s.Store.GetClient(ctx, extra.TokenInfo.UserID)
	if err != nil {
		return nil, err
	}
	// profile holds the profile of the client.
	profile, err := t.s.Store.GetProfile(ctx, client.ProfileID)
	if err != nil {
		return nil, err
	}
	if policy.SystemLevelRank(profile.SignalboxTools) < policy.SystemLevelRank(level) {
		return nil, failf("This tool needs the Signalbox tools level %q. The admin sets the level in the profile editor.", level)
	}
	return &caller{clientID: client.ID, clientName: client.Name, profileID: profile.ID, level: profile.SignalboxTools}, nil
}

// toolErr converts a handler failure to the tool error text: a toolError as
// is, an admin API problem with its parameters, and any other error as a
// generic text. The full error of the last case goes to the gateway log only.
func (t *sysTools) toolErr(tool string, err error) error {
	// te holds a failure with a ready text.
	var te *toolError
	if errors.As(err, &te) {
		return te
	}
	// model holds an admin API problem.
	var model *huma.ErrorModel
	if errors.As(err, &model) {
		return &toolError{text: problemText(model)}
	}
	slog.Error("signalbox tool failed", "tool", tool, "error", err)
	// cause holds a short cause without internal details.
	cause := "internal error"
	if errors.Is(err, context.DeadlineExceeded) {
		cause = "timed out"
	} else if errors.Is(err, context.Canceled) {
		cause = "cancelled"
	}
	return &toolError{text: fmt.Sprintf("Signalbox could not complete %s: %s. Try again; if it fails again, check the gateway log.", tool, cause)}
}

// problemText renders an admin API problem for the model: the title, then
// each detail with its tool parameter. Values are not included.
func problemText(model *huma.ErrorModel) string {
	// b accumulates the text.
	var b strings.Builder
	// title holds the problem detail or title.
	title := model.Detail
	if title == "" {
		title = model.Title
	}
	b.WriteString(capitalize(title) + ".")
	// d holds one problem detail.
	for _, d := range model.Errors {
		if d == nil {
			continue
		}
		fmt.Fprintf(&b, " Parameter %q: %s.", toolParam(d.Location), d.Message)
	}
	return b.String()
}

// capitalize returns s with an upper-case first letter.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// indexRE matches array indexes in an error location.
var indexRE = regexp.MustCompile(`\[[0-9]+\]`)

// toolParams maps admin API body locations, without "body." and indexes, to
// tool parameter names. The longest matching prefix wins.
var toolParams = map[string]string{
	"slug": "server", "displayName": "display_name", "description": "description", "callTimeoutMs": "call_timeout_ms",
	"profileIds": "profiles", "enabled": "enabled", "spec": "kind", "spec.kind": "kind",
	"spec.container": "image", "spec.container.image": "image", "spec.container.command": "command",
	"spec.container.args": "args", "spec.container.port": "port", "spec.container.path": "path",
	"spec.package": "package", "spec.package.ecosystem": "ecosystem", "spec.package.args": "args",
	"spec.remote": "url", "spec.remote.url": "url", "spec.remote.transport": "transport",
	"spec.remote.headers": "headers", "spec.remote.auth": "auth_type", "spec.remote.auth.secretId": "bearer_secret",
	"spec.env": "env", "spec.runtime.cpus": "cpus", "spec.runtime.memoryMiB": "memory_mib",
	"spec.runtime.network": "network", "spec.runtime.mounts": "volumes", "spec.runtime.readOnlyRootFs": "read_only_root_fs",
	"name": "name", "profileId": "profile", "rules": "tools", "alias": "tools",
}

// toolParam maps one admin API error location to the tool parameter name;
// an unknown location stays as is.
func toolParam(location string) string {
	// path holds the location without the body prefix and indexes.
	path := indexRE.ReplaceAllString(strings.TrimPrefix(location, "body."), "")
	for path != "" {
		if p, ok := toolParams[path]; ok {
			return p
		}
		// i holds the start of the last segment.
		i := strings.LastIndex(path, ".")
		if i < 0 {
			break
		}
		path = path[:i]
	}
	return location
}

// validateBody runs the request validation of the HTTP path on a handler
// body (TDS 5.11, validation parity): the body schema of the registered
// operation, then the Resolve rules of the body and of each profile rule.
// It returns a 422 problem with the failed locations.
func (t *sysTools) validateBody(operationID string, body any) error {
	// schema holds the registered request body schema of the operation.
	var schema *huma.Schema
	// item holds one registered path.
	for _, item := range t.api.OpenAPI().Paths {
		// op holds one operation of the path.
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Delete, item.Patch} {
			if op != nil && op.OperationID == operationID && op.RequestBody != nil {
				if mt := op.RequestBody.Content["application/json"]; mt != nil {
					schema = mt.Schema
				}
			}
		}
	}
	if schema == nil {
		return fmt.Errorf("no body schema for operation %s", operationID)
	}
	// raw and data hold the body as generic JSON, as the HTTP path decodes it.
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	var data any
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	// pb holds the location prefix of the body.
	pb := huma.NewPathBuffer([]byte{}, 0)
	pb.Push("body")
	// res collects the schema failures.
	res := &huma.ValidateResult{}
	huma.Validate(t.api.OpenAPI().Components.Schemas, schema, pb, huma.ModeWriteToServer, data, res)
	// errs collects every failure.
	errs := res.Errors
	if r, ok := body.(huma.ResolverWithPath); ok {
		errs = append(errs, r.Resolve(nil, huma.NewPathBuffer([]byte("body"), 0))...)
	}
	// rules holds the profile rules of a profile body.
	var rules []Rule
	if pbody, ok := body.(*ProfileBody); ok {
		rules = pbody.Rules
	}
	// i and r hold one rule with its index.
	for i := range rules {
		errs = append(errs, rules[i].Resolve(nil, huma.NewPathBuffer([]byte("body.rules["+strconv.Itoa(i)+"]"), 0))...)
	}
	if len(errs) == 0 {
		return nil
	}
	// details holds the failures as problem details.
	details := make([]error, 0, len(errs))
	// e holds one failure.
	for _, e := range errs {
		details = append(details, e)
	}
	return huma.Error422UnprocessableEntity("validation failed", details...)
}

// ---- Schema constraints ----

// toolSchema returns the JSON Schema of T with the constraint tags of its
// struct fields applied. jsonschema-go reads only the description from the
// jsonschema tag, so the constraints use the tag names of Huma: maxLength,
// minLength, pattern, enum, minimum, maximum, minItems, maxItems, format,
// default, and itemMaxLength for the items of a string list.
func toolSchema[T any]() *jsonschema.Schema {
	// s holds the inferred schema.
	s, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("signalbox tool schema %T: %v", *new(T), err))
	}
	applyConstraints(s, reflect.TypeFor[T]())
	return s
}

// applyConstraints sets the constraint tags of the struct fields of t on the
// matching properties of s, recursively through structs, pointers, and slices.
func applyConstraints(s *jsonschema.Schema, t reflect.Type) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Slice:
		if s.Items != nil {
			applyConstraints(s.Items, t.Elem())
		}
	case reflect.Struct:
		// f holds one visible struct field.
		for _, f := range reflect.VisibleFields(t) {
			// name holds the JSON property name.
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			// prop holds the property schema.
			prop := s.Properties[name]
			if prop == nil || name == "-" {
				continue
			}
			setConstraints(prop, f)
			applyConstraints(prop, f.Type)
		}
	}
}

// setConstraints applies the constraint tags of one field to its schema.
func setConstraints(prop *jsonschema.Schema, f reflect.StructField) {
	// number parses one numeric tag; a bad tag is a programming error.
	number := func(tag string) *float64 {
		v, err := strconv.ParseFloat(tag, 64)
		if err != nil {
			panic(fmt.Sprintf("bad numeric tag %q on %s", tag, f.Name))
		}
		return &v
	}
	// count parses one count tag.
	count := func(tag string) *int {
		v, err := strconv.Atoi(tag)
		if err != nil {
			panic(fmt.Sprintf("bad count tag %q on %s", tag, f.Name))
		}
		return &v
	}
	if v, ok := f.Tag.Lookup("maxLength"); ok {
		prop.MaxLength = count(v)
	}
	if v, ok := f.Tag.Lookup("minLength"); ok {
		prop.MinLength = count(v)
	}
	if v, ok := f.Tag.Lookup("pattern"); ok {
		prop.Pattern = v
	}
	if v, ok := f.Tag.Lookup("format"); ok {
		prop.Format = v
	}
	if v, ok := f.Tag.Lookup("minimum"); ok {
		prop.Minimum = number(v)
	}
	if v, ok := f.Tag.Lookup("maximum"); ok {
		prop.Maximum = number(v)
	}
	if v, ok := f.Tag.Lookup("minItems"); ok {
		prop.MinItems = count(v)
	}
	if v, ok := f.Tag.Lookup("maxItems"); ok {
		prop.MaxItems = count(v)
	}
	if v, ok := f.Tag.Lookup("itemMaxLength"); ok && prop.Items != nil {
		prop.Items.MaxLength = count(v)
	}
	if v, ok := f.Tag.Lookup("enum"); ok {
		prop.Enum = nil
		// e holds one enum value.
		for _, e := range strings.Split(v, ",") {
			prop.Enum = append(prop.Enum, e)
		}
	}
	if v, ok := f.Tag.Lookup("default"); ok {
		// kind holds the base kind of the field.
		kind := f.Type.Kind()
		if kind == reflect.Pointer {
			kind = f.Type.Elem().Kind()
		}
		// raw holds the default as JSON.
		raw := v
		if kind == reflect.String {
			raw = strconv.Quote(v)
		}
		prop.Default = json.RawMessage(raw)
	}
}

// ---- Identifiers ----

// candidate is one item that an identifier can name.
type candidate struct {
	// id is the row ID.
	id string
	// name is the returned name: slug for servers, name otherwise.
	name string
	// aliases holds other accepted names, matched case-insensitively.
	aliases []string
}

// resolveName returns the candidate that input names: its ID, its name, or
// an alias, case-insensitively. Several matches fail with their IDs; none
// fails with up to 5 close names and the list tool to call.
func resolveName(kind, listTool, input string, items []candidate) (candidate, error) {
	// matches holds the candidates that the input names.
	var matches []candidate
	// c holds one candidate.
	for _, c := range items {
		if c.id == input {
			return c, nil
		}
		if strings.EqualFold(c.name, input) || slicesContainFold(c.aliases, input) {
			matches = append(matches, c)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		// names holds the names of all candidates for the close match.
		names := make([]string, 0, len(items))
		// c holds one candidate.
		for _, c := range items {
			names = append(names, c.name)
		}
		return candidate{}, notFoundError(kind, listTool, input, names)
	}
	// listed holds the matches with their IDs.
	listed := make([]string, 0, len(matches))
	// m holds one match.
	for _, m := range matches {
		listed = append(listed, fmt.Sprintf("%s (ID %s)", m.name, m.id))
	}
	return candidate{}, failf("%s %q matches more than one %s: %s. Use the ID.", capitalize(kind), input, kind, strings.Join(listed, ", "))
}

// notFoundError returns the error for a name that matches nothing, with up
// to 5 close names and the list tool to call.
func notFoundError(kind, listTool, input string, names []string) error {
	// text holds the error text under construction.
	text := fmt.Sprintf("%s %q not found.", capitalize(kind), input)
	if close := closeNames(input, names); len(close) > 0 {
		text += " Close matches: " + strings.Join(close, ", ") + "."
	}
	if listTool != "" {
		text += " Call " + listTool + " to see all " + kind + "s."
	}
	return &toolError{text: text}
}

// slicesContainFold reports whether list holds s, case-insensitively.
func slicesContainFold(list []string, s string) bool {
	// v holds one list value.
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// closeNames returns up to 5 names that start with input, that input starts
// with, or that are within a small edit distance of it, closest first.
func closeNames(input string, names []string) []string {
	// in holds the lower-case input.
	in := strings.ToLower(input)
	// limit is the largest accepted edit distance.
	limit := max(2, len([]rune(in))/3)
	// scored holds the accepted names with their distance.
	type scored struct {
		name string
		dist int
	}
	var out []scored
	// seen marks names already accepted.
	seen := map[string]bool{}
	// n holds one name.
	for _, n := range names {
		// low holds the lower-case name.
		low := strings.ToLower(n)
		if seen[n] || low == "" {
			continue
		}
		// d holds the edit distance; a prefix match counts as distance 1.
		d := editDistance(in, low)
		if in != "" && (strings.HasPrefix(low, in) || strings.HasPrefix(in, low)) {
			d = min(d, 1)
		}
		if d <= limit {
			seen[n] = true
			out = append(out, scored{n, d})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].dist != out[j].dist {
			return out[i].dist < out[j].dist
		}
		return out[i].name < out[j].name
	})
	// names holds the result.
	result := make([]string, 0, 5)
	// s holds one accepted name.
	for _, s := range out {
		if len(result) == 5 {
			break
		}
		result = append(result, s.name)
	}
	return result
}

// editDistance returns the Levenshtein distance of a and b in runes.
func editDistance(a, b string) int {
	// ra and rb hold the runes of the two strings.
	ra, rb := []rune(a), []rune(b)
	// prev and cur hold two rows of the distance table.
	prev, cur := make([]int, len(rb)+1), make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			// cost is 0 for equal runes.
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// serverCandidates returns every server as a candidate: slug, display name, and ID.
func (t *sysTools) serverCandidates(ctx context.Context) ([]candidate, error) {
	// rows holds every server row.
	rows, err := t.s.Store.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	// out holds the candidates.
	out := make([]candidate, 0, len(rows))
	// r holds one server row.
	for _, r := range rows {
		out = append(out, candidate{id: r.ID, name: r.Slug, aliases: []string{r.DisplayName}})
	}
	return out, nil
}

// resolveServer returns the server that input names.
func (t *sysTools) resolveServer(ctx context.Context, input string) (candidate, error) {
	// items holds every server.
	items, err := t.serverCandidates(ctx)
	if err != nil {
		return candidate{}, err
	}
	return resolveName("server", "list_servers", input, items)
}

// resolveClient returns the client that input names.
func (t *sysTools) resolveClient(ctx context.Context, input string) (candidate, error) {
	// rows holds every client row.
	rows, err := t.s.Store.ListClients(ctx)
	if err != nil {
		return candidate{}, err
	}
	// items holds the candidates.
	items := make([]candidate, 0, len(rows))
	// r holds one client row.
	for _, r := range rows {
		items = append(items, candidate{id: r.ID, name: r.Name})
	}
	return resolveName("client", "list_clients", input, items)
}

// resolveProfile returns the profile that input names.
func (t *sysTools) resolveProfile(ctx context.Context, input string) (candidate, error) {
	// rows holds every profile row.
	rows, err := t.s.Store.ListProfiles(ctx)
	if err != nil {
		return candidate{}, err
	}
	// items holds the candidates.
	items := make([]candidate, 0, len(rows))
	// r holds one profile row.
	for _, r := range rows {
		items = append(items, candidate{id: r.ID, name: r.Name})
	}
	return resolveName("profile", "list_profiles", input, items)
}

// ---- Time, pages, and text ----

// sincePattern is the schema pattern of since and until (TDS 5.11).
const sincePattern = `^([0-9]{1,4}[mhd]|[0-9]{4}-[0-9]{2}-[0-9]{2}T.+)$`

// durationRE matches a duration back from now.
var durationRE = regexp.MustCompile(`^([0-9]{1,4})([mhd])$`)

// parseTime reads a since or until value: a duration back from now (15m, 6h,
// 7d) or an RFC 3339 time.
func parseTime(param, value string, now time.Time) (time.Time, error) {
	if m := durationRE.FindStringSubmatch(value); m != nil {
		// n holds the count of units.
		n, _ := strconv.Atoi(m[1])
		// unit holds the length of one unit.
		unit := map[string]time.Duration{"m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[m[2]]
		return now.Add(-time.Duration(n) * unit), nil
	}
	// at holds the parsed time.
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, failf("Parameter %q must be a duration such as \"15m\", \"6h\", or \"7d\", or an RFC 3339 time.", param)
	}
	return at, nil
}

// rfc3339 renders a time in UTC for tool output; the zero time renders empty.
func rfc3339(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}

// age renders the relative age of a time for text blocks, for example "3m ago".
func age(at, now time.Time) string {
	if at.IsZero() {
		return "never"
	}
	// d holds the age.
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
}

// cut returns s cut to n runes with "…" and true when it was longer.
func cut(s string, n int) (string, bool) {
	// r holds the runes of s.
	r := []rune(s)
	if len(r) <= n {
		return s, false
	}
	return string(r[:n]) + "…", true
}

// cutText returns s cut to n runes with "…".
func cutText(s string, n int) string {
	// out holds the cut text.
	out, _ := cut(s, n)
	return out
}

// pageToken is the decoded page token: an offset or an API cursor, with the
// hash of the filters it belongs to.
type pageToken struct {
	// Offset is the row offset of a list tool.
	Offset int `json:"o,omitempty"`
	// Cursor is the admin API cursor of calls and activity.
	Cursor string `json:"c,omitempty"`
	// Hash is the hash of the tool name and the filters.
	Hash string `json:"h"`
}

// filterHash returns a short hash of the tool name and the filter values.
func filterHash(parts ...any) string {
	// raw holds the filter values as JSON.
	raw, _ := json.Marshal(parts)
	// sum holds the digest.
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// encodePage returns the opaque token of one page position.
func encodePage(p pageToken) string {
	// raw holds the token as JSON.
	raw, _ := json.Marshal(p)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodePage reads a page token and checks that it belongs to the filters of
// hash. An empty token returns the first page.
func decodePage(token, hash string) (pageToken, error) {
	if token == "" {
		return pageToken{Hash: hash}, nil
	}
	// p holds the decoded token.
	var p pageToken
	// raw holds the token JSON.
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || json.Unmarshal(raw, &p) != nil || p.Hash != hash || p.Offset < 0 {
		return pageToken{}, failf("Parameter \"page_token\" does not belong to these filters. Call again without page_token.")
	}
	return p, nil
}

// pageHint returns the text line that asks for the next page.
func pageHint(token string) string {
	if token == "" {
		return ""
	}
	return fmt.Sprintf("\nMore results: call again with page_token %q.", token)
}

// offsetPage returns the rows of one offset page and the next token.
func offsetPage[T any](rows []T, p pageToken, limit int) ([]T, string) {
	if p.Offset >= len(rows) {
		return []T{}, ""
	}
	// end holds the end of the page.
	end := min(p.Offset+limit, len(rows))
	// next holds the token of the next page, empty on the last page.
	next := ""
	if end < len(rows) {
		next = encodePage(pageToken{Offset: end, Hash: p.Hash})
	}
	return rows[p.Offset:end], next
}

// listLimit returns the page size of a list tool: the given limit, or the
// default when the input has none. The schema has no default for limit,
// because the SDK applies defaults before the validation and a default of 20
// would break the lower maximum of capLimit.
func listLimit(limit, def int) int {
	if limit == 0 {
		return def
	}
	return limit
}

// capLimit lowers the maximum of the limit parameter of a tool to maxLimit
// when the property prop has the value value, as a schema if/then rule. The
// SDK thus rejects a too large limit before the handler runs.
func capLimit(spec sysToolSpec, prop string, value any, maxLimit float64) sysToolSpec {
	// schema holds the input schema of the tool.
	schema := spec.tool.InputSchema.(*jsonschema.Schema)
	schema.If = &jsonschema.Schema{
		Properties: map[string]*jsonschema.Schema{prop: {Const: &value}},
		Required:   []string{prop},
	}
	schema.Then = &jsonschema.Schema{Properties: map[string]*jsonschema.Schema{"limit": {Maximum: &maxLimit}}}
	return spec
}

// ---- Shared lookups ----

// separator returns the tool separator setting.
func (t *sysTools) separator(ctx context.Context) (string, error) {
	return t.s.setting(ctx, store.SettingToolSeparator, "__")
}

// payloadCaptureOn reports whether the payload capture setting is on.
func (t *sysTools) payloadCaptureOn(ctx context.Context) bool {
	// raw holds the stored flag.
	raw, err := t.s.Store.GetSetting(ctx, store.SettingPayloadCapture)
	return err == nil && raw == "true"
}

// names maps server IDs to slugs and client IDs to names, for output rows.
type names struct {
	// servers maps server IDs to slugs; signalbox maps to itself.
	servers map[string]string
	// clients maps client IDs to names.
	clients map[string]string
}

// loadNames reads the server and client names.
func (t *sysTools) loadNames(ctx context.Context) (names, error) {
	// out holds the maps under construction.
	out := names{servers: map[string]string{policy.SystemServerID: policy.SystemServerID}, clients: map[string]string{}}
	// servers holds every server row.
	servers, err := t.s.Store.ListServers(ctx)
	if err != nil {
		return out, err
	}
	// r holds one server row.
	for _, r := range servers {
		out.servers[r.ID] = r.Slug
	}
	// clients holds every client row.
	clients, err := t.s.Store.ListClients(ctx)
	if err != nil {
		return out, err
	}
	// c holds one client row.
	for _, c := range clients {
		out.clients[c.ID] = c.Name
	}
	return out, nil
}

// server returns the slug of a server ID, or the ID when it is unknown.
func (n names) server(id string) string {
	if s, ok := n.servers[id]; ok {
		return s
	}
	return id
}

// client returns the name of a client ID, or the ID when it is unknown.
func (n names) client(id string) string {
	if s, ok := n.clients[id]; ok {
		return s
	}
	return id
}

// isNoRows reports a missing row.
func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
