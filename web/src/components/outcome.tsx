import { Ban, CircleCheck, CircleX } from "lucide-react";
import { Stamp } from "@/components/state-pill";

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
      {outcome.replaceAll("_", " ")}
    </Stamp>
  );
}
