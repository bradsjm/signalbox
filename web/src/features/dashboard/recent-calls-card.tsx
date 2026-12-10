import { useMemo, useState } from "react";
import { type CallSummary, type Client, useListCalls } from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { Outcome } from "@/components/outcome";
import { Skeleton } from "@/components/ui/skeleton";
import { FeedBar } from "@/features/activity/feed-bar";
import { formatClock } from "@/lib/format";
import { useLive } from "@/live/live-store";

/** Number of calls that the panel lists. */
const ROWS = 8;

/** Props of `RecentCallsCard`. */
type RecentCallsCardProps = {
  /** Clients, to show the name of the client of each call. */
  clients: Client[];
};

/** Props of `CallRows`. */
type CallRowsProps = {
  /** Calls to list, newest first. */
  calls: CallSummary[];
  /** Name of each client by ID. */
  names: Map<string, string>;
};

/**
 * Inset list of recent tool calls. Rows arriving after the first render fade in with a subtle
 * highlight once.
 */
function CallRows({ calls, names }: CallRowsProps) {
  /** IDs of the calls present on initial mount. */
  const [initial] = useState(() => new Set(calls.map((call) => call.id)));
  if (calls.length === 0) {
    return <p className="px-4 py-6 text-sm text-muted-foreground">No calls yet.</p>;
  }
  return (
    <ul className="m-0 list-none p-0">
      {calls.map((call) => (
        <li
          key={call.id}
          className={`sb-inset-row grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3 px-4 py-2 text-xs transition-colors hover:bg-muted ${initial.has(call.id) ? "" : "row-new"}`}
        >
          <time dateTime={call.startedAt} className="text-xs text-ink-2 tabular-nums">
            {formatClock(call.startedAt)}
          </time>
          <div className="min-w-0">
            <div className="truncate font-mono text-xs font-medium text-foreground">
              {call.name}
            </div>
            <div className="truncate text-xs text-muted-foreground">
              {names.get(call.clientId) ?? call.clientId}
            </div>
          </div>
          <Outcome outcome={call.outcome} />
        </li>
      ))}
    </ul>
  );
}

/** Live recent tool calls stream inside an inset elevated surface. */
export function RecentCallsCard({ clients }: RecentCallsCardProps) {
  /** The newest calls from the REST API. */
  const loaded = useListCalls({ limit: ROWS });
  /** Calls that the live stream delivered, newest first. */
  const liveCalls = useLive((state) => state.recentCalls);
  /** Snapshot while paused, or undefined while live. */
  const [frozen, setFrozen] = useState<CallSummary[]>();
  /** Merged unique calls, newest first. */
  const merged = useMemo(() => {
    /** IDs already kept. */
    const seen = new Set<string>();
    return [...liveCalls, ...(loaded.data?.items ?? [])]
      .filter((call) => !seen.has(call.id) && seen.add(call.id))
      .sort((a, b) => Date.parse(b.startedAt) - Date.parse(a.startedAt))
      .slice(0, ROWS);
  }, [liveCalls, loaded.data]);
  /** Start of the newest paused call; 0 while the paused list is empty. */
  const pausedAt = frozen?.[0] ? Date.parse(frozen[0].startedAt) : 0;
  /** Calls that arrived after the pause; 0 while the stream is on. */
  const pending = frozen
    ? liveCalls.filter((call) => Date.parse(call.startedAt) > pausedAt).length
    : 0;
  /** Name of each client by ID. */
  const names = useMemo(
    () => new Map(clients.map((client) => [client.id, client.name])),
    [clients],
  );
  return (
    <section
      aria-labelledby="recent-calls-heading"
      className="sb-surface flex flex-col overflow-hidden"
    >
      <div className="flex min-h-12 items-center justify-between gap-2 border-b border-border px-4 py-2">
        <h2 id="recent-calls-heading" className="sb-heading text-foreground">
          Recent calls
        </h2>
        <FeedBar
          id="dashboard-stream"
          stream={frozen === undefined}
          onStream={(on) => setFrozen(on ? undefined : merged)}
          pending={pending}
          noun="calls"
          onFlush={() => setFrozen(undefined)}
        />
      </div>
      <div className="flex-1">
        {loaded.data ? (
          <CallRows calls={frozen ?? merged} names={names} />
        ) : loaded.isError ? (
          <div className="p-4">
            <LoadError queries={[loaded]} />
          </div>
        ) : (
          <div className="p-4">
            <Skeleton className="h-40" />
          </div>
        )}
      </div>
    </section>
  );
}
