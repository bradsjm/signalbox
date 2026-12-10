import { BudgetMeter, type MeterTone } from "@/components/ui/meter";
import { cn } from "@/lib/utils";
import type { ContainerUsage, UsageReading } from "./container-usage";

/** Text colour of the warning and danger tones, as the error rate uses them. */
const TONE_TEXT: Partial<Record<MeterTone, string>> = {
  warning: "text-warning",
  danger: "text-destructive",
};

/** Props of `UsageMeter`. */
type UsageMeterProps = {
  /** Accessible name of the meter, for example "CPU" or "E2E stdio CPU". */
  label: string;
  /** Reading that the bar and the text show. */
  reading: UsageReading;
  /** `compact` shows the percent for a table cell; `full` shows the value with its limit. */
  variant: "compact" | "full";
};

/**
 * Container resource bar with its value as text. The meter carries the full value for assistive
 * technology, so the visible text is hidden from it. Both parts have fixed widths, so table
 * columns stay still while the values change and the bars of stacked rows line up.
 */
export function UsageMeter({ label, reading, variant }: UsageMeterProps) {
  return (
    <div className="inline-flex items-center gap-2 align-middle">
      <BudgetMeter
        label={label}
        value={reading.share}
        max={1}
        valueText={reading.valueText}
        tone={reading.tone}
        className={cn("shrink-0", variant === "compact" ? "w-10" : "w-20")}
      />
      <span
        aria-hidden="true"
        className={cn(
          "font-mono text-xs whitespace-nowrap tabular-nums",
          // Fixed text widths keep the bars of stacked rows in one column; 20ch fits
          // "1023 MiB of 16.0 GiB", the longest memory value.
          variant === "compact" ? "w-[4ch] text-right" : "min-w-[20ch] text-right",
          TONE_TEXT[reading.tone],
        )}
      >
        {variant === "compact" ? reading.text : reading.valueText}
      </span>
    </div>
  );
}

/** Props of `UsageBars`. */
type UsageBarsProps = {
  /** Display name of the server; it names the two meters for assistive technology. */
  serverName: string;
  /** CPU and memory readings of the server. */
  usage: ContainerUsage;
};

/**
 * CPU and memory bars stacked in one table cell, each with a short visible label and its percent.
 * Two lines of 16px fit the row height of a server row, so the rows keep their height.
 */
export function UsageBars({ serverName, usage }: UsageBarsProps) {
  /** Visible label, accessible name, and reading of each bar. */
  const bars: [string, string, UsageReading][] = [
    ["CPU", `${serverName} CPU`, usage.cpu],
    ["Memory", `${serverName} memory`, usage.memory],
  ];
  return (
    <div className="grid gap-0.5">
      {bars.map(([short, label, reading]) => (
        <div key={short} className="flex items-center gap-1.5 leading-4">
          <span aria-hidden="true" className="w-11 text-[0.6875rem] text-muted-foreground">
            {short}
          </span>
          <UsageMeter label={label} reading={reading} variant="compact" />
        </div>
      ))}
    </div>
  );
}
