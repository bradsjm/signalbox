import { useMemo, useState } from "react";
import {
  type CallSummaryItem,
  useGetCallStats,
  useGetCallSummary,
  useListServers,
} from "@/api/gen/signalbox";
import { LazyCallsChart, type StatsWindow, WindowSelect } from "@/components/calls-chart-lazy";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
import { Skeleton } from "@/components/ui/skeleton";
import { formatLatency } from "@/lib/format";
import { serverNames } from "@/lib/server-names";
import type { ClientTabProps } from "./client-tabs";

/** Grid row of a usage table: one server or one tool of the client. */
type UsageRow = {
  /** Unique ID of the row. */
  id: string;
  /** Server name or tool name. */
  name: string;
  /** Calls in the window. */
  calls: number;
  /** Calls with an error outcome in the window. */
  errors: number;
  /** 95th percentile duration in milliseconds. */
  p95Ms: number;
};

/** Builds the columns of a usage table; the first column carries the given header. */
function usageColumns(nameHeader: string): DataColumn<UsageRow>[] {
  return [
    { id: "name", header: nameHeader, accessorFn: (row) => row.name, sortFn: "text" },
    {
      id: "calls",
      header: "Calls",
      accessorFn: (row) => row.calls,
      sortFn: "basic",
      meta: { align: "end" },
    },
    {
      id: "errors",
      header: "Errors",
      accessorFn: (row) => row.errors,
      sortFn: "basic",
      meta: { align: "end" },
    },
    {
      id: "p95",
      header: "p95",
      accessorFn: (row) => row.p95Ms,
      sortFn: "basic",
      meta: { align: "end" },
      cell: ({ row }) => (row.original.calls > 0 ? formatLatency(row.original.p95Ms) : "-"),
    },
  ];
}

/** Columns of the By server table. */
const SERVER_COLUMNS = usageColumns("Server");

/** Columns of the By tool table. */
const TOOL_COLUMNS = usageColumns("Tool");

/** Maps summary items to rows with new objects, so the table reads the new counts. */
function toRows(
  items: CallSummaryItem[] | null | undefined,
  nameOf: (item: CallSummaryItem) => string,
): UsageRow[] {
  return (items ?? []).map((item) => ({
    id: `${item.serverId}|${item.name}`,
    name: nameOf(item),
    calls: item.calls,
    errors: item.errors,
    p95Ms: item.p95Ms,
  }));
}

/** Usage tab: the call charts of the client and the tables of its calls per server and per tool. */
export function ClientUsageTab({ client }: ClientTabProps) {
  /** Window of the statistics. */
  const [window, setWindow] = useState<StatsWindow>("24h");
  /** Call statistics of the client in the window. */
  const stats = useGetCallStats({ window, clientId: client.id });
  /** Calls of the client per server. */
  const byServer = useGetCallSummary({ window, groupBy: "server", clientId: client.id });
  /** Calls of the client per tool. */
  const byTool = useGetCallSummary({ window, groupBy: "name", kind: "tool", clientId: client.id });
  /** Servers, to show the display name of each server. */
  const servers = useListServers();
  /** Rows of the By server table. */
  const serverRows = useMemo(() => {
    /** Display name of each server by ID, with the built-in Signalbox tools. */
    const names = serverNames(servers.data ?? []);
    return toRows(byServer.data?.items, (item) => names.get(item.serverId) ?? item.serverId);
  }, [byServer.data, servers.data]);
  /** Rows of the By tool table. */
  const toolRows = useMemo(() => toRows(byTool.data?.items, (item) => item.name), [byTool.data]);
  return (
    <section className="grid grid-cols-1 gap-6" aria-labelledby="client-usage-heading">
      <div className="flex items-center gap-3">
        <h2 id="client-usage-heading" className="sr-only">
          Usage
        </h2>
        <div className="ml-auto">
          <WindowSelect value={window} onChange={setWindow} />
        </div>
      </div>
      <LazyCallsChart query={stats} />
      <div className="grid grid-cols-1 gap-3">
        <h3 className="sb-heading">By server</h3>
        {byServer.data && servers.data ? (
          <DataTable
            caption="Calls by server"
            columns={SERVER_COLUMNS}
            data={serverRows}
            getRowId={(row) => row.id}
            empty="No calls in this period."
          />
        ) : byServer.isError || servers.isError ? (
          <LoadError queries={[byServer, servers]} />
        ) : (
          <Skeleton className="h-24" />
        )}
      </div>
      <div className="grid grid-cols-1 gap-3">
        <h3 className="sb-heading">By tool</h3>
        {byTool.data ? (
          <DataTable
            caption="Calls by tool"
            columns={TOOL_COLUMNS}
            data={toolRows}
            getRowId={(row) => row.id}
            empty="No calls in this period."
          />
        ) : byTool.isError ? (
          <LoadError queries={[byTool]} />
        ) : (
          <Skeleton className="h-24" />
        )}
      </div>
    </section>
  );
}
