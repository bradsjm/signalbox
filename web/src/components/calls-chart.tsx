import { useMemo } from "react";
import { Bar, BarChart, CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import type { CallStats, StatsBucket } from "@/api/gen/signalbox";
import { LoadError, type LoadErrorQuery } from "@/components/load-error";
import {
  type ChartConfig,
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
} from "@/components/ui/chart";
import { formatDateTime, formatLatency } from "@/lib/format";

/** Series of the call chart: successful calls and errors share the stacked bars, so the bar height is the total. */
const CALLS_CONFIG = {
  ok: { label: "Successful", color: "var(--series)" },
  errors: { label: "Errors", color: "var(--signal-red)" },
} satisfies ChartConfig;

/** Series of the duration chart. */
const P95_CONFIG = { p95Ms: { label: "p95 (ms)", color: "var(--ink-2)" } } satisfies ChartConfig;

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

/** One chart row: the counts of a bucket, and its p95 duration when it has calls. */
type ChartRow = {
  /** RFC 3339 start of the bucket, the unique key of the row. */
  start: string;
  /** All calls of the bucket. */
  calls: number;
  /** Successful calls. */
  ok: number;
  /** Calls with an error. */
  errors: number;
  /** p95 duration in milliseconds, or null without calls, because then nothing was measured. */
  p95Ms: number | null;
  /** True when no neighbor bucket has calls, so the p95 value has no line and needs a dot. */
  isolated: boolean;
};

/**
 * Returns the chart rows of the statistics buckets. A bucket without calls has no p95, so the p95
 * line breaks there instead of falling to zero.
 */
export function chartRows(buckets: StatsBucket[]): ChartRow[] {
  return buckets.map((bucket, index) => ({
    start: bucket.start,
    calls: bucket.calls,
    ok: bucket.calls - bucket.errors,
    errors: bucket.errors,
    p95Ms: bucket.calls > 0 ? Math.round(bucket.p95Ms) : null,
    isolated: bucket.calls > 0 && !buckets[index - 1]?.calls && !buckets[index + 1]?.calls,
  }));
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
  /** Chart rows, one per bucket. */
  const rows = useMemo(() => chartRows(stats?.buckets ?? []), [stats]);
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
      <div className="h-48 rounded-xs bg-pressed" />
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
              strokeWidth={1.5}
              // A value between two gaps has no line segment, so only it shows a dot.
              dot={({ cx, cy, index, payload }) =>
                (payload as ChartRow).isolated ? (
                  <circle key={index} cx={cx} cy={cy} r={1.5} fill="var(--color-p95Ms)" />
                ) : null
              }
              isAnimationActive={false}
            />
          </LineChart>
        </ChartContainer>
      </figure>
    </div>
  );
}
