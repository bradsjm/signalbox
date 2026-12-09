import { useMemo } from "react";
import { type GetCallSummaryWindow, useGetCallSummary } from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { Skeleton } from "@/components/ui/skeleton";

/** Number of tools that the card lists. */
const TOP = 8;

/** Props of `TopToolsCard`. */
type TopToolsCardProps = {
  /** Window of the counts. */
  window: GetCallSummaryWindow;
};

/** Ranked list of the most called tools of the window with subtle proportional bars. */
export function TopToolsCard({ window }: TopToolsCardProps) {
  /** Call totals per tool. */
  const summary = useGetCallSummary({ window, groupBy: "name", kind: "tool" });
  /** The most called tools, most calls first. */
  const top = useMemo(
    () => [...(summary.data?.items ?? [])].sort((a, b) => b.calls - a.calls).slice(0, TOP),
    [summary.data],
  );
  /** Largest count, for proportional bar widths. */
  const max = Math.max(1, ...top.map((item) => item.calls));
  return (
    <section
      aria-labelledby="top-tools-heading"
      className="sb-surface flex flex-col overflow-hidden"
    >
      <div className="flex items-center justify-between gap-2 border-b border-border px-4 py-3">
        <h2
          id="top-tools-heading"
          className="text-sm font-semibold tracking-[-0.01em] text-foreground"
        >
          Top tools
        </h2>
        <span className="font-mono text-xs text-muted-foreground">{window}</span>
      </div>
      <div className="p-4">
        {!summary.data ? (
          summary.isError ? (
            <LoadError queries={[summary]} />
          ) : (
            <Skeleton className="h-40" />
          )
        ) : top.length === 0 ? (
          <p className="text-sm text-muted-foreground">No tool calls in this window.</p>
        ) : (
          <ul className="grid gap-2.5">
            {top.map((item) => (
              <li key={`${item.serverId}|${item.name}`} className="grid gap-1">
                <div className="flex items-baseline justify-between gap-2">
                  <span className="truncate font-mono text-xs text-foreground">{item.name}</span>
                  <span className="font-mono text-xs font-medium text-muted-foreground tabular-nums">
                    {item.calls}
                  </span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden="true">
                  <div
                    className="h-full rounded-full bg-primary/85 transition-[width] duration-200"
                    style={{ width: `${(item.calls / max) * 100}%` }}
                  />
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}
