import { Ban, CircleCheck, CircleX } from "lucide-react";
import { cn } from "@/lib/utils";

/** Props of `Outcome`. */
type OutcomeProps = {
  /** Outcome of a call, for example `ok`, `tool_error`, or `denied`. */
  outcome: string;
};

/** Icon and text label of the outcome of a call; the label carries the meaning, the icon and color support it. */
export function Outcome({ outcome }: OutcomeProps) {
  /** Icon component of the outcome. */
  const Icon = outcome === "ok" ? CircleCheck : outcome === "denied" ? Ban : CircleX;
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1",
        outcome === "ok"
          ? "text-success"
          : outcome === "denied"
            ? "text-warning"
            : "text-destructive",
      )}
    >
      <Icon className="size-3.5" aria-hidden="true" />
      {outcome.replaceAll("_", " ")}
    </span>
  );
}
