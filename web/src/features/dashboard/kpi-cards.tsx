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
import { Card, CardContent } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { formatErrorRate, formatLatency } from "@/lib/format";
import { useLive } from "@/live/live-store";

/** Props of `KpiCards`. */
type KpiCardsProps = {
  /** Servers of the gateway. */
  servers: Server[];
  /** Clients that the UI shows. */
  clients: Client[];
  /** Window of the error rate and p95 cards. */
  window: GetCallSummaryWindow;
};

/** Props of `Kpi`. */
type KpiProps = {
  /** Card label. */
  label: string;
  /** Page that the card links to. */
  to: "/servers" | "/clients" | "/activity";
  /** Value text, or undefined while the value loads. */
  value: string | undefined;
  /** Optional drawing under the value. */
  chart?: React.ReactNode;
};

/** One KPI card: a link with a label, a large value, and an optional chart. */
function Kpi({ label, to, value, chart }: KpiProps) {
  return (
    <Link
      to={to}
      className="rounded-xl focus-visible:ring-3 focus-visible:ring-ring/50 outline-none"
    >
      <Card size="sm" className="h-full hover:bg-muted/50">
        <CardContent className="grid gap-1">
          <div className="text-xs text-muted-foreground">{label}</div>
          {value === undefined ? (
            <Skeleton className="h-7 w-20" />
          ) : (
            <div className="text-xl font-semibold tabular-nums">{value}</div>
          )}
          {chart}
        </CardContent>
      </Card>
    </Link>
  );
}

/** The six KPI cards of the Dashboard: servers, clients, tools, calls per minute, error rate, and p95. */
export function KpiCards({ servers, clients, window }: KpiCardsProps) {
  /** Live presence of each client. */
  const liveClients = useLive((state) => state.clients);
  /** Live edges, for the calls of the last minute. */
  const edges = useLive((state) => state.edges);
  /** Hour of calls in buckets, for the sparkline. */
  const stats = useGetCallStats({ window: "1h" });
  /** Totals of the window. */
  const summary = useGetCallSummary({ window, groupBy: "none" });
  /** Servers that are enabled. */
  const enabled = servers.filter((server) => server.enabled);
  /** Servers that are Ready and healthy. */
  const ready = enabled.filter(
    (server) => server.status.state === "Ready" && server.status.healthy,
  );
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
  /** Totals row of the window; the server returns no row when there were no calls. */
  const totals = summary.data?.items?.[0];
  /** Calls of the window. */
  const calls = totals?.calls ?? 0;
  /** Value text of a card whose summary query failed; the dash replaces the endless skeleton. */
  const failed = summary.isError ? "-" : undefined;
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
      <Kpi label="Servers" to="/servers" value={`${ready.length}/${enabled.length} ready`} />
      <Kpi label="Clients" to="/clients" value={`${active} active`} />
      <Kpi label="Tools" to="/servers" value={String(tools)} />
      <Kpi
        label="Calls/min"
        to="/activity"
        value={String(callsPerMinute)}
        chart={<Sparkline values={buckets} />}
      />
      <Kpi
        label="Error rate"
        to="/activity"
        value={summary.data ? formatErrorRate(calls, totals?.errors ?? 0) : failed}
      />
      <Kpi
        label="p95"
        to="/activity"
        value={summary.data ? (calls === 0 ? "-" : formatLatency(totals?.p95Ms ?? 0)) : failed}
      />
    </div>
  );
}
