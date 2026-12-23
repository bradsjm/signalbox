import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import {
  type Client,
  type GetCallSummaryWindow,
  type Server,
  useGetCallSummary,
} from "@/api/gen/signalbox";
import { ErrorRate } from "@/components/error-rate";
import { Skeleton } from "@/components/ui/skeleton";
import { formatLatency } from "@/lib/format";
import { serverNames } from "@/lib/server-names";
import { needsAttention } from "@/lib/state-display";
import { useLive } from "@/live/live-store";
import { kpiCauses } from "./kpi-causes";

/** Classes of one cell of the strip: a link on the card colour; the grid gap draws the hairlines. */
const CELL =
  "group/cell grid min-w-0 content-start gap-1 bg-card p-4 outline-none transition-colors hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring focus-visible:ring-inset";

/** Classes of the last line of a cell that names the cause, which the link of the cell opens. */
const CAUSE = "truncate text-xs text-link tabular-nums group-hover/cell:underline";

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
 * Gateway health strip with four signals divided by hairlines: server readiness, the error rate,
 * the p95, and client presence with the live call rate. Each cell names the cause of its number
 * and links to the view that explains it.
 */
export function KpiCards({ servers, clients, window }: KpiCardsProps) {
  /** Live presence of each client. */
  const liveClients = useLive((state) => state.clients);
  /** Live edges, for the calls of the last minute. */
  const edges = useLive((state) => state.edges);
  /** Totals of the selected time window. */
  const summary = useGetCallSummary({ window, groupBy: "none" });
  /** Totals per server of the window; the server fleet shares this request. */
  const perServer = useGetCallSummary({ window, groupBy: "server" });
  /** Display name of each server by ID, with the built-in Signalbox tools. */
  const names = useMemo(() => serverNames(servers), [servers]);
  /** Servers with the most errors and the highest p95. */
  const causes = useMemo(
    () =>
      kpiCauses(perServer.data?.items ?? [], names, new Set(servers.map((server) => server.id))),
    [perServer.data, names, servers],
  );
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
  /** Count of active clients. */
  const active = clients.filter((client) => liveClients[client.id]?.presence === "active").length;
  /** Calls of the last 60 seconds over all edges. */
  const callsPerMinute = Object.values(edges).reduce((sum, edge) => sum + edge.calls60s, 0);
  /** Totals row of the window; absent when there were no calls. */
  const totals = summary.data?.items?.[0];
  /** Calls of the window. */
  const calls = totals?.calls ?? 0;
  /** Errors of the window. */
  const errors = totals?.errors ?? 0;
  /** Muted line with the call count, for a figure without a cause. */
  const callCount = (
    <span className="text-xs text-muted-foreground tabular-nums">
      {calls} {calls === 1 ? "call" : "calls"}
    </span>
  );
  /** Value of a cell while the totals of the window load or after they failed. */
  const placeholder = summary.isError ? (
    <span className="sb-metric text-muted-foreground">-</span>
  ) : (
    <Skeleton className="h-7 w-24" />
  );
  /** Heading, value, and last line of the p95 cell. */
  const latency = (
    <>
      <span className="text-xs font-medium text-muted-foreground">p95 latency, {window}</span>
      {summary.data ? (
        <>
          <span className="sb-metric text-foreground">
            {calls === 0 ? "-" : formatLatency(totals?.p95Ms ?? 0)}
          </span>
          {causes.slowest ? (
            <span className={CAUSE}>
              Slowest: {names.get(causes.slowest.serverId)}, {formatLatency(causes.slowest.p95Ms)}
            </span>
          ) : (
            callCount
          )}
        </>
      ) : (
        placeholder
      )}
    </>
  );

  return (
    <section aria-label="Gateway health" className="sb-surface overflow-hidden">
      <div className="grid grid-cols-1 gap-px bg-border sm:grid-cols-2 lg:grid-cols-4">
        <Link
          to="/servers"
          search={attention > 0 ? { state: "attention" } : {}}
          className={CELL}
          data-testid="kpi-servers"
        >
          <span className="text-xs font-medium text-muted-foreground">Servers ready</span>
          <div className="flex items-baseline gap-1.5 tabular-nums">
            <span className="sb-metric text-foreground">{ready}</span>
            <span className="text-xs text-muted-foreground">of {enabled.length}</span>
          </div>
          {attention > 0 ? (
            <span className="text-xs text-warning tabular-nums group-hover/cell:underline">
              {attention} {attention === 1 ? "needs" : "need"} attention
            </span>
          ) : (
            <span className="text-xs text-muted-foreground tabular-nums">
              {tools} exposed {tools === 1 ? "tool" : "tools"}
            </span>
          )}
        </Link>

        <Link
          to="/activity"
          search={{
            tab: "calls",
            range: window,
            type: "all",
            ...(errors > 0 ? { outcome: "error" } : {}),
          }}
          className={CELL}
          data-testid="kpi-errors"
        >
          <span className="text-xs font-medium text-muted-foreground">Error rate, {window}</span>
          {summary.data ? (
            <>
              <ErrorRate calls={calls} errors={errors} className="sb-metric" />
              {causes.mostErrors ? (
                <span className={CAUSE}>
                  {names.get(causes.mostErrors.serverId)}: {causes.mostErrors.errors} of {errors}{" "}
                  {errors === 1 ? "error" : "errors"}
                </span>
              ) : (
                callCount
              )}
            </>
          ) : (
            placeholder
          )}
        </Link>

        {causes.slowest ? (
          <Link
            to="/servers/$serverId"
            params={{ serverId: causes.slowest.serverId }}
            search={{ tab: "overview" }}
            className={CELL}
            data-testid="kpi-latency"
          >
            {latency}
          </Link>
        ) : (
          <Link
            to="/activity"
            search={{ tab: "calls", range: window, type: "all" }}
            className={CELL}
            data-testid="kpi-latency"
          >
            {latency}
          </Link>
        )}

        <Link to="/clients" className={CELL} data-testid="kpi-clients">
          <span className="text-xs font-medium text-muted-foreground">Active clients</span>
          <div className="flex items-baseline gap-1.5 tabular-nums">
            <span className="sb-metric text-foreground">{active}</span>
            <span className="text-xs text-muted-foreground">of {clients.length}</span>
          </div>
          <span className="text-xs text-muted-foreground tabular-nums">
            {callsPerMinute} {callsPerMinute === 1 ? "call" : "calls"}/min
          </span>
        </Link>
      </div>
    </section>
  );
}
