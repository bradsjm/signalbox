// Contract: `formatUptime` shows the two largest non-zero-leading units of a duration (days and
// hours, hours and minutes, or minutes) and never a negative value.
// Defect: a wrong unit boundary (for example 60 minutes shown as 60m, or a day shown as 24h)
// misreports how long the gateway has run in the top bar and on the About tab.
// No stronger test covers it: no other code formats durations.
// Contract: `formatErrorRate` and `formatLatency` format the Servers grid columns Errors and p95
// (one decimal percent, a hyphen for zero calls, `ms` below 1000 and `s` from 1000).
// Defect: a wrong boundary or a division by zero shows NaN% or 1000 ms in the grid.
// Contract: `compactCount` shortens counts of 1000 and more to a `k` value with at most one
// decimal and leaves smaller counts whole. Defect: a wrong boundary or rounding misstates the
// token estimate of a profile in the summary card (for example 999 as 1k, or 10049 as 10.0k).
// Contract: `errorRateTone` is undefined below 1% or without calls, `warning` from 1%, and
// `danger` from 5%. Defect: a wrong boundary colours a healthy server red, or leaves a failing
// server uncoloured in the Servers grid and on the dashboard.
// Contract: `formatDay` names the local day of a feed heading: Today, Yesterday, or the date.
// Defect: a comparison by elapsed hours calls 23:50 of the day before "Today", so the user reads
// the time of a call on the wrong day.
import { describe, expect, it } from "vitest";
import {
  compactCount,
  errorRateTone,
  formatDay,
  formatErrorRate,
  formatLatency,
  formatUptime,
} from "./format";

describe("formatUptime", () => {
  it("switches units at 60 minutes and 24 hours", () => {
    expect(formatUptime(0)).toBe("0m");
    expect(formatUptime(59_999)).toBe("0m");
    expect(formatUptime(59 * 60_000)).toBe("59m");
    expect(formatUptime(60 * 60_000)).toBe("1h 0m");
    expect(formatUptime((23 * 60 + 59) * 60_000)).toBe("23h 59m");
    expect(formatUptime(24 * 3_600_000)).toBe("1d 0h");
    expect(formatUptime((50 * 60 + 30) * 60_000)).toBe("2d 2h");
  });

  it("treats a negative duration as zero", () => {
    expect(formatUptime(-5_000)).toBe("0m");
  });
});

describe("formatDay", () => {
  it("names days by the local calendar, not by the elapsed hours", () => {
    /** Ten minutes after local midnight on the first of a month. */
    const now = new Date(2026, 2, 1, 0, 10);
    expect(formatDay(new Date(2026, 2, 1, 0, 0).toISOString(), now)).toBe("Today");
    expect(formatDay(new Date(2026, 1, 28, 23, 50).toISOString(), now)).toBe("Yesterday");
    expect(formatDay(new Date(2026, 1, 28, 0, 0).toISOString(), now)).toBe("Yesterday");
    expect(formatDay(new Date(2026, 1, 27, 23, 59).toISOString(), now)).toMatch(/27.*2026/);
  });
});

describe("compactCount", () => {
  it("keeps counts below 1000 and rounds larger ones to one decimal", () => {
    expect(compactCount(0)).toBe("0");
    expect(compactCount(999)).toBe("999");
    expect(compactCount(1000)).toBe("1k");
    expect(compactCount(9400)).toBe("9.4k");
    expect(compactCount(12_000)).toBe("12k");
    expect(compactCount(10_049)).toBe("10k");
  });
});

describe("formatErrorRate", () => {
  it("shows a percent with one decimal and a hyphen for zero calls", () => {
    expect(formatErrorRate(0, 0)).toBe("-");
    expect(formatErrorRate(3, 0)).toBe("0.0%");
    expect(formatErrorRate(8, 1)).toBe("12.5%");
    expect(formatErrorRate(3, 1)).toBe("33.3%");
    expect(formatErrorRate(2, 2)).toBe("100.0%");
  });
});

describe("formatLatency", () => {
  it("switches from milliseconds to seconds at 1000 ms", () => {
    expect(formatLatency(0)).toBe("0 ms");
    expect(formatLatency(999)).toBe("999 ms");
    expect(formatLatency(1000)).toBe("1.0 s");
    expect(formatLatency(1250)).toBe("1.3 s");
    expect(formatLatency(15400)).toBe("15.4 s");
  });
});

describe("errorRateTone", () => {
  it("colours the share from 1% and turns to danger at 5%", () => {
    expect(errorRateTone(0, 0)).toBeUndefined();
    expect(errorRateTone(1000, 9)).toBeUndefined();
    expect(errorRateTone(100, 1)).toBe("warning");
    expect(errorRateTone(1000, 49)).toBe("warning");
    expect(errorRateTone(20, 1)).toBe("danger");
    expect(errorRateTone(3, 3)).toBe("danger");
  });
});
