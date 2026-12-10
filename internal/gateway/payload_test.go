// Contract: with the payloadCapture setting on, the call event of a tool,
// prompt, or resource call carries the request arguments and the upstream
// result (or the upstream JSON-RPC error as {"error":{code,message,data}});
// with the setting off the event carries neither; calls to the built-in
// Signalbox server never capture.
// Defect: payloads stored while capture is off (privacy leak), never stored
// while it is on, an error payload that is missing or has the wrong shape,
// captured Signalbox tool data, or a setting that is read once at start
// instead of on each call.
// No stronger test covers it: the telemetry tests build Call values by hand
// and the API tests insert rows by hand; only this path fills CallEvent.
package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/store"
)

func TestGateway_PayloadCaptureFollowsSetting(t *testing.T) {
	// env holds one echo upstream behind the default profile.
	env := newTestEnv(t, 1)
	env.addClient(t, "c1", "default", "token-payload")
	// The upstream answers echo calls with a JSON-RPC error when the text is "boom".
	env.upstreams["srv-aaa"].fixture.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if raw, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && strings.Contains(string(raw.Arguments), "boom") {
				return nil, &jsonrpc.Error{Code: -32001, Message: "nope", Data: json.RawMessage(`{"k":1}`)}
			}
			return next(ctx, method, req)
		}
	})
	cs := dialModern(t, env.url, "token-payload", nil)
	ctx := context.Background()

	// Capture is off: the first call stores nothing.
	callText(t, cs, "aaa__echo", map[string]any{"text": "hi"})
	off := waitForCall(t, "aaa__echo off", 10*time.Second, env.calls, "aaa__echo", OutcomeOK)
	if off.Arguments != nil || off.Result != nil {
		t.Fatalf("capture off: arguments %s result %s, want none", off.Arguments, off.Result)
	}

	if err := env.st.SetSetting(ctx, store.SettingPayloadCapture, "true"); err != nil {
		t.Fatal(err)
	}
	callText(t, cs, "aaa__echo", map[string]any{"text": "hi"})
	on := waitForCall(t, "aaa__echo on", 10*time.Second, env.calls, "aaa__echo", OutcomeOK)
	if string(on.Arguments) != `{"text":"hi"}` {
		t.Errorf("tool arguments = %s, want {\"text\":\"hi\"}", on.Arguments)
	}
	if !strings.Contains(string(on.Result), `"text":"hi"`) {
		t.Errorf("tool result = %s, want it to contain the echoed text", on.Result)
	}

	// A JSON-RPC error from the upstream becomes the error payload.
	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "aaa__echo", Arguments: map[string]any{"text": "boom"}}); err == nil {
		t.Fatal("CallTool(boom) = nil error, want the upstream error")
	}
	bad := waitForCall(t, "aaa__echo error", 10*time.Second, env.calls, "aaa__echo", OutcomeProtocolError)
	if want := `{"error":{"code":-32001,"message":"nope","data":{"k":1}}}`; string(bad.Result) != want {
		t.Errorf("error payload = %s, want %s", bad.Result, want)
	}

	// Prompt: arguments are the prompt arguments; result holds the messages.
	if _, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "aaa__greeting", Arguments: map[string]string{"who": "Ann"}}); err != nil {
		t.Fatal(err)
	}
	prompt := waitForCall(t, "aaa__greeting", 10*time.Second, env.calls, "aaa__greeting", OutcomeOK)
	if string(prompt.Arguments) != `{"who":"Ann"}` || !strings.Contains(string(prompt.Result), "Hello Ann") {
		t.Errorf("prompt payload = %s / %s, want who=Ann and Hello Ann", prompt.Arguments, prompt.Result)
	}

	// Resource: arguments are {"uri":...}; result holds the contents.
	if _, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "echo://info"}); err != nil {
		t.Fatal(err)
	}
	res := waitForCall(t, "echo://info", 10*time.Second, env.calls, "echo://info", OutcomeOK)
	if string(res.Arguments) != `{"uri":"echo://info"}` || !strings.Contains(string(res.Result), `"contents"`) {
		t.Errorf("resource payload = %s / %s, want the uri and contents", res.Arguments, res.Result)
	}

	// The setting applies per call: turning it off stops capture.
	if err := env.st.SetSetting(ctx, store.SettingPayloadCapture, "false"); err != nil {
		t.Fatal(err)
	}
	callText(t, cs, "aaa__echo", map[string]any{"text": "again"})
	again := waitForCall(t, "aaa__echo again", 10*time.Second, env.calls, "aaa__echo", OutcomeOK)
	if again.Arguments != nil || again.Result != nil {
		t.Errorf("capture switched off: arguments %s result %s, want none", again.Arguments, again.Result)
	}
}

func TestGateway_CapturesPayloadsSkipsSignalboxServer(t *testing.T) {
	env := newTestEnv(t, 1)
	if err := env.st.SetSetting(env.ctx, store.SettingPayloadCapture, "true"); err != nil {
		t.Fatal(err)
	}
	if env.gw.capturesPayloads("signalbox") {
		t.Error("capturesPayloads(signalbox) = true, want false")
	}
	if !env.gw.capturesPayloads("srv-aaa") {
		t.Error("capturesPayloads(srv-aaa) = false, want true with capture on")
	}
}
