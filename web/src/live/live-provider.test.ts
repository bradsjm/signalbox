/**
 * Contract: `invalidateServers` marks the server list and the detail and capability queries of the
 * changed servers stale, and no other server's detail or capability query.
 * Defect: a prefix invalidation refetches the capabilities of every server on each state change.
 * No stronger test covers this: no other test runs the live provider.
 */
import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { invalidateServers } from "./live-provider";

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
