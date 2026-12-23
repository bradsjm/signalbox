import { useCallback, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import { type CallRecord, type Client, listCalls, type Server } from "@/api/gen/signalbox";
import { type FeedColumn, FeedTable } from "@/components/feed-table";
import { LoadError } from "@/components/load-error";
import { LoadMore } from "@/components/load-more";
import { isErrorOutcome, Outcome } from "@/components/outcome";
import { emptyText } from "@/components/search-field";
import { Skeleton } from "@/components/ui/skeleton";
import { agentLabel } from "@/lib/agent";
import { formatClock, formatLatency } from "@/lib/format";
import { namesById, serverNames as serverNamesOf } from "@/lib/server-names";
import { useMediaQuery } from "@/lib/use-media-query";
import { useLive } from "@/live/live-store";
import { CallDetailsSheet } from "./call-details-sheet";
import { FeedBar } from "./feed-bar";
import { useLiveFeed } from "./use-live-feed";

/** Media query of a screen too narrow for the Client and Server columns, which hide below a 41rem table. */
const COMPACT_QUERY = "(max-width: 43.99rem)";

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
  /** Lower bound shared with the tool filter. */
  from: string;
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
  /**
   * Toolbar element that takes the feed controls. A filter change remounts the feed, so the
   * toolbar with the focused filter stays outside it. Null until the toolbar renders.
   */
  controls: HTMLElement | null;
};

/** Returns the ID of a call. */
const callId = (call: CallRecord): string => call.id;

/** Returns the start time of a call. */
const callTime = (call: CallRecord): string => call.startedAt;

/** Returns an exposed name without its server prefix, or the whole name when the slug does not start it. */
function withoutPrefix(name: string, slug: string): string {
  /** Text after the slug, which starts with the separator that was set when the call ran. */
  const rest = slug !== "" && name.startsWith(slug) ? name.slice(slug.length) : "";
  return /^(__|-)(.+)$/.exec(rest)?.[2] ?? name;
}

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
  controls,
}: CallsFeedProps) {
  /** Fixed start for both paging and matching live calls. */
  const { from } = filters;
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
  /** Calls that the stream delivered, newest first. */
  const liveCalls = useLive((state) => state.recentCalls);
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
    queryKey: ["feed-calls", params],
    fetchPage: (cursor, signal) => listCalls({ ...params, cursor }, { signal }),
    live: liveCalls,
    matches,
    getId: callId,
    getTime: callTime,
  });
  /** Call whose details the sheet shows. */
  const [selected, setSelected] = useState<CallRecord>();
  /** Position of the selected call in the feed, or -1 when it is not in the feed. */
  const selectedIndex = selected ? feed.rows.findIndex((call) => call.id === selected.id) : -1;
  /** True on a phone, where one cell holds the tool, the client, and the server. */
  const compact = useMediaQuery(COMPACT_QUERY);
  /** Name of each client by ID. */
  const clientNames = useMemo(() => namesById(clients), [clients]);
  /** Display name of each server by ID, with the built-in Signalbox tools. */
  const serverNames = useMemo(() => serverNamesOf(servers), [servers]);
  /** REST status and controls shared by the feed and Load more. */
  const { query } = feed;
  if (!query.data) {
    return query.isError ? <LoadError queries={[query]} /> : <Skeleton className="h-64" />;
  }
  /** Start time of a call as the button that opens its details; the day heading holds the date. */
  const timeColumn: FeedColumn<CallRecord> = {
    id: "time",
    header: "Time",
    cell: (call) => (
      <button
        type="button"
        className="text-ink-2 tabular-nums hover:underline"
        onClick={() => setSelected(call)}
      >
        <time dateTime={call.startedAt}>{formatClock(call.startedAt)}</time>
      </button>
    ),
  };
  /** Outcome of a call. */
  const outcomeColumn: FeedColumn<CallRecord> = {
    id: "outcome",
    header: "Outcome",
    cell: (call) => <Outcome outcome={call.outcome} />,
  };
  return (
    <div className="grid grid-cols-1 gap-3">
      {controls
        ? createPortal(
            <FeedBar
              stream={feed.stream}
              onStream={feed.setStream}
              pending={feed.pending}
              noun="calls"
              onFlush={feed.flush}
            />,
            controls,
          )
        : null}
      <FeedTable
        caption="Tool calls"
        rows={feed.rows}
        getId={callId}
        getTime={callTime}
        twoLine={compact}
        freshIds={feed.freshIds}
        scrollerRef={feed.scroller}
        onScrollTop={feed.onScrollTop}
        onRowClick={setSelected}
        selectedId={selected?.id}
        empty={emptyText(onClearFilters, "No calls match the filters.", "No calls in this range.")}
        columns={
          compact
            ? [
                timeColumn,
                {
                  id: "call",
                  header: "Call",
                  // The cell takes the free width and cuts its lines, so Outcome stays in view.
                  className: "w-full max-w-0",
                  cell: (call) => {
                    /** Slug of the server, whose prefix the second line makes redundant. */
                    const slug =
                      servers.find((server) => server.id === call.serverId)?.slug ?? call.serverId;
                    return (
                      <>
                        <div className="truncate font-mono text-xs">
                          {withoutPrefix(call.name, slug)}
                        </div>
                        <div className="truncate text-xs text-muted-foreground">
                          {clientNames.get(call.clientId) ?? call.clientId} to{" "}
                          {serverNames.get(call.serverId) ?? (call.serverId || "unknown server")}
                        </div>
                      </>
                    );
                  },
                },
                outcomeColumn,
              ]
            : [
                timeColumn,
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
                  cell: (call) => <span className="font-mono text-xs">{call.name}</span>,
                },
                {
                  id: "duration",
                  header: "Duration",
                  align: "end",
                  hideBelow: "md",
                  cell: (call) => (
                    <span className="tabular-nums">{formatLatency(call.durationMs)}</span>
                  ),
                },
                outcomeColumn,
              ]
        }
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
