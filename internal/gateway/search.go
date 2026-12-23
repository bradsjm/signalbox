// Parametric lexical search over a profile's authorized exposed tools: the
// immutable index, ranked pagination, and the search tool definition.
package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"sort"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/policy"
)

const (
	// defaultSearchLimit is the page size when limit is omitted.
	defaultSearchLimit = 5
	// maxSearchLimit is the largest accepted limit.
	maxSearchLimit = 10
	// exactNameScore ranks an exact exposed name above every word match.
	exactNameScore = 10000
	// nameWordScore ranks a word match in the tool name segment.
	nameWordScore = 100
	// serverLabelScore ranks a word match in the server slug or display name.
	serverLabelScore = 60
	// descriptionScore ranks a word match in a tool or server description.
	descriptionScore = 30
	// parameterScore ranks a word match in an input parameter name.
	parameterScore = 10
)

// searchInputError is the text of the error result for invalid arguments.
const searchInputError = "Invalid search arguments. Supply a JSON object with query and server strings, limit from 1 to 10, and offset of 0 or more."

// searchResultTool is the bounded definition of one matching tool.
type searchResultTool struct {
	// Name is the exact exposed tool name for the call tool.
	Name string `json:"name"`
	// Title is the optional human-readable tool title.
	Title string `json:"title,omitempty"`
	// Description is the tool description shown to the model.
	Description string `json:"description,omitempty"`
	// InputSchema is the tool input JSON Schema.
	InputSchema json.RawMessage `json:"inputSchema"`
	// OutputSchema describes the target’s structured result, if supplied.
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	// Annotations are the tool behavior hints, when present.
	Annotations *mcp.ToolAnnotations `json:"annotations,omitempty"`
}

// searchPage is the content of one search result page.
type searchPage struct {
	// Tools holds the matching tool definitions in ranked order.
	Tools []searchResultTool `json:"tools"`
	// NextOffset is the offset of the next page when more matches exist.
	NextOffset *int `json:"nextOffset,omitempty"`
}

// toolIndex is an immutable lexical search snapshot of one profile's exposed
// tools, keyed by server ID. Search only reads it.
type toolIndex map[string]indexedServer

// indexedServer holds the search data of one server's exposed tools.
type indexedServer struct {
	// slug is the server slug used by the server filter.
	slug string
	// labelWords holds the normalized words of the slug and display name.
	labelWords map[string]struct{}
	// descriptionWords holds the normalized words of the server description.
	descriptionWords map[string]struct{}
	// tools holds the exposed tools owned by this server.
	tools []indexedTool
}

// indexedTool holds the search data and output definition of one exposed tool.
type indexedTool struct {
	// name is the exact exposed tool name.
	name string
	// nameWords holds the normalized words of the tool name segment.
	nameWords map[string]struct{}
	// descriptionWords holds the normalized words of the tool description.
	descriptionWords map[string]struct{}
	// parameterWords holds the normalized words of the input parameter names.
	parameterWords map[string]struct{}
	// definition is the immutable bounded definition returned on a hit.
	definition searchResultTool
}

// searchCandidate is one scored tool with its owning server ID.
type searchCandidate struct {
	// score is the ranking score, higher first.
	score int
	// serverID breaks ties between tools with the same exposed name.
	serverID string
	// tool holds the indexed tool data of the candidate.
	tool *indexedTool
}

// searchArgs holds the validated search arguments.
type searchArgs struct {
	// Query holds words or an exact exposed name; empty browses all tools.
	Query string
	// Server holds a server slug filter; empty searches all servers.
	Server string
	// Limit holds the page size.
	Limit int
	// Offset holds the number of ranked matches to skip.
	Offset int
}

// newToolIndex builds an immutable lexical index from the authorized exposed
// tools and their server labels. The server map is keyed by server ID. Every
// kept value is copied, so later input changes do not affect the index.
func newToolIndex(tools []policy.ExposedTool, servers map[string]policy.ServerCaps, prefix string) toolIndex {
	// index holds the precomputed servers and exposed tools.
	index := make(toolIndex)
	// exposed holds one authorized tool to index.
	for _, exposed := range tools {
		if exposed.Tool == nil || wrapperName(prefix, exposed.Name) {
			continue
		}
		// srv holds the indexed server of the tool; absent until its first tool.
		srv, ok := index[exposed.ServerID]
		if !ok {
			// caps holds the server labels; zero when the server map has no entry.
			caps := servers[exposed.ServerID]
			srv = indexedServer{
				slug:             caps.Slug,
				labelWords:       wordSet(caps.Slug, caps.DisplayName),
				descriptionWords: wordSet(caps.Description),
			}
		}
		// definition holds the immutable output definition of the tool.
		definition := resultTool(exposed)
		// entry holds the search data of the exposed tool.
		entry := indexedTool{
			name:             exposed.Name,
			nameWords:        wordSet(toolNameSegment(exposed.Name, srv.slug)),
			descriptionWords: wordSet(definition.Description),
			parameterWords:   schemaPropertyWords(definition.InputSchema),
			definition:       definition,
		}
		srv.tools = append(srv.tools, entry)
		index[exposed.ServerID] = srv
	}
	return index
}

// search runs one ranked lexical search over the index. Invalid arguments
// return an error result with isError set.
func (idx toolIndex) search(raw json.RawMessage) *mcp.CallToolResult {
	// args holds the validated search arguments.
	args, ok := parseSearchArgs(raw)
	if !ok {
		return searchError()
	}
	// query holds the trimmed query text.
	query := strings.TrimSpace(args.Query)
	// browse reports an empty query that lists every authorized tool.
	browse := query == ""
	// words holds the distinct normalized words of the query.
	words := uniqueWords(normalizeWords(query))
	// filter holds the lowercased server slug filter; empty searches all servers.
	filter := strings.ToLower(strings.TrimSpace(args.Server))
	// matches holds the scored candidates across the indexed servers.
	var matches []searchCandidate
	// serverID and srv hold one indexed server per map entry.
	for serverID, srv := range idx {
		if filter != "" && strings.ToLower(srv.slug) != filter {
			continue
		}
		// i indexes the exposed tools of the server.
		for i := range srv.tools {
			// tool holds the indexed data of one exposed tool.
			tool := &srv.tools[i]
			// score holds the ranking score of the tool.
			score := 0
			if !browse {
				// word holds one query word for its best field match.
				for _, word := range words {
					score += wordScore(word, srv, tool)
				}
				if strings.EqualFold(query, tool.name) {
					score += exactNameScore
				}
				if score == 0 {
					continue
				}
			}
			matches = append(matches, searchCandidate{score: score, serverID: serverID, tool: tool})
		}
	}
	// Rank higher scores first, then exposed name and server ID for stable pages.
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if matches[i].tool.name != matches[j].tool.name {
			return matches[i].tool.name < matches[j].tool.name
		}
		return matches[i].serverID < matches[j].serverID
	})
	// page holds the selected page with an empty, non-null tools list.
	page := searchPage{Tools: []searchResultTool{}}
	// start holds the first selected match index.
	start := args.Offset
	if start < len(matches) {
		// end holds the exclusive end index bounded by the match count.
		end := start + args.Limit
		if end > len(matches) {
			end = len(matches)
		}
		// candidate holds one selected match to copy into the page.
		for _, candidate := range matches[start:end] {
			page.Tools = append(page.Tools, resultCopy(candidate.tool.definition))
		}
		if end < len(matches) {
			page.NextOffset = new(end)
		}
	}
	// rawPage holds the text representation of the page.
	rawPage, err := json.Marshal(page)
	if err != nil {
		return searchError()
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(rawPage)}},
		StructuredContent: page,
	}
}

// searchTool returns the definition of the deferred tool search wrapper.
func searchTool(name string) *mcp.Tool {
	return &mcp.Tool{
		Name: name,
		Description: "Find available tools by query, server slug, description, or parameter name. " +
			"Leave query empty to browse. Returns tool names, descriptions, input schemas, " +
			"and annotations for calling a tool by its exact name.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		InputSchema: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Words to match, or the exact exposed tool name. Empty lists all tools.",
				},
				"server": map[string]any{
					"type":        "string",
					"description": "Server slug to filter by.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"maximum":     maxSearchLimit,
					"default":     defaultSearchLimit,
					"description": "Results per page from 1 to 10, 5 when omitted.",
				},
				"offset": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"default":     0,
					"description": "Results to skip for the next page.",
				},
			},
		},
	}
}

// parseSearchArgs validates raw tool arguments and applies defaults. It
// reports false for malformed or out-of-range arguments.
func parseSearchArgs(raw json.RawMessage) (searchArgs, bool) {
	// trimmed holds the raw arguments without surrounding whitespace.
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		trimmed = []byte("{}")
	}
	if trimmed[0] != '{' {
		return searchArgs{}, false
	}
	// input holds the wire form of the arguments.
	var input struct {
		// Query is the search text.
		Query string `json:"query"`
		// Server is the server slug filter.
		Server string `json:"server"`
		// Limit is the optional page size.
		Limit *int `json:"limit"`
		// Offset is the optional skipped match count.
		Offset *int `json:"offset"`
	}
	// decoder reads one JSON object and rejects unknown fields.
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return searchArgs{}, false
	}
	// extra holds trailing data after the object; valid input ends with io.EOF.
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return searchArgs{}, false
	}
	// args holds the validated arguments with defaults applied.
	args := searchArgs{Query: input.Query, Server: input.Server, Limit: defaultSearchLimit}
	if input.Limit != nil {
		args.Limit = *input.Limit
	}
	if input.Offset != nil {
		args.Offset = *input.Offset
	}
	if args.Limit < 1 || args.Limit > maxSearchLimit || args.Offset < 0 {
		return searchArgs{}, false
	}
	return args, true
}

// searchError returns the error result for invalid search arguments.
func searchError() *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: searchInputError}},
	}
}

// wordScore returns the highest-weight field of one server and tool that
// contains the normalized query word.
func wordScore(word string, srv indexedServer, tool *indexedTool) int {
	switch {
	case hasWord(tool.nameWords, word):
		return nameWordScore
	case hasWord(srv.labelWords, word):
		return serverLabelScore
	case hasWord(tool.descriptionWords, word), hasWord(srv.descriptionWords, word):
		return descriptionScore
	case hasWord(tool.parameterWords, word):
		return parameterScore
	}
	return 0
}

// hasWord reports whether the normalized word set contains word.
func hasWord(words map[string]struct{}, word string) bool {
	// _, ok reports membership of word in the set.
	_, ok := words[word]
	return ok
}

// resultTool copies the exposed tool fields returned in search results.
func resultTool(exposed policy.ExposedTool) searchResultTool {
	// tool holds the upstream definition of the exposed tool.
	tool := exposed.Tool
	// schema holds the marshaled input schema; {} keeps the field valid JSON.
	schema, err := json.Marshal(tool.InputSchema)
	if err != nil || len(schema) == 0 || string(schema) == "null" {
		schema = []byte("{}")
	}
	// output snapshots the optional schema from the validated upstream definition.
	var output json.RawMessage
	if tool.OutputSchema != nil {
		output, _ = json.Marshal(tool.OutputSchema)
	}
	return searchResultTool{OutputSchema: output,
		Name:        exposed.Name,
		Title:       tool.Title,
		Description: tool.Description,
		InputSchema: schema,
		Annotations: cloneAnnotations(tool.Annotations),
	}
}

// resultCopy returns a result tool with schema bytes and annotations
// independent of the index snapshot.
func resultCopy(definition searchResultTool) searchResultTool {
	// cp holds the independent copy of definition.
	cp := definition
	cp.InputSchema = bytes.Clone(definition.InputSchema)
	cp.OutputSchema = bytes.Clone(definition.OutputSchema)
	cp.Annotations = cloneAnnotations(definition.Annotations)
	return cp
}

// cloneAnnotations returns an independent copy of tool annotations.
func cloneAnnotations(annotations *mcp.ToolAnnotations) *mcp.ToolAnnotations {
	if annotations == nil {
		return nil
	}
	// cp holds the value copy of the annotations.
	cp := *annotations
	if annotations.DestructiveHint != nil {
		cp.DestructiveHint = new(*annotations.DestructiveHint)
	}
	if annotations.OpenWorldHint != nil {
		cp.OpenWorldHint = new(*annotations.OpenWorldHint)
	}
	return &cp
}

// toolNameSegment returns the tool name after the server slug and separator.
func toolNameSegment(name, slug string) string {
	if slug == "" || !strings.HasPrefix(name, slug) {
		return name
	}
	// rest holds the name after the slug prefix.
	rest := name[len(slug):]
	// cut holds the byte index of the first tool name rune after the separator.
	cut := 0
	for i, r := range rest {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cut = i
			break
		}
	}
	if cut == 0 || cut == len(rest) {
		return name
	}
	return rest[cut:]
}

// schemaPropertyWords returns the normalized words of every property name in
// a JSON Schema. Invalid or non-object schemas yield an empty set.
func schemaPropertyWords(raw json.RawMessage) map[string]struct{} {
	// words holds the normalized property name words found in the schema.
	words := map[string]struct{}{}
	// root holds the decoded schema value.
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return words
	}
	// pending holds the schema values still to inspect.
	pending := []any{root}
	for len(pending) > 0 {
		// node holds the next schema value to inspect.
		node := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch value := node.(type) {
		case map[string]any:
			// properties holds the property definitions of this schema object.
			if properties, ok := value["properties"].(map[string]any); ok {
				// name and sub hold one property name and its schema.
				for name, sub := range properties {
					addWords(words, name)
					pending = append(pending, sub)
				}
			}
			// key and child hold each other child value of the schema object.
			for key, child := range value {
				if key == "properties" {
					continue
				}
				pending = append(pending, child)
			}
		case []any:
			pending = append(pending, value...)
		}
	}
	return words
}

// uniqueWords returns the distinct words in first-seen order.
func uniqueWords(words []string) []string {
	// seen marks the words already kept.
	seen := map[string]struct{}{}
	// out holds the distinct words.
	var out []string
	// word holds one input word to keep once.
	for _, word := range words {
		if _, ok := seen[word]; ok {
			continue
		}
		seen[word] = struct{}{}
		out = append(out, word)
	}
	return out
}

// wordSet returns the set of normalized words in the given strings.
func wordSet(values ...string) map[string]struct{} {
	// set holds the normalized words of every value.
	set := map[string]struct{}{}
	// value holds one string to tokenize.
	for _, value := range values {
		addWords(set, value)
	}
	return set
}

// addWords adds the normalized words of s to the set.
func addWords(set map[string]struct{}, s string) {
	// word holds one normalized word of s.
	for _, word := range normalizeWords(s) {
		set[word] = struct{}{}
	}
}

// normalizeWords splits text on separators, camel case, and acronym boundaries
// and lowercases each word.
func normalizeWords(s string) []string {
	// out holds the normalized words in order.
	var out []string
	// runes holds the text runes for case boundary checks.
	runes := []rune(s)
	// start marks the first rune index of the current word.
	start := -1
	// flush appends the word from start to end, exclusive.
	flush := func(end int) {
		if start >= 0 && end > start {
			out = append(out, strings.ToLower(string(runes[start:end])))
		}
		start = -1
	}
	// i and r hold one rune position and value.
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush(i)
			continue
		}
		if start < 0 {
			start = i
			continue
		}
		// prev holds the previous rune of the current word.
		prev := runes[i-1]
		// nextLower reports whether the next rune continues lowercase text.
		nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
		if unicode.IsUpper(r) && (unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower)) {
			flush(i)
			start = i
		}
	}
	flush(len(runes))
	return out
}
