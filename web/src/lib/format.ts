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

/** Date and time in the user's locale, for example "Dec 8, 2026, 21:45:07". */
const dateTimeFormat = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium",
  timeStyle: "medium",
  hourCycle: "h23",
});

/** Day of a feed heading in the user's locale, for example "Mon, Dec 21, 2026". */
const dayFormat = new Intl.DateTimeFormat(undefined, {
  weekday: "short",
  day: "numeric",
  month: "short",
  year: "numeric",
});

/** 24-hour wall-clock time with seconds, for example "21:45:07". */
const clockFormat = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

/** 24-hour wall-clock time with milliseconds, for example "21:45:07.123", for log lines. */
const preciseClockFormat = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  fractionalSecondDigits: 3,
  hourCycle: "h23",
});

/**
 * Formats an absolute date and time in the user's locale and time zone. Every absolute date in
 * the UI uses this format, so tooltips, tables, and detail sheets agree.
 */
export function formatDateTime(iso: string): string {
  return dateTimeFormat.format(new Date(iso));
}

/** Formats the local calendar day of a timestamp: "Today", "Yesterday", or the date. */
export function formatDay(iso: string, now: Date = new Date()): string {
  /** Local date text of the timestamp; two times of one day give the same text. */
  const day = new Date(iso).toDateString();
  /** Same clock time on the day before; `setDate` stays correct over a clock change. */
  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  if (day === now.toDateString()) {
    return "Today";
  }
  return day === yesterday.toDateString() ? "Yesterday" : dayFormat.format(new Date(iso));
}

/** Formats the local wall-clock time of a timestamp, with milliseconds when `precise` is true. */
export function formatClock(iso: string, precise = false): string {
  return (precise ? preciseClockFormat : clockFormat).format(new Date(iso));
}

/**
 * Returns the status tone of an error share: `danger` from 5%, `warning` from 1%, and undefined
 * below 1% or without calls. Tables and the dashboard colour error rates with it.
 */
export function errorRateTone(calls: number, errors: number): "danger" | "warning" | undefined {
  if (calls === 0) {
    return undefined;
  }
  /** Error share from 0 to 1. */
  const share = errors / calls;
  if (share >= 0.05) {
    return "danger";
  }
  return share >= 0.01 ? "warning" : undefined;
}

/** Formats an error share as a percent with one decimal, or a hyphen when there were no calls. */
export function formatErrorRate(calls: number, errors: number): string {
  return calls === 0 ? "-" : `${((errors / calls) * 100).toFixed(1)}%`;
}

/** Formats a latency in milliseconds as `<n> ms`, or as `<n.n> s` from 1000 ms. */
export function formatLatency(ms: number): string {
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)} s` : `${Math.round(ms)} ms`;
}
