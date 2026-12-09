import { useMemo } from "react";
import { Bar, BarChart, CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import type { CallStats } from "@/api/gen/signalbox";
import { LoadError, type LoadErrorQuery } from "@/components/load-error";
import {
  type ChartConfig,
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
} from "@/components/ui/chart";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { formatDateTime, formatLatency } from "@/lib/format";

/** Statistics windows that the control offers, with their labels. */
const WINDOWS: SegmentedOption<"1h" | "24h" | "7d">[] = [
  { value: "1h", label: "1h" },
  { value: "24h", label: "24h" },
  { value: "7d", label: "7d" },
];

/** Statistics window of the call charts. */
export type StatsWindow = "1h" | "24h" | "7d";

/** Series of the call chart: successful calls and errors share the stacked bars, so the bar height is the total. */
const CALLS_CONFIG = {
  ok: { label: "Successful", color: "var(--primary)" },
  errors: { label: "Errors", color: "var(--destructive)" },
} satisfies ChartConfig;

/** Series of the duration chart. */
const P95_CONFIG = { p95Ms: { label: "p95 (ms)", color: "var(--success)" } } satisfies ChartConfig;

/** Props of `WindowSelect`. */
type WindowSelectProps = {
  /** Selected window. */
  value: StatsWindow;
  /** Called with the window that the user picks. */
  onChange: (value: StatsWindow) => void;
};

/** Segmented window switcher for the call charts. */
export function WindowSelect({ value, onChange }: WindowSelectProps) {
  return (
    <SegmentedControl
      aria-label="Window"
      size="sm"
      options={WINDOWS}
      value={value}
      onValueChange={onChange}
    />
  );
}

/** Props of `CallsChart`. */
type CallsChartProps = {
  /** Statistics query; its data is undefined while it loads and after a load that failed. */
  query: LoadErrorQuery & { data: CallStats | undefined };
};

/** Formats a bucket start as the time of day, or as a date for the seven-day window. */
function tickLabel(iso: string, window: string): string {
  /** Bucket start. */
  const date = new Date(iso);
  return window === "7d"
    ? date.toLocaleDateString(undefined, { day: "numeric", month: "short" })
    : date.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
}

/**
 * Two charts of the call statistics: stacked bars of calls and errors, and a line of the p95
 * duration. A bucket's errors are a part of its calls, so the bars stack the successful calls
 * under the errors and the bar height is the call count. A window without calls shows a message.
 * Without statistics the charts show a loading skeleton, or the load error with Retry when the
 * query failed.
 */
export function CallsChart({ query }: CallsChartProps) {
  /** Statistics from the API; undefined while they load or after a load that failed. */
  const stats = query.data;
  /** Window of the statistics, which decides the tick format. */
  const span = stats?.window ?? "";
  /** Chart rows: one per bucket, keyed by its unique start time, with the successful call count. */
  const rows = useMemo(
    () =>
      (stats?.buckets ?? []).map((bucket) => ({
        start: bucket.start,
        calls: bucket.calls,
        ok: bucket.calls - bucket.errors,
        errors: bucket.errors,
        p95Ms: Math.round(bucket.p95Ms),
      })),
    [stats],
  );
  /** Formats a bucket start for an axis tick. */
  const tick = (iso: string) => tickLabel(iso, span);
  /** Formats the tooltip heading of the call chart: the bucket start and the total calls of the bucket. */
  const callsHeading = (iso: unknown, items: readonly { payload?: { calls?: number } }[]) =>
    `${formatDateTime(String(iso))}, ${items[0]?.payload?.calls ?? 0} calls`;
  /** Formats the tooltip heading of the p95 chart: the bucket start. */
  const heading = (iso: unknown) => formatDateTime(String(iso));
  if (!stats) {
    return query.isError ? (
      <LoadError queries={[query]} className="min-h-48" />
    ) : (
      <div className="h-48 rounded-md bg-muted motion-safe:animate-pulse" />
    );
  }
  if (!stats.buckets?.some((bucket) => bucket.calls > 0)) {
    return <p className="text-sm text-muted-foreground">No calls in this period.</p>;
  }
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <figure className="sb-surface grid gap-2 p-4">
        <figcaption className="sb-heading">Calls and errors</figcaption>
        <ChartContainer config={CALLS_CONFIG} className="aspect-auto h-48 w-full">
          <BarChart data={rows} accessibilityLayer>
            <CartesianGrid vertical={false} />
            <XAxis dataKey="start" tickFormatter={tick} tickLine={false} minTickGap={24} />
            <YAxis allowDecimals={false} width="auto" />
            <ChartTooltip content={<ChartTooltipContent labelFormatter={callsHeading} />} />
            <ChartLegend content={<ChartLegendContent />} />
            <Bar dataKey="ok" stackId="calls" fill="var(--color-ok)" isAnimationActive={false} />
            <Bar
              dataKey="errors"
              stackId="calls"
              fill="var(--color-errors)"
              isAnimationActive={false}
            />
          </BarChart>
        </ChartContainer>
      </figure>
      <figure className="sb-surface grid gap-2 p-4">
        <figcaption className="sb-heading">p95 latency</figcaption>
        <ChartContainer config={P95_CONFIG} className="aspect-auto h-48 w-full">
          <LineChart data={rows} accessibilityLayer>
            <CartesianGrid vertical={false} />
            <XAxis dataKey="start" tickFormatter={tick} tickLine={false} minTickGap={24} />
            <YAxis
              allowDecimals={false}
              width="auto"
              tickFormatter={(ms: number) => formatLatency(ms)}
            />
            <ChartTooltip content={<ChartTooltipContent labelFormatter={heading} />} />
            <Line
              dataKey="p95Ms"
              type="monotone"
              stroke="var(--color-p95Ms)"
              dot={false}
              isAnimationActive={false}
            />
          </LineChart>
        </ChartContainer>
      </figure>
    </div>
  );
}
