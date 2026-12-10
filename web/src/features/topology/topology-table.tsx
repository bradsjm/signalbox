import { useMemo } from "react";
import { type DataColumn, DataTable } from "@/components/data-table";
import { RelativeTime } from "@/components/relative-time";
import { emptyText } from "@/components/search-field";
import { formatLatency } from "@/lib/format";
import {
  buildTopology,
  type RouteEdgeData,
  type TopologyInput,
  type TopologySelection,
} from "./topology-model";

/** Returns the grid columns; each sorts by its value, and the client cell is the keyboard way to open the details. */
function columnsOf(onSelect: (selection: TopologySelection) => void): DataColumn<RouteEdgeData>[] {
  return [
    {
      id: "client",
      header: "Client",
      accessorFn: (row) => row.clientName,
      sortFn: "text",
      cell: ({ row }) => (
        <button
          type="button"
          className="font-medium hover:underline"
          onClick={() =>
            onSelect({
              kind: "edge",
              clientId: row.original.clientId,
              serverId: row.original.serverId,
            })
          }
        >
          {row.original.clientName}
        </button>
      ),
    },
    { id: "server", header: "Server", accessorFn: (row) => row.serverName, sortFn: "text" },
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
      cell: ({ row }) =>
        row.original.calls === 0 ? (
          <span className="text-muted-foreground">-</span>
        ) : (
          formatLatency(row.original.p95Ms)
        ),
    },
    {
      id: "lastTool",
      header: "Last tool",
      accessorFn: (row) => row.lastTool,
      sortFn: "text",
      cell: ({ row }) =>
        row.original.lastTool ? (
          <span className="font-mono">{row.original.lastTool}</span>
        ) : (
          <span className="text-muted-foreground">-</span>
        ),
    },
    {
      id: "lastCall",
      header: "Last call",
      accessorFn: (row) => row.lastCallAt,
      sortFn: "text",
      cell: ({ row }) => <RelativeTime iso={row.original.lastCallAt || undefined} never="-" />,
    },
    { id: "inFlight", header: "In flight", accessorFn: (row) => row.inFlight, sortFn: "basic" },
  ];
}

/** Props of `TopologyTable`. */
export type TopologyTableProps = TopologyInput & {
  /** Called when the user activates a row. */
  onSelect: (selection: TopologySelection) => void;
  /** Removes the filters; undefined while no filter is set. */
  onClearFilters: (() => void) | undefined;
};

/** Table view of the topology edges: the same edges as the graph, one row each. */
export function TopologyTable({
  onSelect,
  onClearFilters,
  clients,
  servers,
  profiles,
  live,
  window,
  clientId,
  serverId,
  activeOnly,
}: TopologyTableProps) {
  /** Rows of the client-to-server edges. The table caches cell values per row object, so every live change copies the edge data into new row objects. */
  const rows = useMemo<RouteEdgeData[]>(
    () =>
      buildTopology({
        clients,
        servers,
        profiles,
        live,
        window,
        clientId,
        serverId,
        activeOnly,
      }).edges.flatMap((edge) => (edge.data?.clientId ? [{ ...edge.data }] : [])),
    [clients, servers, profiles, live, window, clientId, serverId, activeOnly],
  );
  /** Grid columns. */
  const columns = useMemo(() => columnsOf(onSelect), [onSelect]);
  return (
    <DataTable
      caption="Topology edges"
      columns={columns}
      data={rows}
      getRowId={(row) => `${row.clientId}|${row.serverId}`}
      onRowClick={(row) =>
        onSelect({ kind: "edge", clientId: row.clientId, serverId: row.serverId })
      }
      empty={emptyText(onClearFilters, "No routes match the filters.", "No routes.")}
    />
  );
}
