import { Meter as MeterPrimitive } from "@base-ui/react/meter";
import { cn } from "@/lib/utils";

/** Semantic fill tone of a Meter bar. */
export type MeterTone = "default" | "success" | "warning" | "danger";

/** Fill color classes mapped to each meter tone. */
const TONE_FILL: Record<MeterTone, string> = {
  default: "bg-primary",
  success: "bg-success",
  warning: "bg-warning",
  danger: "bg-destructive",
};

/** Props of `BudgetMeter`. */
type BudgetMeterProps = {
  /** Current value. */
  value: number;
  /** Minimum value; defaults to 0. */
  min?: number;
  /** Maximum value. */
  max: number;
  /** Accessible label of the meter. */
  label: string;
  /** Value that assistive technology reads, for example `210 MiB of 512 MiB`; defaults to the percent. */
  valueText?: string;
  /** Semantic color tone of the fill bar. */
  tone?: MeterTone;
  /** Optional extra classes on the root wrapper. */
  className?: string;
};

/** Accessible horizontal meter gauge built on Base UI `Meter`. */
export function BudgetMeter({
  value,
  min = 0,
  max,
  label,
  valueText,
  tone = "default",
  className,
}: BudgetMeterProps) {
  /** Clamped meter value so ARIA attributes remain inside `[min, max]`. */
  const clamped = Math.min(max, Math.max(min, value));
  return (
    <MeterPrimitive.Root
      value={clamped}
      min={min}
      max={max}
      aria-label={label}
      getAriaValueText={valueText === undefined ? undefined : () => valueText}
      className={cn("grid gap-1.5", className)}
    >
      <MeterPrimitive.Track className="h-2 w-full overflow-hidden rounded-full border border-border bg-muted">
        <MeterPrimitive.Indicator
          className={cn(
            "h-full rounded-full transition-[background-color] duration-200 ease-out motion-safe:transition-[width,background-color]",
            TONE_FILL[tone],
          )}
        />
      </MeterPrimitive.Track>
    </MeterPrimitive.Root>
  );
}
