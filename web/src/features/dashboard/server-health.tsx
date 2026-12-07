import { Link } from "@tanstack/react-router";
import { TriangleAlert } from "lucide-react";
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
import { Card, CardContent } from "@/components/ui/card";
import { ServerIcon } from "@/features/servers/server-icon";
import { kindLabel } from "@/features/wizard/server-form";
import { formatLatency } from "@/lib/format";

/** Props of `ServerHealthCard`. */
type ServerHealthCardProps = {
  /** Server that the card shows. */
  server: Server;
  /** Totals of the window for the server, or undefined when it had no calls. */
  totals: CallSummaryItem | undefined;
  /** True when the summary loaded; otherwise the card shows no counts. */
  hasTotals: boolean;
};

/** Card of one server: identity, state, tool count, window totals, an hour sparkline, and the reason of a problem. */
function ServerHealthCard({ server, totals, hasTotals }: ServerHealthCardProps) {
  /** Hour of calls of the server in buckets. */
  const stats = useGetCallStats({ window: "1h", serverId: server.id });
  /** Counts per bucket. */
  const buckets = useMemo(
    () => (stats.data?.buckets ?? []).map((bucket) => bucket.calls),
    [stats.data],
  );
  /** True when the server is Failed or Ready with a failing health check. */
  const problem =
    server.status.state === "Failed" || (server.status.state === "Ready" && !server.status.healthy);
  /** Calls of the window. */
  const calls = totals?.calls ?? 0;
  return (
    <Card size="sm">
      <CardContent className="grid gap-2">
        <div className="flex items-center gap-2">
          <ServerIcon name={server.icon} />
          <h3 className="truncate font-medium">
            <Link
              to="/servers/$serverId"
              params={{ serverId: server.id }}
              search={{ tab: "overview" }}
              className="hover:underline"
            >
              {server.displayName}
            </Link>
          </h3>
          <span className="ml-auto text-xs text-muted-foreground">{kindLabel(server.spec)}</span>
        </div>
        <div className="flex items-center justify-between gap-2">
          <StatePill state={server.status.state} healthy={server.status.healthy} />
          <span className="text-xs text-muted-foreground">
            {server.capabilities.tools === 1 ? "1 tool" : `${server.capabilities.tools} tools`}
          </span>
        </div>
        {problem ? (
          <div className="flex items-start gap-1.5 rounded-md bg-warning/10 px-2 py-1 text-xs text-warning">
            <TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
            <span>{server.status.reason || "No reason reported."}</span>
          </div>
        ) : null}
        <dl className="grid grid-cols-3 gap-2 text-xs">
          <div>
            <dt className="text-muted-foreground">Calls</dt>
            <dd className="tabular-nums">{hasTotals ? calls : "-"}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Errors</dt>
            <dd className="tabular-nums">{hasTotals ? (totals?.errors ?? 0) : "-"}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">p95</dt>
            <dd className="tabular-nums">
              {!hasTotals || calls === 0 ? "-" : formatLatency(totals?.p95Ms ?? 0)}
            </dd>
          </div>
        </dl>
        <Sparkline values={buckets} />
      </CardContent>
    </Card>
  );
}

/** Props of `ServerHealth`. */
type ServerHealthProps = {
  /** Servers of the gateway. */
  servers: Server[];
  /** Window of the totals. */
  window: GetCallSummaryWindow;
};

/** Section with one health card per enabled server. */
export function ServerHealth({ servers, window }: ServerHealthProps) {
  /** Call totals per server for the window. */
  const summary = useGetCallSummary({ window, groupBy: "server" });
  /** Totals by server ID. */
  const totals = useMemo(
    () => new Map((summary.data?.items ?? []).map((item) => [item.serverId, item])),
    [summary.data],
  );
  /** Enabled servers in the order of the list. */
  const enabled = servers.filter((server) => server.enabled);
  return (
    <section aria-labelledby="server-health" className="grid gap-3">
      <h2 id="server-health" className="text-lg font-medium">
        Server health
      </h2>
      {enabled.length === 0 ? (
        <p className="text-muted-foreground">No enabled servers.</p>
      ) : (
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          {enabled.map((server) => (
            <ServerHealthCard
              key={server.id}
              server={server}
              totals={totals.get(server.id)}
              hasTotals={summary.data !== undefined}
            />
          ))}
        </div>
      )}
    </section>
  );
}
