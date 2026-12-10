import type { CallRecord } from "@/api/gen/signalbox";
import type { CodeLanguage } from "@/components/code-block";

/** Display form of one captured payload part: the arguments or the result of a call. */
export type PayloadPartView = {
  /** Text that the code view shows and that its Copy button copies. */
  code: string;
  /** Syntax language of the text. */
  language: CodeLanguage;
  /** True when the text is the cut start of a larger JSON value, so its long line wraps. */
  cut: boolean;
};

/** Longest text that the view highlights; Shiki blocks the main thread on longer text. */
const HIGHLIGHT_LIMIT = 200_000;

/**
 * Returns the display form of one payload part. The gateway replaces a part above 64 KiB with a
 * JSON string of its first 64 KiB and sets `truncated` (TDS 5.6.2), so under `truncated` a string
 * part shows as that raw JSON text, not as an escaped string. Other parts show as indented JSON;
 * a missing part shows as `null`.
 */
export function payloadPartView(part: unknown, truncated: boolean): PayloadPartView {
  if (truncated && typeof part === "string") {
    return { code: part, language: "text", cut: true };
  }
  /** Indented JSON of the part. */
  const code = JSON.stringify(part ?? null, null, 2);
  return { code, language: code.length <= HIGHLIGHT_LIMIT ? "json" : "text", cut: false };
}

/** Outcomes of calls that the gateway refuses before routing; they never store a payload. */
const REFUSED_OUTCOMES = new Set(["denied", "unknown"]);

/** Server ID of the built-in Signalbox tools, whose calls never store a payload. */
const SIGNALBOX_SERVER_ID = "signalbox";

/**
 * Reports whether the drawer states that payload capture was off for a call. That is true for a
 * call without a payload while capture is on now, unless the gateway never stores a payload for
 * the call: a denied or unknown call, or a call to the built-in Signalbox tools.
 */
export function showsCaptureOffNotice(call: CallRecord, captureOn: boolean): boolean {
  return (
    captureOn &&
    !call.hasPayload &&
    !REFUSED_OUTCOMES.has(call.outcome) &&
    call.serverId !== SIGNALBOX_SERVER_ID
  );
}
