/** Formats a duration in milliseconds as days, hours, and minutes, dropping the zero leading units. */
export function formatUptime(ms: number): string {
  /** Whole minutes of the duration; a negative duration counts as zero. */
  const totalMinutes = Math.max(0, Math.floor(ms / 60_000));
  /** Whole days. */
  const days = Math.floor(totalMinutes / 1440);
  /** Hours after the whole days. */
  const hours = Math.floor((totalMinutes % 1440) / 60);
  /** Minutes after the whole hours. */
  const minutes = totalMinutes % 60;
  if (days > 0) {
    return `${days}d ${hours}h`;
  }
  if (hours > 0) {
    return `${hours}h ${minutes}m`;
  }
  return `${minutes}m`;
}

/** Formats a count with a `k` suffix from 1000 up and at most one decimal, for example `9.4k`. */
export function compactCount(count: number): string {
  if (count < 1000) {
    return String(count);
  }
  return `${Number((count / 1000).toFixed(1))}k`;
}

/** Formats the time between `iso` and `now` in the largest fitting unit, for example "5 minutes ago". */
export function formatRelative(iso: string, now: number = Date.now()): string {
  /** Signed seconds from now; negative for a past time. */
  const seconds = Math.round((new Date(iso).getTime() - now) / 1000);
  /** Formatter with words such as "yesterday" for a one-unit distance. */
  const formatter = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
  /** Units from largest to smallest with their length in seconds. */
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ["day", 86400],
    ["hour", 3600],
    ["minute", 60],
  ];
  /** Unit and length of the first unit that fits. */
  for (const [unit, length] of units) {
    if (Math.abs(seconds) >= length) {
      return formatter.format(Math.round(seconds / length), unit);
    }
  }
  return formatter.format(seconds, "second");
}

/** Formats an error share as a percent with one decimal, or a hyphen when there were no calls. */
export function formatErrorRate(calls: number, errors: number): string {
  return calls === 0 ? "-" : `${((errors / calls) * 100).toFixed(1)}%`;
}

/** Formats a latency in milliseconds as `<n> ms`, or as `<n.n> s` from 1000 ms. */
export function formatLatency(ms: number): string {
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)} s` : `${Math.round(ms)} ms`;
}
