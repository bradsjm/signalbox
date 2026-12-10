// Contract: `payloadPartView` shows a part that the gateway cut at 64 KiB (a JSON string under
// `truncated`) as its raw JSON text with wrapping, and every other part as 2-space indented JSON,
// with `null` for a missing part.
// Defect: the drawer shows a cut part as one escaped string line, so the copied text is not the
// stored JSON prefix, or it shows an intact string argument without its quotes.
// Contract: `showsCaptureOffNotice` is true only for a call without a payload, while capture is on,
// that the gateway would have captured.
// Defect: the drawer claims that capture was off for a denied or unknown call or a Signalbox tool
// call, which never store a payload, or for a call that has a payload.
// No stronger test covers it: the Go tests cover the stored payload format, and no other web test
// maps a payload or the notice condition.
import { describe, expect, it } from "vitest";
import type { CallRecord } from "@/api/gen/signalbox";
import { payloadPartView, showsCaptureOffNotice } from "./call-payload";

describe("payloadPartView", () => {
  it("shows a cut part as raw JSON text and other parts as indented JSON", () => {
    expect(payloadPartView('{"content":[{"type":"text","text":"ab', true)).toEqual({
      code: '{"content":[{"type":"text","text":"ab',
      language: "text",
      cut: true,
    });
    expect(payloadPartView({ text: "hi", n: [1] }, true)).toEqual({
      code: '{\n  "text": "hi",\n  "n": [\n    1\n  ]\n}',
      language: "json",
      cut: false,
    });
    expect(payloadPartView("intact", false)).toEqual({
      code: '"intact"',
      language: "json",
      cut: false,
    });
    expect(payloadPartView(null, true)).toEqual({ code: "null", language: "json", cut: false });
    expect(payloadPartView(undefined, false)).toEqual({
      code: "null",
      language: "json",
      cut: false,
    });
  });

  it("highlights indented JSON up to 200 000 characters and shows longer JSON as plain text", () => {
    // The wrapper `{\n  "t": "` plus `"\n}` adds 13 characters to the repeated text.
    const atLimit = payloadPartView({ t: "x".repeat(199_987) }, false);
    expect(atLimit.code.length).toBe(200_000);
    expect(atLimit.language).toBe("json");
    const aboveLimit = payloadPartView({ t: "x".repeat(199_988) }, false);
    expect(aboveLimit.code.length).toBe(200_001);
    expect(aboveLimit.language).toBe("text");
    expect(aboveLimit.cut).toBe(false);
  });
});

/** Returns a stored call with the given overrides. */
function call(overrides: Partial<CallRecord>): CallRecord {
  return {
    id: "c1",
    startedAt: "2026-12-01T10:00:00Z",
    durationMs: 12,
    clientId: "k1",
    agentName: "agent",
    agentVersion: "1.0",
    era: "modern",
    serverId: "s1",
    kind: "tool",
    name: "echo__echo",
    outcome: "ok",
    error: "",
    hasPayload: false,
    ...overrides,
  };
}

describe("showsCaptureOffNotice", () => {
  it.each([
    ["no payload, capture on", call({}), true, true],
    ["no payload, capture off", call({}), false, false],
    ["payload, capture on", call({ hasPayload: true }), true, false],
    ["not ready call without payload", call({ outcome: "not_ready" }), true, true],
    ["denied call", call({ outcome: "denied" }), true, false],
    ["unknown call", call({ outcome: "unknown", serverId: "" }), true, false],
    ["Signalbox tool call", call({ serverId: "signalbox" }), true, false],
  ])("%s", (_name, record, captureOn, expected) => {
    expect(showsCaptureOffNotice(record, captureOn)).toBe(expected);
  });
});
