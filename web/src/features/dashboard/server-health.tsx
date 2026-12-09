import { Link } from "@tanstack/react-router";
import { ChevronRight, TriangleAlert } from "lucide-react";
import { useMemo } from "react";
import {
  type CallSummaryItem,
  type GetCallSummaryWindow,
  type Server,
  useGetCallStats,
  useGetCallSummary,
} from "@/api/gen/signalbox";
import { Sparkline } from "@/components/sparkline";
import { StatePill } from "@/components/state-pill";
import { ServerIcon } from "@/features/servers/server-icon";
import { kindLabel } from "@/features/wizard/server-form";
import { formatLatency } from "@/lib/format";
import { cn } from "@/lib/utils";

/** Props of `ServerFleetRow`. */
type ServerFleetRowProps = {
  /** Server that the row shows. */
  server: Server;
  /** Totals of the window for the server, or undefined when it had no calls. */
  totals: CallSummaryItem | undefined;
  /** True when the summary loaded; otherwise numeric columns render dashes. */
  hasTotals: boolean;
};

/** One inset row of the enabled server fleet with state pill, metrics, and micro-sparkline. */
function ServerFleetRow({ server, totals, hasTotals }: ServerFleetRowProps) {
  /** Hour of calls of the server in buckets. */
  const stats = useGetCallStats({ window: "1h", serverId: server.id });
  /** Counts per bucket. */
  const buckets = useMemo(
    () => (stats.data?.buckets ?? []).map((bucket) => bucket.calls),
    [stats.data],
  );
  /** True when the server is Failed, NeedsAuth, NeedsConfig, or Ready while unhealthy. */
  const problem =
    server.status.state === "Failed" ||
    server.status.state === "NeedsAuth" ||
    server.status.state === "NeedsConfig" ||
    (server.status.state === "Ready" && !server.status.healthy);
  /** Calls of the window. */
  const calls = totals?.calls ?? 0;
  /** Errors of the window. */
  const errors = totals?.errors ?? 0;

  return (
    <li className="sb-inset-row">
      <div className="grid gap-2 px-4 py-3 transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_3%,transparent)]">
        <div className="flex flex-wrap items-center gap-3">
          <span
            aria-hidden="true"
            className={cn(
              "inline-flex size-8 shrink-0 items-center justify-center rounded-sm border",
              problem
                ? "border-[color-mix(in_oklab,var(--warning)_30%,transparent)] bg-[color-mix(in_oklab,var(--warning)_13%,transparent)] text-warning"
                : "border-border bg-muted/60 text-foreground",
            )}
          >
            <ServerIcon name={server.icon} className="size-4" />
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <Link
                to="/servers/$serverId"
                params={{ serverId: server.id }}
                search={{ tab: "overview" }}
                className="truncate text-sm font-semibold text-foreground hover:text-link hover:underline"
              >
                {server.displayName}
              </Link>
              <span className="hidden text-xs text-muted-foreground sm:inline">
                {kindLabel(server.spec)}
              </span>
            </div>
            <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <StatePill state={server.status.state} healthy={server.status.healthy} />
              <span className="tabular-nums">
                {server.capabilities.tools === 1 ? "1 tool" : `${server.capabilities.tools} tools`}
              </span>
            </div>
          </div>

          <div className="flex items-center gap-4 text-xs tabular-nums">
            <div className="hidden w-20 sm:block">
              <Sparkline values={buckets} className="h-5" />
            </div>
            <div className="text-right">
              <div className="font-mono font-medium text-foreground">
                {hasTotals ? calls : "-"}{" "}
                <span className="font-sans font-normal text-muted-foreground">calls</span>
              </div>
              <div className="font-mono text-[0.6875rem] text-muted-foreground">
                {hasTotals && errors > 0 ? (
                  <span className="text-warning">{errors} err · </span>
                ) : null}
                {!hasTotals || calls === 0 ? "-" : formatLatency(totals?.p95Ms ?? 0)}
              </div>
            </div>
            <Link
              to="/servers/$serverId"
              params={{ serverId: server.id }}
              search={{ tab: "overview" }}
              aria-label={`Open ${server.displayName}`}
              className="inline-flex size-7 items-center justify-center rounded-xs text-muted-foreground hover:bg-muted hover:text-foreground"
            >
              <ChevronRight className="size-4" aria-hidden="true" />
            </Link>
          </div>
        </div>

        {problem && server.status.reason ? (
          <div className="flex items-start gap-1.5 rounded-sm bg-[color-mix(in_oklab,var(--warning)_11%,transparent)] px-2.5 py-1.5 text-xs text-warning">
            <TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
            <span>{server.status.reason}</span>
          </div>
        ) : null}
      </div>
    </li>
  );
}

/** Props of `ServerHealth`. */
type ServerHealthProps = {
  /** Servers of the gateway. */
  servers: Server[];
  /** Window of the totals. */
  window: GetCallSummaryWindow;
};

/** Inset grouped list of enabled servers ordered with problem servers surfaced first. */
export function ServerHealth({ servers, window }: ServerHealthProps) {
  /** Call totals per server for the window. */
  const summary = useGetCallSummary({ window, groupBy: "server" });
  /** Totals by server ID. */
  const totals = useMemo(
    () => new Map((summary.data?.items ?? []).map((item) => [item.serverId, item])),
    [summary.data],
  );
  /** Enabled servers sorted with degraded/failed servers first. */
  const enabled = useMemo(() => {
    /** Returns 0 for degraded servers so they sort above healthy ones. */
    const rank = (server: Server) =>
      server.status.state === "Ready" && server.status.healthy ? 1 : 0;
    return servers.filter((server) => server.enabled).toSorted((a, b) => rank(a) - rank(b));
  }, [servers]);

  return (
    <section aria-labelledby="server-health" className="sb-inset-group flex flex-col">
      <div className="flex items-center justify-between gap-2 border-b border-border px-4 py-3">
        <h2 id="server-health" className="text-sm font-semibold tracking-[-0.01em] text-foreground">
          Server fleet
        </h2>
        <Link to="/servers" className="text-xs font-medium text-link hover:underline">
          Manage all
        </Link>
      </div>
      {enabled.length === 0 ? (
        <p className="px-4 py-6 text-sm text-muted-foreground">No enabled servers.</p>
      ) : (
        <ul className="m-0 list-none p-0">
          {enabled.map((server) => (
            <ServerFleetRow
              key={server.id}
              server={server}
              totals={totals.get(server.id)}
              hasTotals={summary.data !== undefined}
            />
          ))}
        </ul>
      )}
    </section>
  );
}
