/**
 * Contract: `startLiveConnection` reports the stream status as the top bar needs it (connecting
 * until the first snapshot, live after each snapshot, reconnecting when the stream ends or fails,
 * offline after 30 s without a stream), retries after 1, 2, 4, 8, then 15 s and restarts that
 * schedule after a snapshot, stops on 401, and `reconnect` retries at once. `throttleTrailing`
 * runs at most once per period, with an optional delay for the recorder to store the batch.
 * Defect: a wrong schedule floods a gateway that is down or leaves the page stale for minutes; a
 * schedule that never resets stays slow after recovery; a 401 that retries forever never reaches
 * the login page; a throttle that drops the trailing call leaves call lists stale.
 * No stronger test covers this: no other test runs the live connection.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/api/errors";
import type { LiveSnapshot } from "@/api/gen/signalbox";
import { type OpenStream, startLiveConnection, throttleTrailing } from "./live-connection";
import type { LiveStatus } from "./live-store";

/** Snapshot with no entries. */
const SNAPSHOT: LiveSnapshot = {
  seq: 1,
  at: "",
  clients: null,
  edges: null,
  servers: null,
  toolEdges: null,
};

/** One fake stream attempt that the test can end, fail, or feed. */
type Attempt = {
  /** Signal that the connection passed to the stream. */
  signal: AbortSignal;
  /** Sends a snapshot event. */
  snapshot: () => void;
  /** Ends the stream normally. */
  end: () => void;
  /** Fails the stream. */
  fail: (error: unknown) => void;
};

/** Starts a connection on a fake stream and returns the attempts it makes and the events it reports. */
function setup() {
  /** Attempts in the order of opening. */
  const attempts: Attempt[] = [];
  /** Statuses in the order of reporting. */
  const statuses: LiveStatus[] = [];
  /** Snapshot `first` flags. */
  const firsts: boolean[] = [];
  /** Errors passed to the 401 callback. */
  const unauthorized: ApiError[] = [];
  /** Fake stream function. */
  const stream: OpenStream = ({ signal, onEvent }) =>
    new Promise<void>((resolve, reject) => {
      attempts.push({
        signal,
        snapshot: () => onEvent({ name: "snapshot", data: SNAPSHOT }),
        end: resolve,
        fail: reject,
      });
    });
  const connection = startLiveConnection({
    stream,
    onStatus: (s) => statuses.push(s),
    onSnapshot: (_s, first) => firsts.push(first),
    onDelta: () => {},
    onUnauthorized: (e) => unauthorized.push(e),
  });
  return { attempts, statuses, firsts, unauthorized, connection };
}

/** Lets the promise callbacks of the fake stream run. */
const flush = () => vi.advanceTimersByTimeAsync(0);

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

describe("startLiveConnection", () => {
  it("is connecting until the first snapshot, live after it, reconnecting when the stream ends", async () => {
    const { attempts, statuses, firsts } = setup();
    expect(statuses).toEqual(["connecting"]);
    attempts[0]?.snapshot();
    expect(statuses).toEqual(["connecting", "live"]);
    attempts[0]?.end();
    await flush();
    expect(statuses).toEqual(["connecting", "live", "reconnecting"]);
    await vi.advanceTimersByTimeAsync(1000);
    attempts[1]?.snapshot();
    expect(statuses).toEqual(["connecting", "live", "reconnecting", "live"]);
    expect(firsts).toEqual([true, false]);
  });

  it("retries after 1, 2, 4, 8, 15, 15 s and restarts the schedule after a snapshot", async () => {
    const { attempts } = setup();
    for (const delay of [1000, 2000, 4000, 8000, 15000, 15000]) {
      const count = attempts.length;
      attempts[count - 1]?.fail(new Error("down"));
      await flush();
      await vi.advanceTimersByTimeAsync(delay - 1);
      expect(attempts).toHaveLength(count);
      await vi.advanceTimersByTimeAsync(1);
      expect(attempts).toHaveLength(count + 1);
    }
    attempts[attempts.length - 1]?.snapshot();
    const count = attempts.length;
    attempts[count - 1]?.fail(new Error("down"));
    await flush();
    await vi.advanceTimersByTimeAsync(1000);
    expect(attempts).toHaveLength(count + 1);
  });

  it("becomes offline after 30 s without a stream and keeps retrying", async () => {
    const { attempts, statuses } = setup();
    attempts[0]?.fail(new Error("down"));
    await flush();
    await vi.advanceTimersByTimeAsync(29_999);
    expect(statuses.at(-1)).toBe("reconnecting");
    await vi.advanceTimersByTimeAsync(1);
    expect(statuses.at(-1)).toBe("offline");
    const count = attempts.length;
    attempts[count - 1]?.fail(new Error("down"));
    await flush();
    expect(statuses.at(-1)).toBe("offline");
    await vi.advanceTimersByTimeAsync(15_000);
    expect(attempts.length).toBeGreaterThan(count);
  });

  it("does not go offline while a snapshot keeps arriving", async () => {
    const { attempts, statuses } = setup();
    attempts[0]?.snapshot();
    await vi.advanceTimersByTimeAsync(120_000);
    expect(statuses).toEqual(["connecting", "live"]);
  });

  it("stops on 401 and reports it once", async () => {
    const { attempts, unauthorized } = setup();
    const error = new ApiError(401, { title: "Unauthorized" });
    attempts[0]?.fail(error);
    await flush();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(attempts).toHaveLength(1);
    expect(unauthorized).toEqual([error]);
  });

  it("reconnect aborts the old stream and opens a new one at once", async () => {
    const { attempts, statuses, connection } = setup();
    attempts[0]?.fail(new Error("down"));
    await flush();
    connection.reconnect();
    expect(attempts).toHaveLength(2);
    expect(statuses.at(-1)).toBe("reconnecting");
    // The cancelled retry timer must not open a third stream.
    await vi.advanceTimersByTimeAsync(1000);
    expect(attempts).toHaveLength(2);
    attempts[1]?.snapshot();
    connection.reconnect();
    expect(attempts[1]?.signal.aborted).toBe(true);
    expect(attempts).toHaveLength(3);
    // The end of the aborted stream is not a loss.
    attempts[1]?.end();
    await flush();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(attempts).toHaveLength(3);
  });
});

describe("throttleTrailing", () => {
  it("runs at once, then at most once per period with one trailing run", async () => {
    let runs = 0;
    const throttled = throttleTrailing(() => runs++, 5000);
    throttled.call();
    expect(runs).toBe(1);
    throttled.call();
    throttled.call();
    expect(runs).toBe(1);
    await vi.advanceTimersByTimeAsync(4999);
    expect(runs).toBe(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(runs).toBe(2);
    await vi.advanceTimersByTimeAsync(20_000);
    expect(runs).toBe(2);
    throttled.call();
    expect(runs).toBe(3);
  });

  it("waits for storage even on the last call of a burst and cancels pending reads", async () => {
    const runs: number[] = [];
    vi.setSystemTime(0);
    const throttled = throttleTrailing(() => runs.push(Date.now()), 5000, 1500);
    throttled.call();
    await vi.advanceTimersByTimeAsync(1499);
    expect(runs).toEqual([]);
    throttled.call();
    await vi.advanceTimersByTimeAsync(5001);
    expect(runs).toEqual([1500, 6500]);
    await vi.advanceTimersByTimeAsync(5000);
    throttled.call();
    throttled.cancel();
    await vi.advanceTimersByTimeAsync(500);
    throttled.call();
    await vi.advanceTimersByTimeAsync(6500);
    expect(runs).toEqual([1500, 6500, 13500]);
  });

  it("cancel drops the trailing run", async () => {
    let runs = 0;
    const throttled = throttleTrailing(() => runs++, 5000);
    throttled.call();
    throttled.call();
    throttled.cancel();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(runs).toBe(1);
  });
});
