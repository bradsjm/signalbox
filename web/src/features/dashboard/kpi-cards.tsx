import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import {
  type Client,
  type GetCallSummaryWindow,
  type Server,
  useGetCallStats,
  useGetCallSummary,
} from "@/api/gen/signalbox";
import { Sparkline } from "@/components/sparkline";
import { Skeleton } from "@/components/ui/skeleton";
import { formatErrorRate, formatLatency } from "@/lib/format";
import { useLive } from "@/live/live-store";

/** Props of `KpiCards`. */
type KpiCardsProps = {
  /** Servers of the gateway. */
  servers: Server[];
  /** Clients that the UI shows. */
  clients: Client[];
  /** Window of the error rate and p95 figures. */
  window: GetCallSummaryWindow;
};

/**
 * Unified gateway health strip divided by hairline borders into four operational signals:
 * server readiness, active clients and tools, live throughput with sparkline, and errors with p95.
 */
export function KpiCards({ servers, clients, window }: KpiCardsProps) {
  /** Live presence of each client. */
  const liveClients = useLive((state) => state.clients);
  /** Live edges, for the calls of the last minute. */
  const edges = useLive((state) => state.edges);
  /** Hour of calls in buckets, for the sparkline. */
  const stats = useGetCallStats({ window: "1h" });
  /** Totals of the selected time window. */
  const summary = useGetCallSummary({ window, groupBy: "none" });
  /** Servers that are enabled. */
  const enabled = servers.filter((server) => server.enabled);
  /** Servers that are Ready and healthy. */
  const ready = enabled.filter(
    (server) => server.status.state === "Ready" && server.status.healthy,
  );
  /** Count of enabled servers that are not Ready and healthy. */
  const degraded = enabled.length - ready.length;
  /** Tools of the Ready servers. */
  const tools = servers
    .filter((server) => server.status.state === "Ready")
    .reduce((sum, server) => sum + server.capabilities.tools, 0);
  /** Clients with active presence. */
  const active = clients.filter((client) => liveClients[client.id]?.presence === "active").length;
  /** Calls of the last 60 seconds over all edges. */
  const callsPerMinute = useMemo(
    () => Object.values(edges).reduce((sum, edge) => sum + edge.calls60s, 0),
    [edges],
  );
  /** Counts per bucket of the last hour. */
  const buckets = useMemo(
    () => (stats.data?.buckets ?? []).map((bucket) => bucket.calls),
    [stats.data],
  );
  /** Totals row of the window; absent when there were no calls. */
  const totals = summary.data?.items?.[0];
  /** Calls of the window. */
  const calls = totals?.calls ?? 0;
  /** Errors of the window. */
  const errors = totals?.errors ?? 0;

  return (
    <section aria-label="Gateway health" className="sb-surface overflow-hidden">
      <div className="grid grid-cols-1 divide-y divide-border sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4 lg:divide-x">
        <Link
          to="/servers"
          className="grid gap-1 px-4 py-3.5 transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_3%,transparent)] focus-visible:ring-3 focus-visible:ring-ring/45 focus-visible:ring-inset outline-none sm:border-r sm:border-b sm:border-border lg:border-r-0 lg:border-b-0"
        >
          <span className="text-xs font-medium text-muted-foreground">Servers ready</span>
          <div className="flex items-baseline gap-1.5 tabular-nums">
            <span className="text-2xl font-semibold tracking-[-0.025em] text-foreground">
              {ready.length}
            </span>
            <span className="text-xs text-muted-foreground">/ {enabled.length} enabled</span>
          </div>
          <span className={degraded > 0 ? "text-xs text-warning" : "text-xs text-muted-foreground"}>
            {degraded > 0
              ? `${degraded} ${degraded === 1 ? "server needs" : "servers need"} attention`
              : `${tools} exposed ${tools === 1 ? "tool" : "tools"}`}
          </span>
        </Link>

        <Link
          to="/clients"
          className="grid gap-1 px-4 py-3.5 transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_3%,transparent)] focus-visible:ring-3 focus-visible:ring-ring/45 focus-visible:ring-inset outline-none sm:border-b sm:border-border lg:border-b-0"
        >
          <span className="text-xs font-medium text-muted-foreground">Active clients</span>
          <div className="flex items-baseline gap-1.5 tabular-nums">
            <span className="text-2xl font-semibold tracking-[-0.025em] text-foreground">
              {active}
            </span>
            <span className="text-xs text-muted-foreground">/ {clients.length} configured</span>
          </div>
          <span className="text-xs text-muted-foreground tabular-nums">
            {tools} exposed {tools === 1 ? "tool" : "tools"}
          </span>
        </Link>

        <Link
          to="/activity"
          search={{ tab: "calls", range: "24h", type: "all" }}
          className="grid gap-1 px-4 py-3.5 transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_3%,transparent)] focus-visible:ring-3 focus-visible:ring-ring/45 focus-visible:ring-inset outline-none sm:border-r sm:border-border lg:border-r-0"
        >
          <span className="text-xs font-medium text-muted-foreground">Throughput</span>
          <div className="flex items-baseline gap-1.5 tabular-nums">
            <span className="text-2xl font-semibold tracking-[-0.025em] text-foreground">
              {callsPerMinute}
            </span>
            <span className="text-xs text-muted-foreground">calls/min</span>
          </div>
          <Sparkline values={buckets} className="h-5.5" />
        </Link>

        <Link
          to="/activity"
          search={{ tab: "calls", range: "24h", type: "all" }}
          className="grid gap-1 px-4 py-3.5 transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_3%,transparent)] focus-visible:ring-3 focus-visible:ring-ring/45 focus-visible:ring-inset outline-none"
        >
          <span className="text-xs font-medium text-muted-foreground">Errors and p95</span>
          {summary.data ? (
            <>
              <div className="flex items-baseline gap-2 tabular-nums">
                <span
                  className={
                    errors > 0
                      ? "text-2xl font-semibold tracking-[-0.025em] text-warning"
                      : "text-2xl font-semibold tracking-[-0.025em] text-foreground"
                  }
                >
                  {formatErrorRate(calls, errors)}
                </span>
                <span className="font-mono text-xs text-muted-foreground">
                  {calls === 0 ? "-" : formatLatency(totals?.p95Ms ?? 0)}
                </span>
              </div>
              <span className="text-xs text-muted-foreground tabular-nums">
                {calls} {calls === 1 ? "call" : "calls"} in {window}
              </span>
            </>
          ) : summary.isError ? (
            <span className="text-2xl font-semibold text-muted-foreground">-</span>
          ) : (
            <Skeleton className="h-7 w-24" />
          )}
        </Link>
      </div>
    </section>
  );
}
