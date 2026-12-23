import type { CallSummaryItem } from "@/api/gen/signalbox";

/** Servers that explain the error rate and the p95 of a window. */
export type KpiCauses = {
  /** Totals of the server with the most errors; undefined without errors on a named server. */
  mostErrors: CallSummaryItem | undefined;
  /** Totals of the listed server with the highest p95; undefined without calls. */
  slowest: CallSummaryItem | undefined;
};

/**
 * Picks the causes from the totals per server. A row without a name is left out: a denied or
 * unknown tool can have no server, and a deleted server has no name. `slowest` also needs a server
 * page, which the built-in Signalbox tools do not have. The first row wins a tie.
 */
export function kpiCauses(
  items: CallSummaryItem[],
  names: ReadonlyMap<string, string>,
  listed: ReadonlySet<string>,
): KpiCauses {
  return {
    mostErrors: items
      .filter((item) => item.errors > 0 && names.has(item.serverId))
      .toSorted((a, b) => b.errors - a.errors)[0],
    slowest: items
      .filter((item) => item.calls > 0 && listed.has(item.serverId))
      .toSorted((a, b) => b.p95Ms - a.p95Ms)[0],
  };
}
