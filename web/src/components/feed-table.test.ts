// Contract: `feedLines` keeps every row in order and puts one heading before the first row of each
// local day.
// Defect: a feed over midnight shows a time of day without its day, repeats a heading, or drops a
// row at a day change.
// No stronger test covers it: the e2e specs make calls of one day only.
import { describe, expect, it } from "vitest";
import { feedLines } from "./feed-table";

describe("feedLines", () => {
  it("adds a heading at each day change only", () => {
    /** Noon of the current day. */
    const now = new Date(2026, 5, 10, 12, 0);
    /** Rows newest first: two of the current day, two of the day before, across midnight. */
    const rows = [
      new Date(2026, 5, 10, 11, 0),
      new Date(2026, 5, 10, 0, 0),
      new Date(2026, 5, 9, 23, 59),
      new Date(2026, 5, 9, 1, 0),
    ].map((date) => date.toISOString());
    expect(feedLines(rows, (row) => row, now)).toEqual([
      { day: "Today" },
      { row: rows[0] },
      { row: rows[1] },
      { day: "Yesterday" },
      { row: rows[2] },
      { row: rows[3] },
    ]);
  });

  it("returns no heading without rows", () => {
    expect(feedLines<string>([], (row) => row)).toEqual([]);
  });
});
