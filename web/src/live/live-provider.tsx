import { type QueryClient, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";
import { useEffect } from "react";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";
import { redirectToLogin } from "@/lib/session-redirect";
import { type LiveConnection, startLiveConnection, throttleTrailing } from "./live-connection";
import { applyDelta, applySnapshot, emptyLive } from "./live-state";
import { getLive, setLive, setLiveStatus } from "./live-store";
import { type LiveEvents, streamSSE } from "./sse";

/** Milliseconds between invalidations of the call and activity queries. */
const INVALIDATE_MS = 5000;

/**
 * Milliseconds between invalidations of the 24 h and 7 d call statistics. Those queries scan many
 * stored calls, so a dashboard that refetches them every few seconds loads the database.
 */
export const LONG_WINDOW_INVALIDATE_MS = 60_000;

/**
 * Milliseconds after a snapshot before the Activity feeds load again. It is longer than the 1 s
 * batch interval in which the gateway stores finished calls, so calls that finished just before
 * the stream opened are stored by then.
 */
const FEED_REFETCH_MS = 1500;

/** Connection that the mounted provider runs, or undefined when none runs. */
let current: LiveConnection | undefined;

/** Drops the open stream, if any, and opens a new one now; the offline chip calls it. */
export function reconnectLive(): void {
  current?.reconnect();
}

/**
 * Reports whether `queryKey` belongs to a 24 h or 7 d call statistics or summary query. The key is
 * `["/calls/stats" | "/calls/summary", { window }]`; a missing window means 1 h on the server.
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
  const window = (params as { window?: unknown }).window;
  return window === "24h" || window === "7d";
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
    );
    /** Invalidation of the 24 h and 7 d call statistics, throttled. */
    const longCalls = throttleTrailing(
      () => invalidatePrefix(queryClient, "/calls", isLongWindowCallQuery),
      LONG_WINDOW_INVALIDATE_MS,
    );
    /** Invalidation of activity queries, throttled. */
    const activity = throttleTrailing(
      () => invalidatePrefix(queryClient, "/activity"),
      INVALIDATE_MS,
    );
    /** Invalidation of the Activity feeds after a delta lost calls, throttled. */
    const feeds = throttleTrailing(() => invalidatePrefix(queryClient, "feed-"), INVALIDATE_MS);
    /** Timer of the delayed feed reload after a snapshot, if one is pending. */
    let feedTimer: ReturnType<typeof setTimeout> | undefined;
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
          invalidatePrefix(queryClient, "/calls");
          invalidatePrefix(queryClient, "/activity");
        }
        // The Activity feeds skip the per-delta refresh to keep their rows still. A snapshot carries
        // no calls, so items that finished before this stream opened (on page load or during a
        // reconnect gap) reach the feeds only through one reload after the gateway stored them.
        clearTimeout(feedTimer);
        feedTimer = setTimeout(() => invalidatePrefix(queryClient, "feed-"), FEED_REFETCH_MS);
      },
      onDelta: (delta) => {
        setLive(applyDelta(getLive(), delta, Date.now()));
        if (delta.servers && delta.servers.length > 0) {
          invalidateServers(queryClient, new Set(delta.servers.map((server) => server.id)));
          invalidatePrefix(queryClient, PROFILE_PREVIEW_KEY);
        }
        if (delta.callsTruncated) {
          feeds.call();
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
      clearTimeout(feedTimer);
      calls.cancel();
      longCalls.cancel();
      activity.cancel();
      feeds.cancel();
      current = undefined;
      setLive(emptyLive());
      setLiveStatus("connecting");
    };
  }, [queryClient, router]);
  return null;
}
