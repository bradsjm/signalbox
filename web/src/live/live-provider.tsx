import { type QueryClient, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";
import { useEffect } from "react";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";
import { redirectToLogin } from "@/lib/session-redirect";
import { type LiveConnection, startLiveConnection, throttleTrailing } from "./live-connection";
import { applyDelta, applySnapshot, emptyLive, MAX_RECENT } from "./live-state";
import { getLive, requestFeedRefresh, setLive, setLiveStatus } from "./live-store";
import { type LiveEvents, streamSSE } from "./sse";

/** Milliseconds between invalidations of the call and activity queries. */
const INVALIDATE_MS = 5000;

/**
 * Milliseconds between invalidations of the 24 h and 7 d call statistics. Those queries scan many
 * stored calls, so a dashboard that refetches them every few seconds loads the database.
 */
export const LONG_WINDOW_INVALIDATE_MS = 60_000;

/**
 * Milliseconds before reading stored calls after a snapshot or delta. It is longer than the 1 s
 * batch interval in which the gateway stores finished calls, so calls that finished just before
 * the stream opened are stored by then.
 */
const RECORDER_DELAY_MS = 1500;

/** Connection that the mounted provider runs, or undefined when none runs. */
let current: LiveConnection | undefined;

/** Drops the open stream, if any, and opens a new one now; the offline chip calls it. */
export function reconnectLive(): void {
  current?.reconnect();
}

/**
 * Reports whether `queryKey` belongs to a long-window call statistics or summary query. The key is
 * `["/calls/stats" | "/calls/summary", { window }]`. Only the 14-day Activity summary has `from`
 * without a named window.
 */
export function isLongWindowCallQuery(queryKey: readonly unknown[]): boolean {
  /** First element of the query key. */
  const head = queryKey[0];
  /** Parameters element of the query key. */
  const params = queryKey[1];
  if (head !== "/calls/stats" && head !== "/calls/summary") {
    return false;
  }
  if (typeof params !== "object" || params === null) {
    return false;
  }
  /** Time window that the query asks for. */
  const { window, from } = params as { window?: unknown; from?: unknown };
  return window === "24h" || window === "7d" || (head === "/calls/summary" && !window && !!from);
}

/**
 * Invalidates every query whose first key element starts with `prefix` and whose key passes
 * `accept`.
 */
function invalidatePrefix(
  queryClient: QueryClient,
  prefix: string,
  accept: (queryKey: readonly unknown[]) => boolean = () => true,
): void {
  void queryClient.invalidateQueries({
    predicate: (query) => {
      /** First element of the query key. */
      const head = query.queryKey[0];
      return typeof head === "string" && head.startsWith(prefix) && accept(query.queryKey);
    },
  });
}

/**
 * Invalidates the server list and the detail and capability queries of the servers in `ids`. A
 * state change can change the tools that a server lists, so capabilities refetch for them too, but
 * not for the other servers.
 */
export function invalidateServers(queryClient: QueryClient, ids: ReadonlySet<string>): void {
  void queryClient.invalidateQueries({
    predicate: (query) => {
      /** First element of the query key. */
      const head = query.queryKey[0];
      if (typeof head !== "string") {
        return false;
      }
      /** Server ID in a `/servers/{id}` or `/servers/{id}/capabilities` key, or undefined. */
      const id = /^\/servers\/([^/]+)(?:\/capabilities)?$/.exec(head)?.[1];
      return head === "/servers" || (id !== undefined && ids.has(id));
    },
  });
}

/**
 * Keeps the live stream open while it is mounted. It feeds the live store and the status store,
 * and invalidates the REST queries that the stream makes stale: server queries at once, call and
 * activity queries at most once every few seconds.
 */
export function LiveProvider() {
  /** Query client whose queries the stream invalidates. */
  const queryClient = useQueryClient();
  /** Router that the 401 handler navigates. */
  const router = useRouter();
  useEffect(() => {
    /** Invalidation of the call queries that are not long-window statistics, throttled. */
    const calls = throttleTrailing(
      () => invalidatePrefix(queryClient, "/calls", (key) => !isLongWindowCallQuery(key)),
      INVALIDATE_MS,
      RECORDER_DELAY_MS,
    );
    /** Invalidation of statistics and totals over a day or longer, throttled. */
    const longCalls = throttleTrailing(
      () => invalidatePrefix(queryClient, "/calls", isLongWindowCallQuery),
      LONG_WINDOW_INVALIDATE_MS,
      RECORDER_DELAY_MS,
    );
    /** Invalidation of activity queries, throttled. */
    const activity = throttleTrailing(
      () => invalidatePrefix(queryClient, "/activity"),
      INVALIDATE_MS,
    );
    /** Restore stored calls after a gap in the live buffer. */
    const callFeed = throttleTrailing(
      () => requestFeedRefresh("feed-calls"),
      INVALIDATE_MS,
      RECORDER_DELAY_MS,
    );
    /** Events are already stored when the stream announces them. */
    const eventFeed = throttleTrailing(() => requestFeedRefresh("feed-events"), INVALIDATE_MS);
    /** Connection that this effect owns. */
    const connection = startLiveConnection({
      stream: (opts) => streamSSE<LiveEvents>("/live", opts),
      onStatus: setLiveStatus,
      onSnapshot: (snapshot, first) => {
        setLive(applySnapshot(getLive(), snapshot, Date.now()));
        if (!first) {
          invalidatePrefix(queryClient, "/servers");
          // Profile previews list server tools, so a server change makes them stale too.
          invalidatePrefix(queryClient, PROFILE_PREVIEW_KEY);
          invalidatePrefix(queryClient, "/profiles");
          invalidatePrefix(queryClient, "/activity");
        }
        // Keep scheduled reads even if the connection drops again before the batch flushes.
        callFeed.call();
        eventFeed.call();
        /** On first load, only recent traffic could still be waiting in the recorder. */
        const cutoff = Date.parse(snapshot.at) - RECORDER_DELAY_MS;
        if (!first || snapshot.clients?.some((client) => Date.parse(client.lastSeen) >= cutoff)) {
          calls.call();
          longCalls.call();
        }
      },
      onDelta: (delta) => {
        /** State before this event, for the same replay check as the live store. */
        const previous = getLive();
        /** State after the delta, or the previous state for an old sequence. */
        const next = applyDelta(previous, delta, Date.now());
        if (next === previous) {
          return;
        }
        setLive(next);
        if (delta.servers && delta.servers.length > 0) {
          invalidateServers(queryClient, new Set(delta.servers.map((server) => server.id)));
          invalidatePrefix(queryClient, PROFILE_PREVIEW_KEY);
          // Client exposure estimates depend on the current tools in each profile.
          invalidatePrefix(queryClient, "/profiles");
        }
        if (delta.callsTruncated || (delta.calls?.length ?? 0) > MAX_RECENT) {
          callFeed.call();
        }
        if ((delta.activity?.length ?? 0) > MAX_RECENT) {
          eventFeed.call();
        }
        if (delta.calls && delta.calls.length > 0) {
          calls.call();
          longCalls.call();
        }
        if (delta.activity && delta.activity.length > 0) {
          activity.call();
        }
      },
      onUnauthorized: () => redirectToLogin(router),
    });
    current = connection;
    return () => {
      connection.stop();
      calls.cancel();
      longCalls.cancel();
      activity.cancel();
      callFeed.cancel();
      eventFeed.cancel();
      current = undefined;
      setLive(emptyLive());
      setLiveStatus("connecting");
    };
  }, [queryClient, router]);
  return null;
}
