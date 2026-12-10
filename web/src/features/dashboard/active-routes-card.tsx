import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import type { Client, Server } from "@/api/gen/signalbox";
import { Skeleton } from "@/components/ui/skeleton";
import { errorRateTone } from "@/lib/format";
import { serverNames as serverNamesOf } from "@/lib/server-names";
import { useLive, useLiveStatus } from "@/live/live-store";

/** Most routes that the card lists; the Topology page shows all of them. */
const MAX_ROUTES = 8;

/** Returns the text of a call count, for example "1 call" or "12 calls". */
function callsText(calls: number): string {
  return calls === 1 ? "1 call" : `${calls} calls`;
}

/** Text colour of each error-rate tone, as the shared error-rate figure uses; a share under 1% shows as a warning. */
const TONE_CLASS = { danger: "text-destructive", warning: "text-warning" } as const;

/** Props of `ActiveRoutesCard`. */
type ActiveRoutesCardProps = {
  /** Clients that the UI shows, for their names. */
  clients: Client[];
  /** Servers of the gateway, for their names. */
  servers: Server[];
};

/**
 * Card with the client-to-server routes that had calls in the last 5 minutes or have a call in
 * flight, busiest first, from the live store. Each count carries the test ID of the topology
 * edge label (`edge-label-<client>-<server>`), so the A5 check reads the same figure here.
 */
export function ActiveRoutesCard({ clients, servers }: ActiveRoutesCardProps) {
  /** Live client-to-server edges by `client|server` key. */
  const edges = useLive((state) => state.edges);
  /** Sequence of the last live update; zero until the first snapshot arrives. */
  const seq = useLive((state) => state.seq);
  /** Status of the live stream; before the first snapshot it decides between loading and unavailable. */
  const status = useLiveStatus();
  /** Active routes, most calls first, then most calls in flight, then the newest call. */
  const routes = useMemo(
    () =>
      Object.values(edges)
        .filter((edge) => edge.calls5m > 0 || edge.inFlight > 0)
        .sort(
          (a, b) =>
            b.calls5m - a.calls5m ||
            b.inFlight - a.inFlight ||
            Date.parse(b.lastCallAt) - Date.parse(a.lastCallAt),
        )
        .slice(0, MAX_ROUTES),
    [edges],
  );
  /** Name of each client by ID. */
  const clientNames = useMemo(
    () => new Map(clients.map((client) => [client.id, client.name])),
    [clients],
  );
  /** Display name of each server by ID, with the built-in Signalbox tools. */
  const serverNames = useMemo(() => serverNamesOf(servers), [servers]);

  return (
    <section
      aria-labelledby="active-routes-heading"
      className="sb-surface flex flex-col overflow-hidden"
    >
      <div className="flex min-h-12 items-center justify-between gap-2 border-b border-border px-4 py-2">
        <div className="flex items-baseline gap-2">
          <h2 id="active-routes-heading" className="sb-heading text-foreground">
            Active routes
          </h2>
          <span className="font-mono text-xs text-muted-foreground">5m</span>
        </div>
        <Link to="/topology" className="text-xs font-medium text-link hover:underline">
          Open topology
        </Link>
      </div>
      {seq === 0 ? (
        status === "connecting" ? (
          <div className="p-4">
            <Skeleton className="h-32" />
          </div>
        ) : (
          <p className="px-4 py-6 text-sm text-muted-foreground">Live data unavailable.</p>
        )
      ) : routes.length === 0 ? (
        <p className="px-4 py-6 text-sm text-muted-foreground">No calls in the last 5 minutes.</p>
      ) : (
        <ul aria-labelledby="active-routes-heading" className="m-0 list-none p-0">
          {routes.map((edge) => (
            <li
              key={`${edge.clientId}|${edge.serverId}`}
              className="sb-inset-row grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 px-4 py-2"
            >
              <div className="min-w-0">
                <p className="flex min-w-0 items-baseline gap-1.5 text-sm">
                  <span className="truncate font-medium text-foreground">
                    {clientNames.get(edge.clientId) ?? edge.clientId}
                  </span>
                  <span aria-hidden="true" className="shrink-0 text-muted-foreground">
                    →
                  </span>
                  <span className="sr-only"> to </span>
                  <span className="truncate text-foreground">
                    {serverNames.get(edge.serverId) ?? edge.serverId}
                  </span>
                </p>
                <p className="flex min-w-0 gap-2 text-xs text-muted-foreground">
                  <span className="truncate font-mono">{edge.lastTool}</span>
                  {edge.inFlight > 0 ? (
                    <span className="shrink-0 text-link">{edge.inFlight} in flight</span>
                  ) : null}
                </p>
              </div>
              <div className="grid justify-items-end font-mono text-xs tabular-nums">
                <span
                  data-testid={`edge-label-${edge.clientId}-${edge.serverId}`}
                  className="text-foreground"
                >
                  {callsText(edge.calls5m)}
                </span>
                {edge.errors5m > 0 ? (
                  <span
                    className={TONE_CLASS[errorRateTone(edge.calls5m, edge.errors5m) ?? "warning"]}
                  >
                    {edge.errors5m === 1 ? "1 error" : `${edge.errors5m} errors`}
                  </span>
                ) : null}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
