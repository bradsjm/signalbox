import * as React from "react";
import type { DefaultTooltipContentProps, TooltipValueType } from "recharts";
import * as RechartsPrimitive from "recharts";
import { cn } from "@/lib/utils";

/** Series of a chart by data key: the label in the tooltip and legend, and the series color. */
export type ChartConfig = Record<string, { label: string; color: string }>;

/** Series of the chart that renders the current tooltip or legend. */
const ChartContext = React.createContext<ChartConfig>({});

/**
 * Responsive chart frame. It sets `--color-<key>` to the color of each series, styles the recharts
 * axes, grid, and cursor with the design tokens, and gives the tooltip and legend their labels.
 */
function ChartContainer({
  config,
  className,
  style,
  children,
  ...props
}: React.ComponentProps<"div"> & {
  /** Series of the chart. */
  config: ChartConfig;
  /** Recharts chart. */
  children: React.ComponentProps<typeof RechartsPrimitive.ResponsiveContainer>["children"];
}) {
  /** Custom properties with the color of each series. */
  const colors = Object.fromEntries(
    Object.entries(config).map(([key, series]) => [`--color-${key}`, series.color]),
  );
  return (
    <ChartContext.Provider value={config}>
      <div
        data-slot="chart"
        className={cn(
          "flex aspect-video justify-center text-xs [&_.recharts-cartesian-axis-tick_text]:fill-muted-foreground [&_.recharts-cartesian-axis-tick_text]:text-2xs [&_.recharts-cartesian-axis-tick_text]:font-medium [&_.recharts-cartesian-grid_line[stroke='#ccc']]:stroke-border [&_.recharts-curve.recharts-tooltip-cursor]:stroke-border [&_.recharts-dot[stroke='#fff']]:stroke-transparent [&_.recharts-layer]:outline-hidden [&_.recharts-rectangle.recharts-tooltip-cursor]:fill-pressed [&_.recharts-surface]:outline-hidden",
          className,
        )}
        style={{ ...colors, ...style }}
        {...props}
      >
        <RechartsPrimitive.ResponsiveContainer initialDimension={{ width: 320, height: 200 }}>
          {children}
        </RechartsPrimitive.ResponsiveContainer>
      </div>
    </ChartContext.Provider>
  );
}

/** Tooltip of a chart; pass `ChartTooltipContent` as its content. */
const ChartTooltip = RechartsPrimitive.Tooltip;

/**
 * Tooltip content of a chart: the heading that `labelFormatter` returns, then one row per series
 * with its color, its label, and its value.
 */
function ChartTooltipContent({
  active,
  payload,
  label,
  labelFormatter,
}: Pick<
  DefaultTooltipContentProps<TooltipValueType, string | number>,
  "payload" | "label" | "labelFormatter"
> & {
  /** True while the pointer is over a data point; recharts sets it. */
  active?: boolean;
}) {
  /** Series of the chart. */
  const config = React.useContext(ChartContext);
  if (!active || !payload?.length) {
    return null;
  }
  return (
    <div className="grid min-w-32 items-start gap-1.5 rounded-md border border-border bg-popover px-2.5 py-1.5 text-xs shadow-pop">
      <div className="font-medium">{labelFormatter ? labelFormatter(label, payload) : label}</div>
      <div className="grid gap-1.5">
        {payload.map((item) => (
          <div key={String(item.dataKey)} className="flex w-full items-center gap-2">
            <div
              className="size-2.5 shrink-0 rounded-[2px]"
              style={{ backgroundColor: item.color }}
            />
            <div className="flex flex-1 items-center justify-between leading-none">
              <span className="text-muted-foreground">
                {config[String(item.dataKey)]?.label ?? item.name}
              </span>
              {item.value != null && (
                <span className="font-medium text-foreground tabular-nums">
                  {item.value.toLocaleString()}
                </span>
              )}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

/** Legend of a chart; pass `ChartLegendContent` as its content. */
const ChartLegend = RechartsPrimitive.Legend;

/** Legend content of a chart: a color square and the label of each series, under the chart. */
function ChartLegendContent({ payload }: RechartsPrimitive.DefaultLegendContentProps) {
  /** Series of the chart. */
  const config = React.useContext(ChartContext);
  return (
    <div className="flex items-center justify-center gap-4 pt-3 empty:hidden">
      {payload?.map((item) => (
        <div
          key={String(item.dataKey)}
          className="flex items-center gap-1.5 text-2xs font-medium text-muted-foreground"
        >
          <div className="size-2 shrink-0 rounded-[2px]" style={{ backgroundColor: item.color }} />
          {config[String(item.dataKey)]?.label}
        </div>
      ))}
    </div>
  );
}

export { ChartContainer, ChartLegend, ChartLegendContent, ChartTooltip, ChartTooltipContent };
