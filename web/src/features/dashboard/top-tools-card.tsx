import { useMemo } from "react";
import { type GetCallSummaryWindow, useGetCallSummary } from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";

/** Number of tools that the card lists. */
const TOP = 8;

/** Props of `TopToolsCard`. */
type TopToolsCardProps = {
  /** Window of the counts. */
  window: GetCallSummaryWindow;
};

/** Card with the most called tools of the window as bars with counts. */
export function TopToolsCard({ window }: TopToolsCardProps) {
  /** Call totals per tool. */
  const summary = useGetCallSummary({ window, groupBy: "name", kind: "tool" });
  /** The most called tools, most calls first. */
  const top = useMemo(
    () => [...(summary.data?.items ?? [])].sort((a, b) => b.calls - a.calls).slice(0, TOP),
    [summary.data],
  );
  /** Largest count, for the bar widths. */
  const max = Math.max(1, ...top.map((item) => item.calls));
  return (
    <Card size="sm">
      <CardHeader>
        <h2 className="font-medium">Top tools</h2>
      </CardHeader>
      <CardContent>
        {!summary.data ? (
          summary.isError ? (
            <LoadError queries={[summary]} />
          ) : (
            <Skeleton className="h-40" />
          )
        ) : top.length === 0 ? (
          <p className="text-muted-foreground">No tool calls in this window.</p>
        ) : (
          <ul className="grid gap-1.5">
            {top.map((item) => (
              <li key={`${item.serverId}|${item.name}`} className="grid gap-0.5">
                <div className="flex justify-between gap-2">
                  <span className="truncate font-mono text-xs">{item.name}</span>
                  <span className="tabular-nums">{item.calls}</span>
                </div>
                <div className="h-1.5 rounded-full bg-muted" aria-hidden="true">
                  <div
                    className="h-full rounded-full bg-primary"
                    style={{ width: `${(item.calls / max) * 100}%` }}
                  />
                </div>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
