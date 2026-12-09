import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import {
  type Client,
  type GetCallSummaryWindow,
  type Server,
  useGetCallStats,
  useGetCallSummary,
} from "@/api/gen/signalbox";
import { ErrorRate } from "@/components/error-rate";
import { Sparkline } from "@/components/sparkline";
import { Skeleton } from "@/components/ui/skeleton";
import { formatLatency } from "@/lib/format";
import { needsAttention } from "@/lib/state-display";
import { useLive } from "@/live/live-store";

/** Classes of one cell of the strip: a link on the card colour; the grid gap draws the hairlines. */
const CELL =
  "grid content-start gap-1 bg-card px-4 py-3.5 outline-none transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_3%,var(--card))] focus-visible:ring-3 focus-visible:ring-ring/45 focus-visible:ring-inset";

/** Classes of the large figure of a cell. */
const FIGURE = "text-2xl font-semibold tracking-[-0.025em]";

/** Props of `KpiCards`. */
type KpiCardsProps = {
  /** Servers of the gateway. */
  servers: Server[];
  /** Clients that the UI shows. */
  clients: Client[];
  /** Window of the error rate and p95 figures, and of the Activity range that the links open. */
  window: GetCallSummaryWindow;
};

/**
 * Gateway health strip with four signals divided by hairlines: server readiness, client presence,
 * live throughput with the hour sparkline, and the error rate with p95 of the window.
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
  /** Count of enabled servers that are Ready and healthy. */
  const ready = enabled.filter(
    (server) => server.status.state === "Ready" && server.status.healthy,
  ).length;
  /** Count of servers that need the admin. */
  const attention = servers.filter(needsAttention).length;
  /** Enabled tools of the enabled Ready servers: the tools that clients can call now. */
  const tools = enabled
    .filter((server) => server.status.state === "Ready")
    .reduce((sum, server) => sum + server.capabilities.enabledTools, 0);
  /** Client counts by live presence; a client without live facts counts as offline. */
  const presence = { active: 0, idle: 0, offline: 0 };
  for (const client of clients) {
    /** Live presence of the client. */
    const state = liveClients[client.id]?.presence;
    if (state === "active") {
      presence.active += 1;
    } else if (state === "idle") {
      presence.idle += 1;
    } else {
      presence.offline += 1;
    }
  }
  /** Idle and offline counts for the client cell; zero counts are left out. */
  const presenceText = [
    presence.idle > 0 ? `${presence.idle} idle` : "",
    presence.offline > 0 ? `${presence.offline} offline` : "",
  ]
    .filter(Boolean)
    .join(", ");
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
      <div className="grid grid-cols-1 gap-px bg-border sm:grid-cols-2 lg:grid-cols-4">
        <Link to="/servers" className={CELL}>
          <span className="text-xs font-medium text-muted-foreground">Servers ready</span>
          <div className="flex items-baseline gap-1.5 tabular-nums">
            <span className={`${FIGURE} text-foreground`}>{ready}</span>
            <span className="text-xs text-muted-foreground">/ {enabled.length} enabled</span>
          </div>
          <span
            className={
              attention > 0 ? "text-xs text-warning" : "text-xs text-muted-foreground tabular-nums"
            }
          >
            {attention > 0
              ? `${attention} ${attention === 1 ? "server needs" : "servers need"} attention`
              : `${tools} exposed ${tools === 1 ? "tool" : "tools"}`}
          </span>
        </Link>

        <Link to="/clients" className={CELL}>
          <span className="text-xs font-medium text-muted-foreground">Active clients</span>
          <div className="flex items-baseline gap-1.5 tabular-nums">
            <span className={`${FIGURE} text-foreground`}>{presence.active}</span>
            <span className="text-xs text-muted-foreground">/ {clients.length} configured</span>
          </div>
          {presenceText ? (
            <span className="text-xs text-muted-foreground tabular-nums">{presenceText}</span>
          ) : null}
        </Link>

        <Link to="/activity" search={{ tab: "calls", range: window, type: "all" }} className={CELL}>
          <span className="text-xs font-medium text-muted-foreground">Throughput</span>
          <div className="flex items-baseline gap-1.5 tabular-nums">
            <span className={`${FIGURE} text-foreground`}>{callsPerMinute}</span>
            <span className="text-xs text-muted-foreground">calls/min</span>
          </div>
          <Sparkline values={buckets} className="h-5.5" />
        </Link>

        <Link to="/activity" search={{ tab: "calls", range: window, type: "all" }} className={CELL}>
          <span className="text-xs font-medium text-muted-foreground">Errors and p95</span>
          {summary.data ? (
            <>
              <div className="flex items-baseline gap-2 tabular-nums">
                <ErrorRate calls={calls} errors={errors} className={FIGURE} />
                <span className="font-mono text-xs text-muted-foreground">
                  {calls === 0 ? "-" : formatLatency(totals?.p95Ms ?? 0)}
                </span>
              </div>
              <span className="text-xs text-muted-foreground tabular-nums">
                {calls} {calls === 1 ? "call" : "calls"} in {window}
              </span>
            </>
          ) : summary.isError ? (
            <span className={`${FIGURE} text-muted-foreground`}>-</span>
          ) : (
            <Skeleton className="h-7 w-24" />
          )}
        </Link>
      </div>
    </section>
  );
}
