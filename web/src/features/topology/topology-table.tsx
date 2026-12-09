import { useMemo } from "react";
import { type DataColumn, DataTable } from "@/components/data-table";
import { RelativeTime } from "@/components/relative-time";
import { formatLatency } from "@/lib/format";
import { buildTopology, type TopologyInput, type TopologySelection } from "./topology-model";

/** One grid row: the facts of a client-to-server edge. */
type EdgeRow = {
  /** Client ID. */
  clientId: string;
  /** Client name. */
  clientName: string;
  /** Server ID. */
  serverId: string;
  /** Server display name. */
  serverName: string;
  /** Finished calls in the window. */
  calls: number;
  /** Finished calls with an error in the window. */
  errors: number;
  /** 95th percentile duration in milliseconds. */
  p95Ms: number;
  /** Tool of the latest call, empty when none. */
  lastTool: string;
  /** RFC 3339 time of the latest call, empty when none. */
  lastCallAt: string;
  /** Calls in flight. */
  inFlight: number;
};

/** Returns the grid columns; each sorts by its value, and the client cell is the keyboard way to open the details. */
function columnsOf(onSelect: (selection: TopologySelection) => void): DataColumn<EdgeRow>[] {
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
};

/** Table view of the topology edges: the same edges as the graph, one row each. */
export function TopologyTable({
  onSelect,
  clients,
  servers,
  profiles,
  live,
  window,
  clientId,
  serverId,
  activeOnly,
}: TopologyTableProps) {
  /** Rows of the client-to-server edges. The table caches cell values per row object, so every live change builds new row objects. */
  const rows = useMemo<EdgeRow[]>(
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
      }).edges.flatMap((edge) =>
        edge.data?.clientId
          ? [
              {
                clientId: edge.data.clientId,
                clientName: edge.data.clientName,
                serverId: edge.data.serverId,
                serverName: edge.data.serverName,
                calls: edge.data.calls,
                errors: edge.data.errors,
                p95Ms: edge.data.p95Ms,
                lastTool: edge.data.lastTool,
                lastCallAt: edge.data.lastCallAt,
                inFlight: edge.data.inFlight,
              },
            ]
          : [],
      ),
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
      empty="No routes match the filters."
    />
  );
}
