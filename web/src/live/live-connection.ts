import { ApiError } from "@/api/errors";
import type { LiveDelta, LiveSnapshot } from "@/api/gen/signalbox";
import type { LiveStatus } from "./live-store";
import type { LiveEvents, SSEEvent } from "./sse";

/** Delays in milliseconds before each retry; the last delay repeats. */
export const RETRY_DELAYS_MS = [1000, 2000, 4000, 8000, 15000];

/** Time in milliseconds without an open stream after which the status becomes `offline`. */
export const OFFLINE_AFTER_MS = 30_000;

/** Opens the live stream; it resolves when the stream ends and rejects when it fails. */
export type OpenStream = (opts: {
  /** Signal that closes the stream when aborted. */
  signal: AbortSignal;
  /** Called for each event in stream order. */
  onEvent: (event: SSEEvent<LiveEvents>) => void;
}) => Promise<void>;

/** Callbacks and the stream function of a live connection. */
export type LiveConnectionOptions = {
  /** Opens the stream; tests inject a fake. */
  stream: OpenStream;
  /** Called when the status changes. */
  onStatus: (status: LiveStatus) => void;
  /** Called for each snapshot; `first` is true for the first snapshot of this connection object. */
  onSnapshot: (snapshot: LiveSnapshot, first: boolean) => void;
  /** Called for each delta. */
  onDelta: (delta: LiveDelta) => void;
  /** Called when the stream fails with 401; the connection then stops. */
  onUnauthorized: (error: ApiError) => void;
};

/** Handle of a running live connection. */
export type LiveConnection = {
  /** Drops the current stream and any wait, and opens a new stream now. */
  reconnect: () => void;
  /** Closes the stream and cancels all timers. */
  stop: () => void;
};

/**
 * Starts a live connection. The status is `connecting` until the first snapshot and `live` after
 * each snapshot. A stream that ends or fails sets `reconnecting` and retries after
 * `RETRY_DELAYS_MS`; the delays restart from the first one after a snapshot. The status becomes
 * `offline` after `OFFLINE_AFTER_MS` without a snapshot, and the retries go on.
 */
export function startLiveConnection(options: LiveConnectionOptions): LiveConnection {
  /** Controller of the current stream; undefined while no stream is open. */
  let controller: AbortController | undefined;
  /** Timer of the next retry. */
  let retryTimer: ReturnType<typeof setTimeout> | undefined;
  /** Timer that sets the status to offline. */
  let offlineTimer: ReturnType<typeof setTimeout> | undefined;
  /** Retries done since the last snapshot. */
  let attempt = 0;
  /** True after the first snapshot. */
  let seenSnapshot = false;
  /** True after `stop`. */
  let stopped = false;
  /** Status that was reported last. */
  let status: LiveStatus = "connecting";

  /** Reports a status once; a repeated status is not sent again. */
  function setStatus(next: LiveStatus): void {
    if (next !== status) {
      status = next;
      options.onStatus(next);
    }
  }

  /** Sets the offline timer unless it runs already. */
  function armOffline(): void {
    offlineTimer ??= setTimeout(() => {
      offlineTimer = undefined;
      setStatus("offline");
    }, OFFLINE_AFTER_MS);
  }

  /** Handles a stream that ended or failed: reports it and schedules the retry. */
  function lost(error: unknown): void {
    controller = undefined;
    if (error instanceof ApiError && error.status === 401) {
      stop();
      options.onUnauthorized(error);
      return;
    }
    // A failed retry while offline keeps the offline status.
    if (status !== "offline") {
      setStatus("reconnecting");
    }
    armOffline();
    /** Wait before the next attempt. */
    const delay = RETRY_DELAYS_MS[Math.min(attempt, RETRY_DELAYS_MS.length - 1)];
    attempt++;
    retryTimer = setTimeout(connect, delay);
  }

  /** Opens a stream; events and the end of an older stream are ignored. */
  function connect(): void {
    retryTimer = undefined;
    /** Controller of this stream. */
    const own = new AbortController();
    controller = own;
    options
      .stream({
        signal: own.signal,
        onEvent: (event) => {
          if (own.signal.aborted) {
            return;
          }
          if (event.name === "snapshot") {
            attempt = 0;
            clearTimeout(offlineTimer);
            offlineTimer = undefined;
            setStatus("live");
            options.onSnapshot(event.data, !seenSnapshot);
            seenSnapshot = true;
          } else {
            options.onDelta(event.data);
          }
        },
      })
      .then(
        () => (own.signal.aborted ? undefined : lost(undefined)),
        (error: unknown) => (own.signal.aborted ? undefined : lost(error)),
      );
  }

  /** Closes the stream and cancels the timers. */
  function stop(): void {
    stopped = true;
    controller?.abort();
    controller = undefined;
    clearTimeout(retryTimer);
    clearTimeout(offlineTimer);
    retryTimer = undefined;
    offlineTimer = undefined;
  }

  options.onStatus(status);
  armOffline();
  connect();
  return {
    reconnect: () => {
      if (stopped) {
        return;
      }
      controller?.abort();
      clearTimeout(retryTimer);
      setStatus("reconnecting");
      armOffline();
      connect();
    },
    stop,
  };
}

/**
 * Schedules `run` on the first call and then at most once per `ms`. A call
 * inside the quiet period is not lost: one trailing run happens when the period ends.
 * `delay` shifts each run past the recorder flush without delaying live events. It must be less
 * than `ms`. `cancel` drops both the scheduled run and any pending trailing run.
 */
export function throttleTrailing(run: () => void, ms: number, delay = 0) {
  /** Timer for a read that must wait until the gateway stores its batch. */
  let delayed: ReturnType<typeof setTimeout> | undefined;
  /** Time of the last run. */
  let last = Number.NEGATIVE_INFINITY;
  /** Timer of the pending trailing run. */
  let timer: ReturnType<typeof setTimeout> | undefined;
  /** Starts a new throttle period and schedules its read. */
  function schedule() {
    timer = undefined;
    last = Date.now();
    if (delay > 0) {
      delayed = setTimeout(run, delay);
    } else {
      run();
    }
  }
  return {
    /** Requests a run. */
    call: (): void => {
      if (timer !== undefined) {
        return;
      }
      /** Milliseconds until the quiet period ends. */
      const wait = last + ms - Date.now();
      if (wait <= 0) {
        schedule();
      } else {
        timer = setTimeout(schedule, wait);
      }
    },
    /** Drops pending work and lets the next request start a new period. */
    cancel: (): void => {
      clearTimeout(timer);
      clearTimeout(delayed);
      timer = undefined;
      last = Number.NEGATIVE_INFINITY;
    },
  };
}
