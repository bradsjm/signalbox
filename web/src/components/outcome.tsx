import { Ban, CircleCheck, CircleX } from "lucide-react";
import { Stamp } from "@/components/state-pill";

/** Sentence-case label of each call outcome, in the order of the Activity outcome filter. */
export const OUTCOME_LABELS: Record<string, string> = {
  ok: "OK",
  tool_error: "Tool error",
  protocol_error: "Protocol error",
  denied: "Denied",
  unknown: "Unknown tool",
  not_ready: "Not ready",
  timeout: "Timeout",
  cancelled: "Cancelled",
  input_required: "Input required",
};

/** Returns true for an outcome that counts as an error, as `telemetry.IsErrorOutcome` defines it. */
export function isErrorOutcome(outcome: string): boolean {
  return !["ok", "cancelled", "input_required"].includes(outcome);
}

/** Props of `Outcome`. */
type OutcomeProps = {
  /** Outcome of a call, for example `ok`, `tool_error`, or `denied`. */
  outcome: string;
};

/**
 * Stamp with the icon and text label of the outcome of a call: pass for `ok`, caution for `denied`,
 * and fail for every other outcome. The label carries the meaning; the icon and color support it.
 */
export function Outcome({ outcome }: OutcomeProps) {
  /** Icon component of the outcome. */
  const Icon = outcome === "ok" ? CircleCheck : outcome === "denied" ? Ban : CircleX;
  /** Text color of the stamp. */
  const tone =
    outcome === "ok" ? "text-success" : outcome === "denied" ? "text-warning" : "text-destructive";
  return (
    <Stamp className={tone}>
      <Icon aria-hidden="true" />
      {OUTCOME_LABELS[outcome] ?? outcome.replaceAll("_", " ")}
    </Stamp>
  );
}
