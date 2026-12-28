/**
 * After server creation or deletion, a reopened editor must wait for current profile rules.
 * Merely marking cached data stale lets a fast description edit drop a grant or submit a deleted
 * server ID. Clearing an open editor drops its draft. The profile e2e tests cover neither race.
 */
import { QueryClient, QueryObserver } from "@tanstack/react-query";
import { expect, it } from "vitest";
import { getGetProfileQueryKey, getListProfilesQueryKey, type Profile } from "@/api/gen/signalbox";
import { resetServerProfiles } from "./profile-cache";

/** Builds a complete cache entry for the generated query keys. */
function profile(id: string, name: string, rules: Profile["rules"] = []): Profile {
  return {
    builtIn: false,
    createdAt: "2026-01-01T00:00:00Z",
    description: "",
    id,
    name,
    rules,
    signalboxTools: "off",
    updatedAt: "2026-01-01T00:00:00Z",
  };
}

it("withholds stale profile lists and details before an immediate edit", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
  const list = getListProfilesQueryKey();
  const assigned = getGetProfileQueryKey("assigned");
  const other = getGetProfileQueryKey("other");
  const tool = { kind: "tool", serverId: "old", toolName: "read" } as const;
  const original = profile("assigned", "Assigned", [tool]);
  const updated = profile("assigned", "Assigned", [tool, { kind: "server", serverId: "new" }]);
  const unrelated = profile("other", "Other");
  client.setQueryData(list, [original]);
  client.setQueryData(assigned, original);
  client.setQueryData(other, unrelated);

  await resetServerProfiles(client, ["assigned"]);
  expect(client.getQueryData(list)).toBeUndefined();
  expect(client.getQueryData(assigned)).toBeUndefined();
  expect(client.getQueryData(other)).toEqual(unrelated);

  client.setQueryData(list, [updated]);
  client.setQueryData(assigned, updated);
  await resetServerProfiles(client);
  expect(client.getQueryData(list)).toBeUndefined();
  expect(client.getQueryData(assigned)).toBeUndefined();
});

it("replaces an initial read that started before the server change", async () => {
  const client = new QueryClient();
  const queryKey = getGetProfileQueryKey("opening");
  let stored = profile("opening", "before");
  const observer = new QueryObserver(client, { queryKey, queryFn: async () => stored });
  const unsubscribe = observer.subscribe(() => {});
  try {
    // The first read captured the previous value, but its promise has not settled yet.
    stored = profile("opening", "after");
    await resetServerProfiles(client);
    expect(client.getQueryData(queryKey)?.name).toBe("after");
  } finally {
    unsubscribe();
  }
});

it("keeps an open profile mounted until its new rules arrive", async () => {
  const client = new QueryClient();
  const queryKey = getGetProfileQueryKey("open");
  client.setQueryData(queryKey, profile("open", "before"));
  const observer = new QueryObserver(client, {
    queryKey,
    staleTime: Infinity,
    queryFn: async () => profile("open", "after"),
  });
  const unsubscribe = observer.subscribe(() => {});
  try {
    const refresh = resetServerProfiles(client);
    expect(client.getQueryData(queryKey)?.name).toBe("before");
    await refresh;
    expect(client.getQueryData(queryKey)?.name).toBe("after");
  } finally {
    unsubscribe();
  }
});
