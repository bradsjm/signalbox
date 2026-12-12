/**
 * Contract: `invalidateServers` marks the server list and the detail and capability queries of the
 * changed servers stale, and no other server's detail or capability query. `isLongWindowCallQuery`
 * covers long windows and the custom Activity summary, so the 5 s call throttle and
 * the 60 s long-window throttle each match their own queries.
 * Defect: a prefix invalidation refetches the capabilities of every server on each state change;
 * a wrong long-window predicate refetches 7 d statistics every 5 s, or never refreshes the call
 * list or 1 h statistics.
 * No stronger test covers this: no other test runs the live provider.
 */
import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { invalidateServers, isLongWindowCallQuery } from "./live-provider";

describe("invalidateServers", () => {
  it("invalidates the list and the changed servers only", () => {
    /** Client with fresh data under every key. */
    const client = new QueryClient();
    /** Query keys that the UI uses. */
    const keys = [
      "/servers",
      "/servers/a",
      "/servers/a/capabilities",
      "/servers/b",
      "/servers/b/capabilities",
      "/calls",
    ];
    for (const key of keys) {
      client.setQueryData([key], 1);
    }
    invalidateServers(client, new Set(["a"]));
    expect(keys.filter((key) => client.getQueryState([key])?.isInvalidated)).toEqual([
      "/servers",
      "/servers/a",
      "/servers/a/capabilities",
    ]);
  });
});

describe("isLongWindowCallQuery", () => {
  /** Query key and the expected result for each case. */
  const cases: [readonly unknown[], boolean][] = [
    [["/calls/summary", { window: "1h" }], false],
    [["/calls/summary", { window: "24h" }], true],
    [["/calls/stats", { window: "7d" }], true],
    [["/calls/summary", { window: "1h", from: "2026-10-01T00:00:00Z" }], false],
    [["/calls/summary", { window: "24h", from: "2026-10-01T00:00:00Z" }], true],
    [["/calls/summary", { from: "2026-10-01T00:00:00Z" }], true],
    [["/calls", { window: "7d" }], false],
    [["/calls/summary", {}], false],
    [["/calls/summary"], false],
    [["/callsX", { window: "7d" }], false],
  ];
  it.each(cases)("%j -> %s", (key, expected) => {
    expect(isLongWindowCallQuery(key)).toBe(expected);
  });
});
