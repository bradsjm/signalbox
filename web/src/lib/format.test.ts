// Contract: `formatUptime` shows the two largest non-zero-leading units of a duration (days and
// hours, hours and minutes, or minutes) and never a negative value.
// Defect: a wrong unit boundary (for example 60 minutes shown as 60m, or a day shown as 24h)
// misreports how long the gateway has run in the top bar and on the About tab.
// No stronger test covers it: no other code formats durations.
import { describe, expect, it } from "vitest";
import { formatUptime } from "./format";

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
