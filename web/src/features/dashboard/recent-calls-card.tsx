import { useMemo, useState } from "react";
import { type CallSummary, type Client, useListCalls } from "@/api/gen/signalbox";
import { Outcome } from "@/components/outcome";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { useLive } from "@/live/live-store";

/** Number of calls that the card lists. */
const ROWS = 10;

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
 * List of calls. The rows that were not in the first list that this component rendered fade in
 * with a highlight for one second; the highlight is a CSS animation that plays once when the row
 * mounts, so a later render does not replay it.
 */
function CallRows({ calls, names }: CallRowsProps) {
  /** IDs of the calls of the first render. */
  const [initial] = useState(() => new Set(calls.map((call) => call.id)));
  if (calls.length === 0) {
    return <p className="text-muted-foreground">No calls yet.</p>;
  }
  return (
    <ul className="grid gap-0.5">
      {calls.map((call) => (
        <li
          key={call.id}
          className={`flex items-center gap-2 rounded-md px-1 py-0.5 ${initial.has(call.id) ? "" : "row-new"}`}
        >
          <time dateTime={call.startedAt} className="font-mono text-xs text-muted-foreground">
            {new Date(call.startedAt).toLocaleTimeString("en-GB")}
          </time>
          <span className="truncate">{names.get(call.clientId) ?? call.clientId}</span>
          <span aria-hidden="true">→</span>
          <span className="truncate font-mono text-xs">{call.name}</span>
          <span className="ml-auto text-xs">
            <Outcome outcome={call.outcome} />
          </span>
        </li>
      ))}
    </ul>
  );
}

/** Card with the ten newest calls: the loaded list first, then live calls on top; a switch freezes it. */
export function RecentCallsCard({ clients }: RecentCallsCardProps) {
  /** The newest calls from the REST API. */
  const loaded = useListCalls({ limit: ROWS });
  /** Calls that the live stream delivered, newest first. */
  const liveCalls = useLive((state) => state.recentCalls);
  /** True while new calls enter the list. */
  const [stream, setStream] = useState(true);
  /** List at the moment the user froze the stream, or undefined while it streams. */
  const [frozen, setFrozen] = useState<CallSummary[]>();
  /** Live calls first, then the loaded ones, without repeats by ID. */
  const merged = useMemo(() => {
    /** IDs that the list already holds. */
    const seen = new Set<string>();
    return [...liveCalls, ...(loaded.data?.items ?? [])]
      .filter((call) => !seen.has(call.id) && seen.add(call.id))
      .slice(0, ROWS);
  }, [liveCalls, loaded.data]);
  /** Name of each client by ID. */
  const names = useMemo(
    () => new Map(clients.map((client) => [client.id, client.name])),
    [clients],
  );
  return (
    <Card size="sm">
      <CardHeader className="flex flex-row items-center justify-between">
        <h2 className="font-medium">Recent calls</h2>
        <div className="flex items-center gap-2">
          <Switch
            id="dashboard-stream"
            checked={stream}
            onCheckedChange={(checked) => {
              setStream(checked);
              setFrozen(checked ? undefined : merged);
            }}
          />
          <Label htmlFor="dashboard-stream">Stream</Label>
        </div>
      </CardHeader>
      <CardContent>
        {loaded.data ? (
          <CallRows calls={frozen ?? merged} names={names} />
        ) : (
          <Skeleton className="h-40" />
        )}
      </CardContent>
    </Card>
  );
}
