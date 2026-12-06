import { useMemo } from "react";

/** Time range of the Activity page. */
export type ActivityRange = "1h" | "24h" | "7d" | "14d";

/** Ranges that the Range select offers, with their labels and lengths in milliseconds. */
export const RANGES: { value: ActivityRange; label: string; ms: number }[] = [
  { value: "1h", label: "Last hour", ms: 3_600_000 },
  { value: "24h", label: "Last 24 hours", ms: 86_400_000 },
  { value: "7d", label: "Last 7 days", ms: 604_800_000 },
  { value: "14d", label: "Last 14 days", ms: 1_209_600_000 },
];

/**
 * Returns the RFC 3339 start of a range. It is computed when the range changes, not on every
 * render, so it can be part of a query key.
 */
export function useRangeStart(range: ActivityRange): string {
  return useMemo(() => {
    /** Length of the range in milliseconds. */
    const ms = RANGES.find((item) => item.value === range)?.ms ?? 0;
    return new Date(Date.now() - ms).toISOString();
  }, [range]);
}
