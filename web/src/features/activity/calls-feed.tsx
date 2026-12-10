import { useInfiniteQuery } from "@tanstack/react-query";
import { useCallback, useMemo, useState } from "react";
import { type CallRecord, type Client, listCalls, type Server } from "@/api/gen/signalbox";
import { FeedTable } from "@/components/feed-table";
import { LoadError } from "@/components/load-error";
import { LoadMore } from "@/components/load-more";
import { isErrorOutcome, Outcome } from "@/components/outcome";
import { emptyText } from "@/components/search-field";
import { Skeleton } from "@/components/ui/skeleton";
import { agentLabel } from "@/lib/agent";
import { formatClock, formatDateTime, formatLatency } from "@/lib/format";
import { serverNames as serverNamesOf } from "@/lib/server-names";
import { useLive } from "@/live/live-store";
import { CallDetailsSheet } from "./call-details-sheet";
import { FeedBar } from "./feed-bar";
import { type ActivityRange, useRangeStart } from "./range";
import { useLiveFeed } from "./use-live-feed";

/** Filters of the call feed. */
export type CallFilters = {
  /** Client ID to keep, or undefined for all clients. */
  clientId: string | undefined;
  /** Server ID to keep, or undefined for all servers. */
  serverId: string | undefined;
  /** Outcome to keep, `error` for every error outcome, or undefined for all outcomes. */
  outcome: string | undefined;
  /** Exposed tool name to keep, or undefined for all tools. */
  tool: string | undefined;
  /** Time range of the feed. */
  range: ActivityRange;
};

/** Props of `CallsFeed`. */
type CallsFeedProps = {
  /** Filters of the feed. */
  filters: CallFilters;
  /** All clients, to show the name of each call's client. */
  clients: Client[];
  /** All servers, to show the name of each call's server. */
  servers: Server[];
  /** Filters the feed to the server and tool of a call. */
  onFilterTool: (call: CallRecord) => void;
  /** Removes the filters; undefined while no filter is set. */
  onClearFilters: (() => void) | undefined;
};

/** Returns the ID of a call. */
const callId = (call: CallRecord): string => call.id;

/** Returns the start time of a call. */
const callTime = (call: CallRecord): string => call.startedAt;

/**
 * Tool calls tab: the call log with filters, 50 calls per page, and live calls on top. A call
 * that the stream delivers joins the list while the table is at the top; otherwise a button
 * counts the new calls. The query key does not start with `/calls`, so a stream refresh does
 * not reload the pages and move the rows.
 */
export function CallsFeed({
  filters,
  clients,
  servers,
  onFilterTool,
  onClearFilters,
}: CallsFeedProps) {
  /** Start of the time range; it changes only when the range changes. */
  const from = useRangeStart(filters.range);
  /** Query parameters without the cursor. */
  const params = useMemo(
    () => ({
      clientId: filters.clientId,
      serverId: filters.serverId,
      outcome: filters.outcome,
      name: filters.tool,
      from,
      limit: 50,
    }),
    [filters.clientId, filters.serverId, filters.outcome, filters.tool, from],
  );
  /** Pages of calls from the API. */
  const query = useInfiniteQuery({
    queryKey: ["feed-calls", params],
    queryFn: ({ pageParam, signal }) =>
      listCalls({ ...params, cursor: pageParam || undefined }, { signal }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
  /** Calls that the stream delivered, newest first. */
  const liveCalls = useLive((state) => state.recentCalls);
  /** Calls of all loaded pages. */
  const loaded = useMemo(
    () => query.data?.pages.flatMap((page) => page.items ?? []) ?? [],
    [query.data],
  );
  /** True for a live call that passes the filters and the time range. */
  const matches = useCallback(
    (call: CallRecord) =>
      (filters.clientId === undefined || call.clientId === filters.clientId) &&
      (filters.serverId === undefined || call.serverId === filters.serverId) &&
      (filters.outcome === undefined ||
        (filters.outcome === "error"
          ? isErrorOutcome(call.outcome)
          : call.outcome === filters.outcome)) &&
      (filters.tool === undefined || call.name === filters.tool) &&
      Date.parse(call.startedAt) >= Date.parse(from),
    [filters.clientId, filters.serverId, filters.outcome, filters.tool, from],
  );
  /** Merged list and the stream state. */
  const feed = useLiveFeed({
    loaded,
    live: liveCalls,
    matches,
    getId: callId,
    getTime: callTime,
  });
  /** Call whose details the sheet shows. */
  const [selected, setSelected] = useState<CallRecord>();
  /** Position of the selected call in the feed, or -1 when it is not in the feed. */
  const selectedIndex = selected ? feed.rows.findIndex((call) => call.id === selected.id) : -1;
  /** Formats the start of a call: the clock time up to a day back, else the date and time. */
  const startText = (iso: string) =>
    filters.range === "1h" || filters.range === "24h" ? formatClock(iso) : formatDateTime(iso);
  /** Name of each client by ID. */
  const clientNames = useMemo(
    () => new Map(clients.map((client) => [client.id, client.name])),
    [clients],
  );
  /** Display name of each server by ID, with the built-in Signalbox tools. */
  const serverNames = useMemo(() => serverNamesOf(servers), [servers]);
  if (!query.data) {
    return query.isError ? <LoadError queries={[query]} /> : <Skeleton className="h-64" />;
  }
  return (
    <div className="grid grid-cols-1 gap-3">
      <FeedBar
        id="calls-stream"
        stream={feed.stream}
        onStream={feed.setStream}
        pending={feed.pending}
        noun="calls"
        onFlush={feed.flush}
      />
      <FeedTable
        caption="Tool calls"
        rows={feed.rows}
        getId={callId}
        freshIds={feed.freshIds}
        scrollerRef={feed.scroller}
        onScrollTop={feed.onScrollTop}
        onRowClick={setSelected}
        selectedId={selected?.id}
        empty={emptyText(onClearFilters, "No calls match the filters.", "No calls in this range.")}
        columns={[
          {
            id: "time",
            header: "Time",
            cell: (call) => (
              <button
                type="button"
                className="text-ink-2 tabular-nums hover:underline"
                onClick={() => setSelected(call)}
              >
                <time dateTime={call.startedAt}>{startText(call.startedAt)}</time>
              </button>
            ),
          },
          {
            id: "client",
            header: "Client",
            hideBelow: "md",
            cell: (call) => clientNames.get(call.clientId) ?? call.clientId,
          },
          {
            id: "agent",
            header: "Agent",
            hideBelow: "xl",
            cell: (call) => agentLabel(call.agentName, call.agentVersion),
          },
          {
            id: "server",
            header: "Server",
            hideBelow: "md",
            cell: (call) => serverNames.get(call.serverId) ?? call.serverId,
          },
          {
            id: "name",
            header: "Name",
            // A phone shows Time, Name, and Outcome; a long name is cut to keep Outcome in view.
            className: "max-w-32 truncate md:max-w-none",
            cell: (call) => <span className="font-mono text-xs">{call.name}</span>,
          },
          {
            id: "duration",
            header: "Duration",
            align: "end",
            hideBelow: "md",
            cell: (call) => <span className="tabular-nums">{formatLatency(call.durationMs)}</span>,
          },
          { id: "outcome", header: "Outcome", cell: (call) => <Outcome outcome={call.outcome} /> },
        ]}
      />
      <LoadMore query={query} />
      <CallDetailsSheet
        call={selected}
        clientName={selected ? (clientNames.get(selected.clientId) ?? selected.clientId) : ""}
        serverName={selected ? (serverNames.get(selected.serverId) ?? selected.serverId) : ""}
        onPrevious={selectedIndex > 0 ? () => setSelected(feed.rows[selectedIndex - 1]) : undefined}
        onNext={
          selectedIndex >= 0 && selectedIndex < feed.rows.length - 1
            ? () => setSelected(feed.rows[selectedIndex + 1])
            : undefined
        }
        onFilterTool={(call) => {
          setSelected(undefined);
          onFilterTool(call);
        }}
        onClose={() => setSelected(undefined)}
      />
    </div>
  );
}
