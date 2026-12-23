// Contract: search_tools ranks only the authorized policy.ExposedTool snapshot
// by exact exposed name, normalized camel-case and separated words, server
// slug and display name, descriptions, and input parameter names. It returns
// bounded pages with text and structured content, honors server slug filtering
// and offset pagination, and returns an error result for invalid arguments.
// Defect: a search that ranks an unrelated field above the exposed name, fails
// to split camel case or acronym boundaries, exposes cached tools outside the
// profile, aliases the snapshot after construction, pages across the wrong
// offset or server filter, or accepts malformed arguments.
// No stronger existing test covers it: the policy tests stop at the exposed
// view and the gateway tests do not yet install the deferred search wrapper.
package gateway

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/policy"
	"signalbox/internal/store"
)

// searchPageDecoded is the JSON shape checked from one search result.
type searchPageDecoded struct {
	// Tools holds the decoded matching tools in order.
	Tools []searchToolDecoded `json:"tools"`
	// NextOffset holds the decoded next page offset, when present.
	NextOffset *int `json:"nextOffset"`
}

// searchToolDecoded is one decoded tool definition from a search result.
type searchToolDecoded struct {
	// Name is the exact exposed tool name.
	Name string `json:"name"`
	// Title is the optional human-readable tool title.
	Title string `json:"title,omitempty"`
	// Description is the tool description.
	Description string `json:"description,omitempty"`
	// InputSchema is the raw input JSON Schema.
	InputSchema json.RawMessage `json:"inputSchema"`
	// OutputSchema describes a structured result.
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	// Annotations are the tool behavior hints, when present.
	Annotations *mcp.ToolAnnotations `json:"annotations,omitempty"`
}

// searchTestExposed builds one exposed tool with string input properties.
func searchTestExposed(serverID, exposed, upstream, description string, properties ...string) policy.ExposedTool {
	// props holds the string properties of the input schema.
	props := map[string]any{}
	// property holds one input parameter name to add.
	for _, property := range properties {
		props[property] = map[string]any{"type": "string"}
	}
	return policy.ExposedTool{
		Name: exposed, ServerID: serverID, UpstreamName: upstream,
		Tool: &mcp.Tool{
			Name: upstream, Description: description,
			InputSchema: map[string]any{"type": "object", "properties": props},
		},
	}
}

// rankingIndex builds the fixed ranking fixture. The github server cache holds
// an extra tool that no exposed tool references.
func rankingIndex() toolIndex {
	// servers holds the labels of the three servers and one unauthorized cache entry.
	servers := map[string]policy.ServerCaps{
		"srv-gh": {
			ServerID: "srv-gh", Slug: "github", DisplayName: "GitHub", Description: "Code hosting and repositories",
			Cached: &store.CachedLists{Tools: []*mcp.Tool{{
				Name: "secret", Description: "Secret unauthorized tool", InputSchema: map[string]any{"type": "object"},
			}}},
		},
		"srv-disk": {ServerID: "srv-disk", Slug: "disk", DisplayName: "Local Files", Description: "File storage"},
		"srv-misc": {ServerID: "srv-misc", Slug: "misc", DisplayName: "Utilities", Description: "Miscellaneous helpers"},
	}
	// tools holds the authorized exposed tools of the fixture.
	tools := []policy.ExposedTool{
		searchTestExposed("srv-gh", "github__createIssue", "createIssue", "Open a new issue in a repository", "owner", "repo", "title", "body"),
		searchTestExposed("srv-gh", "github__listIssues", "listIssues", "List issues in a repository", "owner", "repo", "state"),
		searchTestExposed("srv-gh", "github__createRepo", "createRepo", "Create a new repository", "name", "private"),
		searchTestExposed("srv-gh", "github__a_zeta", "a_zeta", "Nothing else"),
		searchTestExposed("srv-gh", "github__zeta", "zeta", "Nothing else"),
		searchTestExposed("srv-disk", "disk__readFile", "readFile", "Read a file from disk", "path", "encoding"),
		searchTestExposed("srv-disk", "disk__writeFile", "writeFile", "Write a file to disk", "path", "content"),
		searchTestExposed("srv-misc", "misc__transcode", "transcode", "Change encoding of text", "from", "to"),
		searchTestExposed("srv-misc", "misc__organize", "organize", "Organize files in folders", "directory"),
		searchTestExposed("srv-misc", "misc__parseHTTPResponse", "parseHTTPResponse", "Decode reply headers and body", "payload", "url"),
	}
	return newToolIndex(tools, servers, "signalbox__")
}

// decodeSearch checks that a result carries matching text and structured
// content and returns the decoded page and its present top-level fields.
func decodeSearch(t *testing.T, res *mcp.CallToolResult) (searchPageDecoded, map[string]json.RawMessage) {
	t.Helper()
	if res.IsError {
		t.Fatalf("IsError = true, want false; content %v", res.Content)
	}
	// structured holds the JSON encoding of the structured content.
	structured, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("Marshal(StructuredContent) = %v", err)
	}
	// page holds the decoded structured content.
	var page searchPageDecoded
	if err := json.Unmarshal(structured, &page); err != nil {
		t.Fatalf("Unmarshal(StructuredContent) = %v; raw %s", err, structured)
	}
	// fields holds the present top-level fields for optional nextOffset checks.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(structured, &fields); err != nil {
		t.Fatalf("Unmarshal(StructuredContent fields) = %v", err)
	}
	// text holds the single text content of the result.
	text := textOf(t, res)
	// textPage holds the decoded text representation.
	var textPage searchPageDecoded
	if err := json.Unmarshal([]byte(text), &textPage); err != nil {
		t.Fatalf("Unmarshal(text content) = %v; raw %s", err, text)
	}
	if !reflect.DeepEqual(page, textPage) {
		t.Fatalf("text content %s does not match structured content %s", text, structured)
	}
	return page, fields
}

// searchToolNames returns the decoded tool names in order.
func searchToolNames(page searchPageDecoded) []string {
	// names holds the result tool names in order.
	names := make([]string, len(page.Tools))
	// i and tool hold each decoded tool position and value.
	for i, tool := range page.Tools {
		names[i] = tool.Name
	}
	return names
}

// TestToolIndex_SearchRanking checks the ranking priority and normalization of
// queries, server labels, descriptions, parameter names, and server filtering.
func TestToolIndex_SearchRanking(t *testing.T) {
	// idx holds the fixed ranking fixture.
	idx := rankingIndex()
	// cases holds each query and its exact expected name order.
	cases := []struct {
		// name describes the ranking property under test.
		name string
		// raw holds the search arguments.
		raw string
		// want holds the expected result names in order.
		want []string
	}{
		{
			"exact exposed name beats equal token match sorted earlier",
			`{"query":"github__zeta"}`,
			[]string{"github__zeta", "github__a_zeta", "github__createIssue", "github__createRepo", "github__listIssues"},
		},
		{
			"exact camel case exposed name and token ranking",
			`{"query":"github__createIssue"}`,
			[]string{"github__createIssue", "github__createRepo", "github__a_zeta", "github__listIssues", "github__zeta"},
		},
		{
			"camel case words and multiword name rank",
			`{"query":"create issue"}`,
			[]string{"github__createIssue", "github__createRepo"},
		},
		{
			"camel case arguments match name words",
			`{"query":"CreateIssue"}`,
			[]string{"github__createIssue", "github__createRepo"},
		},
		{
			"natural words rank name segment",
			`{"query":"read file"}`,
			[]string{"disk__readFile", "disk__writeFile"},
		},
		{
			"acronym boundary in name",
			`{"query":"http"}`,
			[]string{"misc__parseHTTPResponse"},
		},
		{
			"server display name ranks above description",
			`{"query":"files"}`,
			[]string{"disk__readFile", "disk__writeFile", "misc__organize"},
		},
		{
			"description ranks above parameter name",
			`{"query":"encoding"}`,
			[]string{"misc__transcode", "disk__readFile"},
		},
		{
			"parameter names match",
			`{"query":"path"}`,
			[]string{"disk__readFile", "disk__writeFile"},
		},
		{
			"server description match preserves name order",
			`{"query":"hosting"}`,
			[]string{"github__a_zeta", "github__createIssue", "github__createRepo", "github__listIssues", "github__zeta"},
		},
		{
			"uppercase server label matches normalized slug",
			`{"query":"GITHUB"}`,
			[]string{"github__a_zeta", "github__createIssue", "github__createRepo", "github__listIssues", "github__zeta"},
		},
		{
			"query stays inside server filter",
			`{"query":"encoding","server":"disk"}`,
			[]string{"disk__readFile"},
		},
		{
			"unauthorized cached server tools are absent",
			`{"query":"secret"}`,
			[]string{},
		},
	}
	// c holds one ranking case.
	for _, c := range cases {
		// res holds the search result for this case.
		res := idx.search(json.RawMessage(c.raw))
		// page holds the decoded page content.
		page, _ := decodeSearch(t, res)
		if got := searchToolNames(page); !slices.Equal(got, c.want) {
			t.Errorf("%s: names = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestToolIndex_SearchResultDefinitionAndImmutability checks that the returned
// tool definition carries the title, description, schema, and annotations, and
// that later changes to the inputs do not affect the index.
func TestToolIndex_SearchResultDefinitionAndImmutability(t *testing.T) {
	// schema holds the mutable input schema of the original tool.
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"owner": map[string]any{"type": "string"},
			"repo":  map[string]any{"type": "string"},
		},
		"required": []any{"owner", "repo"},
	}
	// original holds the exposed tool used to build the snapshot.
	original := policy.ExposedTool{
		Name: "github__createIssue", ServerID: "srv-gh", UpstreamName: "createIssue",
		Tool: &mcp.Tool{
			Name: "createIssue", Title: "Create Issue", Description: "Open a new issue", InputSchema: schema, OutputSchema: map[string]any{"type": "object"},
			Annotations: &mcp.ToolAnnotations{
				Title: "Create Annotation", ReadOnlyHint: false,
				DestructiveHint: new(false), OpenWorldHint: new(true),
			},
		},
	}
	// servers holds the mutable labels of the owning server.
	servers := map[string]policy.ServerCaps{
		"srv-gh": {ServerID: "srv-gh", Slug: "github", DisplayName: "GitHub", Description: "Code hosting"},
	}
	// idx holds the snapshot built before the originals change.
	idx := newToolIndex([]policy.ExposedTool{original,
		searchTestExposed("old", "signalbox__search_tools", "search_tools", ""),
		searchTestExposed("old", "signalbox__call_tool", "call_tool", ""),
	}, servers, "signalbox__")
	// Legacy upstream names that collide with wrappers cannot be invoked.
	if all, _ := decodeSearch(t, idx.search(nil)); len(all.Tools) != 1 {
		t.Errorf("unexpected discovery results: %v", searchToolNames(all))
	}
	// Mutate the original schema, tool fields, annotations, and server labels.
	schema["properties"].(map[string]any)["injected"] = map[string]any{"type": "string"}
	original.Name = "changed__name"
	original.Tool.Name = "changedName"
	original.Tool.Title = "Changed Title"
	original.Tool.Description = "Changed description"
	original.Tool.Annotations.Title = "Changed Annotation"
	*original.Tool.Annotations.DestructiveHint = true
	original.Tool.Annotations.OpenWorldHint = nil
	servers["srv-gh"] = policy.ServerCaps{ServerID: "srv-gh", Slug: "changed", DisplayName: "Changed", Description: "Changed"}
	// res holds the search result for the original exact name.
	res := idx.search(json.RawMessage(`{"query":"github__createIssue"}`))
	// page holds the decoded result page.
	page, fields := decodeSearch(t, res)
	if _, ok := fields["nextOffset"]; ok {
		t.Fatalf("nextOffset present = true, want false on the single page")
	}
	if len(page.Tools) != 1 {
		t.Fatalf("len(Tools) = %d, want 1", len(page.Tools))
	}
	// tool holds the single returned definition.
	tool := page.Tools[0]
	if tool.Name != "github__createIssue" || tool.Title != "Create Issue" || tool.Description != "Open a new issue" {
		t.Errorf("definition fields = %q / %q / %q, want original values", tool.Name, tool.Title, tool.Description)
	}
	if tool.Annotations == nil || tool.Annotations.Title != "Create Annotation" ||
		tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint ||
		tool.Annotations.OpenWorldHint == nil || !*tool.Annotations.OpenWorldHint {
		t.Errorf("annotations = %+v, want the original copied hints", tool.Annotations)
	}
	if string(tool.OutputSchema) != `{"type":"object"}` {
		t.Errorf("output schema = %s", tool.OutputSchema)
	}
	// schemaDecoded holds the returned input schema object.
	var schemaDecoded map[string]any
	if err := json.Unmarshal(tool.InputSchema, &schemaDecoded); err != nil {
		t.Fatalf("Unmarshal(InputSchema) = %v; raw %s", err, tool.InputSchema)
	}
	// properties holds the returned schema properties.
	properties, _ := schemaDecoded["properties"].(map[string]any)
	if _, ok := properties["injected"]; ok {
		t.Error("InputSchema contains injected property after construction, want snapshot")
	}
	if _, owner := properties["owner"]; !owner {
		t.Error("InputSchema lost owner property, want owner")
	}
	if _, repo := properties["repo"]; !repo {
		t.Error("InputSchema lost repo property, want repo")
	}
	// required holds the returned required parameter names.
	required, _ := schemaDecoded["required"].([]any)
	if len(required) != 2 || required[0] != "owner" || required[1] != "repo" {
		t.Errorf("required = %v, want [owner repo]", required)
	}
	// The original slug filter still matches the snapshot, and the new slug does not.
	page, _ = decodeSearch(t, idx.search(json.RawMessage(`{"server":"github"}`)))
	if got := searchToolNames(page); !slices.Equal(got, []string{"github__createIssue"}) {
		t.Errorf("server github names = %v, want [github__createIssue]", got)
	}
	page, _ = decodeSearch(t, idx.search(json.RawMessage(`{"query":"changed"}`)))
	if got := searchToolNames(page); len(got) != 0 {
		t.Errorf("query changed names = %v, want []", got)
	}
}

// TestToolIndex_SearchPaginationAndServerFilter checks default and maximum page
// sizes, offset paging, last page omission of nextOffset, and server filtering.
func TestToolIndex_SearchPaginationAndServerFilter(t *testing.T) {
	// tools holds seven alpha and five beta exposed tools.
	var tools []policy.ExposedTool
	// i numbers the alpha tools.
	for i := 1; i <= 7; i++ {
		// name holds one alpha exposed name.
		name := fmt.Sprintf("alpha__t%02d", i)
		tools = append(tools, searchTestExposed("srv-alpha", name, strings.TrimPrefix(name, "alpha__"), "Alpha tool", "arg"))
	}
	// i numbers the beta tools.
	for i := 1; i <= 5; i++ {
		// name holds one beta exposed name.
		name := fmt.Sprintf("beta__u%02d", i)
		tools = append(tools, searchTestExposed("srv-beta", name, strings.TrimPrefix(name, "beta__"), "Beta tool", "arg"))
	}
	// servers holds the labels of the two servers.
	servers := map[string]policy.ServerCaps{
		"srv-alpha": {ServerID: "srv-alpha", Slug: "alpha", DisplayName: "Alpha"},
		"srv-beta":  {ServerID: "srv-beta", Slug: "beta", DisplayName: "Beta"},
	}
	// idx holds the pagination fixture.
	idx := newToolIndex(tools, servers, "signalbox__")
	// cases holds each argument set and its exact page outcome.
	cases := []struct {
		// name describes the pagination case.
		name string
		// raw holds the search arguments.
		raw string
		// want holds the expected names in order.
		want []string
		// wantNext holds the expected nextOffset, when present.
		wantNext *int
		// wantNextPresent reports whether nextOffset must appear.
		wantNextPresent bool
	}{
		{
			"default page size",
			`{}`,
			[]string{"alpha__t01", "alpha__t02", "alpha__t03", "alpha__t04", "alpha__t05"},
			new(5), true,
		},
		{
			"empty arguments browse",
			``,
			[]string{"alpha__t01", "alpha__t02", "alpha__t03", "alpha__t04", "alpha__t05"},
			new(5), true,
		},
		{
			"maximum page size",
			`{"limit":10}`,
			[]string{"alpha__t01", "alpha__t02", "alpha__t03", "alpha__t04", "alpha__t05", "alpha__t06", "alpha__t07", "beta__u01", "beta__u02", "beta__u03"},
			new(10), true,
		},
		{
			"last page omits nextOffset",
			`{"limit":10,"offset":10}`,
			[]string{"beta__u04", "beta__u05"},
			nil, false,
		},
		{
			"middle offset page",
			`{"limit":5,"offset":5}`,
			[]string{"alpha__t06", "alpha__t07", "beta__u01", "beta__u02", "beta__u03"},
			new(10), true,
		},
		{
			"offset at end",
			`{"offset":12}`,
			[]string{},
			nil, false,
		},
		{
			"offset past end",
			`{"offset":99}`,
			[]string{},
			nil, false,
		},
		{
			"server filter first page",
			`{"server":"alpha"}`,
			[]string{"alpha__t01", "alpha__t02", "alpha__t03", "alpha__t04", "alpha__t05"},
			new(5), true,
		},
		{
			"server filter last page",
			`{"server":"alpha","limit":5,"offset":5}`,
			[]string{"alpha__t06", "alpha__t07"},
			nil, false,
		},
		{
			"server filter exact page end",
			`{"server":"beta"}`,
			[]string{"beta__u01", "beta__u02", "beta__u03", "beta__u04", "beta__u05"},
			nil, false,
		},
		{
			"unknown server slug is empty",
			`{"server":"nope"}`,
			[]string{},
			nil, false,
		},
	}
	// c holds one pagination case.
	for _, c := range cases {
		// res holds the search result of this case.
		res := idx.search(json.RawMessage(c.raw))
		// page holds the decoded result page.
		page, fields := decodeSearch(t, res)
		if got := searchToolNames(page); !slices.Equal(got, c.want) {
			t.Errorf("%s: names = %v, want %v", c.name, got, c.want)
		}
		// _, hasNext reports whether nextOffset is present in the structured content.
		_, hasNext := fields["nextOffset"]
		if hasNext != c.wantNextPresent {
			t.Errorf("%s: nextOffset present = %v, want %v", c.name, hasNext, c.wantNextPresent)
		}
		if c.wantNextPresent {
			if page.NextOffset == nil || *page.NextOffset != *c.wantNext {
				t.Errorf("%s: nextOffset = %v, want %d", c.name, page.NextOffset, *c.wantNext)
			}
		} else if page.NextOffset != nil {
			t.Errorf("%s: nextOffset = %d, want absent", c.name, *page.NextOffset)
		}
	}
}

// TestToolIndex_SearchRejectsInvalidArguments checks that malformed arguments,
// wrong types, unknown fields, and out-of-range values return an error result.
func TestToolIndex_SearchRejectsInvalidArguments(t *testing.T) {
	// idx holds the fixed ranking fixture.
	idx := rankingIndex()
	// cases holds invalid raw search arguments.
	cases := []string{
		`not json`,
		`[]`,
		`null`,
		`"query"`,
		`{"query":5}`,
		`{"server":true}`,
		`{"limit":"5"}`,
		`{"limit":1.5}`,
		`{"limit":0}`,
		`{"limit":11}`,
		`{"limit":-1}`,
		`{"offset":-1}`,
		`{"offset":"1"}`,
		`{"query":"ok","unknown":1}`,
		`{"query":"ok"} {}`,
		`{"query":"ok"} junk`,
	}
	// raw holds one invalid argument JSON value.
	for _, raw := range cases {
		// res holds the search result for the invalid arguments.
		res := idx.search(json.RawMessage(raw))
		if !res.IsError {
			t.Errorf("raw %s: IsError = false, want true", raw)
			continue
		}
		if res.StructuredContent != nil {
			t.Errorf("raw %s: StructuredContent = %v, want nil", raw, res.StructuredContent)
		}
		if text := textOf(t, res); text == "" {
			t.Errorf("raw %s: error text is empty, want a message", raw)
		}
	}
}

// TestSearchTool_Definition checks the search tool name, read-only annotation,
// and argument schema contract.
func TestSearchTool_Definition(t *testing.T) {
	// tool holds the search wrapper definition.
	tool := searchTool("signalbox__search_tools")
	if tool.Name != "signalbox__search_tools" {
		t.Errorf("Name = %q, want signalbox__search_tools", tool.Name)
	}
	if tool.Description == "" {
		t.Error("Description is empty, want a description")
	}
	if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
		t.Errorf("Annotations = %+v, want read-only and idempotent hints", tool.Annotations)
	}
	// raw holds the marshaled input schema.
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatalf("Marshal(InputSchema) = %v", err)
	}
	// schema holds the decoded input schema object.
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("Unmarshal(InputSchema) = %v; raw %s", err, raw)
	}
	if schema["type"] != "object" {
		t.Errorf("schema type = %v, want object", schema["type"])
	}
	if schema["additionalProperties"] != false {
		t.Errorf("additionalProperties = %v, want false", schema["additionalProperties"])
	}
	// properties holds the four argument definitions.
	properties, _ := schema["properties"].(map[string]any)
	if len(properties) != 4 {
		t.Fatalf("len(properties) = %d, want 4; properties %v", len(properties), properties)
	}
	// expected maps each property to its required type and numeric bounds.
	expected := map[string]struct {
		typ     string
		minimum float64
		maximum float64
		def     float64
		hasMin  bool
		hasMax  bool
		hasDef  bool
	}{
		"query":  {typ: "string"},
		"server": {typ: "string"},
		"limit":  {typ: "integer", minimum: 1, maximum: 10, def: 5, hasMin: true, hasMax: true, hasDef: true},
		"offset": {typ: "integer", minimum: 0, def: 0, hasMin: true, hasDef: true},
	}
	// name and want hold one property expectation.
	for name, want := range expected {
		// prop holds the decoded property schema.
		prop, ok := properties[name].(map[string]any)
		if !ok {
			t.Errorf("property %s is missing or not an object", name)
			continue
		}
		if prop["type"] != want.typ {
			t.Errorf("property %s type = %v, want %s", name, prop["type"], want.typ)
		}
		// checkBound compares one optional numeric keyword to its expected value.
		checkBound := func(key string, present bool, wantValue float64) {
			// got holds the decoded numeric keyword, if present.
			got, ok := prop[key]
			if !present {
				if ok {
					t.Errorf("property %s has %s = %v, want absent", name, key, got)
				}
				return
			}
			if !ok || got != wantValue {
				t.Errorf("property %s %s = %v, want %v", name, key, got, wantValue)
			}
		}
		checkBound("minimum", want.hasMin, want.minimum)
		checkBound("maximum", want.hasMax, want.maximum)
		checkBound("default", want.hasDef, want.def)
	}
}
