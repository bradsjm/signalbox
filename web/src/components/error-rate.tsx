import { errorRateTone, formatErrorRate } from "@/lib/format";
import { cn } from "@/lib/utils";

/** Text colour of each error-rate tone. */
export const TONE_CLASS = { danger: "text-destructive", warning: "text-warning" } as const;

/** Props of `ErrorRate`. */
type ErrorRateProps = {
  /** Call count of the period. */
  calls: number;
  /** Error count of the period. */
  errors: number;
  /** Extra classes. */
  className?: string;
};

/** Error share as a percent, coloured warning from 1% and danger from 5%, with tabular digits. */
export function ErrorRate({ calls, errors, className }: ErrorRateProps) {
  /** Status tone of the share, or undefined for a normal share. */
  const tone = errorRateTone(calls, errors);
  return (
    <span className={cn("tabular-nums", tone && TONE_CLASS[tone], className)}>
      {formatErrorRate(calls, errors)}
    </span>
  );
}
