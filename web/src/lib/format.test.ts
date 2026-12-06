// Contract: `formatUptime` shows the two largest non-zero-leading units of a duration (days and
// hours, hours and minutes, or minutes) and never a negative value.
// Defect: a wrong unit boundary (for example 60 minutes shown as 60m, or a day shown as 24h)
// misreports how long the gateway has run in the top bar and on the About tab.
// No stronger test covers it: no other code formats durations.
// Contract: `compactCount` shortens counts of 1000 and more to a `k` value with at most one
// decimal and leaves smaller counts whole. Defect: a wrong boundary or rounding misstates the
// token estimate of a profile in the summary card (for example 999 as 1k, or 10049 as 10.0k).
import { describe, expect, it } from "vitest";
import { compactCount, formatUptime } from "./format";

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
