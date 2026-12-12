import type { Query, QueryClient } from "@tanstack/react-query";
import { getGetProfileQueryKey, getListProfilesQueryKey } from "@/api/gen/signalbox";

/**
 * Discards obsolete rules before the editor can initialize a draft from them. Creation names the
 * assigned profiles. A delete can remove rules from any profile and returns no list of their IDs.
 */
export function resetServerProfiles(client: QueryClient, profileIds?: string[]) {
  /** Orval puts the whole path in the first key element, so a list key misses detail queries. */
  const prefix = getGetProfileQueryKey("")[0];
  /** Affected list and detail queries. */
  const predicate = ({ queryKey: [path] }: Query) =>
    path === getListProfilesQueryKey()[0] ||
    (typeof path === "string" &&
      path.startsWith(prefix) &&
      (!profileIds || profileIds.includes(path.slice(prefix.length))));
  // A mounted editor must keep its draft and navigation guard throughout the refetch.
  client.removeQueries({ type: "inactive", predicate });
  // Otherwise TanStack reuses pending initial reads, even if their rules predate the change.
  void client.cancelQueries({ predicate });
  return client.invalidateQueries({ predicate });
}
