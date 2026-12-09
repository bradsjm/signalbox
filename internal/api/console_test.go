// Tests of the admin console operations (tools/call, resources/read, prompts/get).
// Contract: the console reaches the upstream directly through the supervisor
// session and returns results, upstream errors, and input requests as data
// with an outcome; an unknown server is 404 and a server that is not Ready is 409.
// Defect: arguments, input responses, the request state, or the elicitation
// capability meta not forwarded; an upstream JSON-RPC error or isError result
// mapped to an HTTP error; a stopped server reported as a call result.
// No stronger existing test covers this: these operations are new, and the
// gateway tests cover only the /mcp path with profiles.
package api

import (
	"net/http"
	"testing"
)

// consoleBody is the decoded console response of the tests.
type consoleBody struct {
	// Outcome classifies the call.
	Outcome string `json:"outcome"`
	// Result is the MCP result.
	Result map[string]any `json:"result"`
	// Error is the upstream error.
	Error *struct {
		// Code is the JSON-RPC code.
		Code int64 `json:"code"`
	} `json:"error"`
}

// firstText returns field text of the first element of the list under key,
// optionally inside its content object.
func firstText(t *testing.T, result map[string]any, key string, nested bool) string {
	t.Helper()
	// list holds the content, contents, or messages list.
	list, _ := result[key].([]any)
	if len(list) == 0 {
		t.Fatalf("result[%q] is empty: %v", key, result)
	}
	// item holds the first element.
	item, _ := list[0].(map[string]any)
	if nested {
		item, _ = item["content"].(map[string]any)
	}
	// text holds the text field.
	text, _ := item["text"].(string)
	return text
}

// TestConsole_CallsReachTheUpstream checks each console operation against
// the echo fixture.
func TestConsole_CallsReachTheUpstream(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	id := e.addRemote(cookie, "echo")
	// call posts one console request and decodes a 200 response.
	call := func(t *testing.T, op string, body any) consoleBody {
		t.Helper()
		r := e.do(http.MethodPost, "/api/v1/servers/"+id+"/"+op, body, cookie)
		if r.status != http.StatusOK {
			t.Fatalf("%s status = %d: %s", op, r.status, r.body)
		}
		// out holds the decoded body.
		var out consoleBody
		r.decode(t, &out)
		return out
	}

	t.Run("arguments pass through", func(t *testing.T) {
		out := call(t, "tools/call", map[string]any{"name": "echo", "arguments": map[string]any{"text": "console-7c1"}})
		if out.Outcome != "ok" || firstText(t, out.Result, "content", false) != "console-7c1" {
			t.Fatalf("echo = %+v, want ok with console-7c1", out)
		}
	})
	t.Run("isError result is data", func(t *testing.T) {
		out := call(t, "tools/call", map[string]any{"name": "fail"})
		if out.Outcome != "tool_error" || out.Result["isError"] != true {
			t.Fatalf("fail = %+v, want tool_error with isError", out)
		}
	})
	t.Run("JSON-RPC error is data", func(t *testing.T) {
		out := call(t, "tools/call", map[string]any{"name": "nope"})
		if out.Outcome != "protocol_error" || out.Error == nil || out.Error.Code == 0 {
			t.Fatalf("nope = %+v, want protocol_error with a code", out)
		}
	})
	t.Run("input request and retry", func(t *testing.T) {
		first := call(t, "tools/call", map[string]any{"name": "ask_name"})
		// requests holds the input requests of the first result.
		requests, _ := first.Result["inputRequests"].(map[string]any)
		// name holds the name request.
		name, _ := requests["name"].(map[string]any)
		if first.Outcome != "input_required" || name["method"] != "elicitation/create" {
			t.Fatalf("ask_name = %+v, want input_required with an elicitation request", first)
		}
		// state holds the opaque upstream state to echo.
		state, _ := first.Result["requestState"].(string)
		retry := call(t, "tools/call", map[string]any{
			"name": "ask_name", "requestState": state,
			"inputResponses": map[string]any{"name": map[string]any{"action": "accept", "content": map[string]any{"name": "Ada"}}},
		})
		if retry.Outcome != "ok" || firstText(t, retry.Result, "content", false) != "Hello Ada" {
			t.Fatalf("ask_name retry = %+v, want ok with Hello Ada", retry)
		}
	})
	t.Run("invalid input responses are 422", func(t *testing.T) {
		r := e.do(http.MethodPost, "/api/v1/servers/"+id+"/tools/call", map[string]any{
			"name": "ask_name", "inputResponses": map[string]any{"name": map[string]any{"bad": 1}},
		}, cookie)
		if r.status != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422: %s", r.status, r.body)
		}
	})
	t.Run("resource read", func(t *testing.T) {
		out := call(t, "resources/read", map[string]any{"uri": "echo://item/42"})
		if out.Outcome != "ok" || firstText(t, out.Result, "contents", false) != "item echo://item/42" {
			t.Fatalf("read = %+v, want ok with item echo://item/42", out)
		}
	})
	t.Run("prompt arguments pass through", func(t *testing.T) {
		out := call(t, "prompts/get", map[string]any{"name": "greeting", "arguments": map[string]string{"who": "Ada"}})
		if out.Outcome != "ok" || firstText(t, out.Result, "messages", true) != "Hello Ada" {
			t.Fatalf("prompt = %+v, want ok with Hello Ada", out)
		}
	})
}

// TestConsole_RejectsUnknownAndStoppedServers checks the problem statuses
// for a missing server and a server that is not Ready.
func TestConsole_RejectsUnknownAndStoppedServers(t *testing.T) {
	e := newEnv(t)
	cookie := e.login()
	// r holds the create response of a disabled server, which never dials.
	r := e.do(http.MethodPost, "/api/v1/servers", map[string]any{
		"slug": "off", "displayName": "off", "enabled": false, "profileIds": []string{},
		"spec": echoSpec("http://127.0.0.1:9/mcp"),
	}, cookie)
	if r.status != http.StatusCreated {
		t.Fatalf("create status = %d: %s", r.status, r.body)
	}
	// created holds the new server ID.
	var created struct {
		ID string `json:"id"`
	}
	r.decode(t, &created)
	// cases lists each server ID with its expected status.
	cases := []struct {
		name, id string
		want     int
	}{
		{"unknown", "missing", http.StatusNotFound},
		{"stopped", created.ID, http.StatusConflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.do(http.MethodPost, "/api/v1/servers/"+c.id+"/tools/call", map[string]any{"name": "echo"}, cookie)
			if got.status != c.want {
				t.Fatalf("status = %d, want %d: %s", got.status, c.want, got.body)
			}
		})
	}
}
