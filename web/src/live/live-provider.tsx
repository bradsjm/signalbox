import { type QueryClient, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";
import { useEffect } from "react";
import { redirectToLogin } from "@/lib/session-redirect";
import { type LiveConnection, startLiveConnection, throttleTrailing } from "./live-connection";
import { applyDelta, applySnapshot, emptyLive } from "./live-state";
import { getLive, setLive, setLiveStatus } from "./live-store";
import { type LiveEvents, streamSSE } from "./sse";

/** Milliseconds between invalidations of the call and activity queries. */
const INVALIDATE_MS = 5000;

/** Connection that the mounted provider runs, or undefined when none runs. */
let current: LiveConnection | undefined;

/** Drops the open stream, if any, and opens a new one now; the offline chip calls it. */
export function reconnectLive(): void {
  current?.reconnect();
}

/** Invalidates every query whose first key element starts with `prefix`. */
function invalidatePrefix(queryClient: QueryClient, prefix: string): void {
  void queryClient.invalidateQueries({
    predicate: (query) => {
      /** First element of the query key. */
      const head = query.queryKey[0];
      return typeof head === "string" && head.startsWith(prefix);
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
    /** Invalidation of call queries, throttled. */
    const calls = throttleTrailing(() => invalidatePrefix(queryClient, "/calls"), INVALIDATE_MS);
    /** Invalidation of activity queries, throttled. */
    const activity = throttleTrailing(
      () => invalidatePrefix(queryClient, "/activity"),
      INVALIDATE_MS,
    );
    /** Connection that this effect owns. */
    const connection = startLiveConnection({
      stream: (opts) => streamSSE<LiveEvents>("/live", opts),
      onStatus: setLiveStatus,
      onSnapshot: (snapshot, first) => {
        setLive(applySnapshot(getLive(), snapshot, Date.now()));
        if (!first) {
          invalidatePrefix(queryClient, "/servers");
          invalidatePrefix(queryClient, "/calls");
          invalidatePrefix(queryClient, "/activity");
          // The Activity feeds skip the per-delta refresh to keep their rows still, but after a
          // reconnect they may have missed items, so they load again.
          invalidatePrefix(queryClient, "feed-");
        }
      },
      onDelta: (delta) => {
        setLive(applyDelta(getLive(), delta, Date.now()));
        if (delta.servers && delta.servers.length > 0) {
          invalidatePrefix(queryClient, "/servers");
        }
        if (delta.calls && delta.calls.length > 0) {
          calls.call();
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
      activity.cancel();
      current = undefined;
      setLive(emptyLive());
      setLiveStatus("connecting");
    };
  }, [queryClient, router]);
  return null;
}
