// Contract: when the call statistics query failed and has no data, `CallsChart` shows the load
// error of that query (its reason and Retry) in place of the chart; while the query loads, it
// shows no load error.
// Defect: a failed statistics request left the chart area as a loading skeleton forever, with no
// reason and no way to retry short of a page reload.
// No stronger test covers it: `load-error.test.ts` covers the alert itself, not the chart that
// must choose it; no other test renders the chart.
// Contract: a bucket without calls has no p95 value, and a bucket whose neighbors have no calls is
// marked, because its value has no line. Defect: the p95 line fell to 0 ms in every quiet period,
// so an idle server looked fast, or a single measured value was invisible.
// The file is `.ts` because Vitest collects only `src/**/*.test.ts`, so it uses `createElement`.
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "@/api/errors";
import { CallsChart, chartRows } from "./calls-chart";

describe("chartRows", () => {
  it("leaves p95 empty without calls and marks a value between two gaps", () => {
    /** Buckets with the given call counts; each bucket has one error-free p95 of 80.4 ms. */
    const rows = chartRows(
      [3, 2, 0, 1, 0, 4].map((calls, index) => ({
        start: `2026-01-01T0${index}:00:00Z`,
        calls,
        errors: calls === 3 ? 1 : 0,
        p95Ms: calls === 0 ? 0 : 80.4,
      })),
    );
    expect(rows.map((row) => row.p95Ms)).toEqual([80, 80, null, 80, null, 80]);
    expect(rows.map((row) => row.isolated)).toEqual([false, false, false, true, false, true]);
    expect(rows[0]).toMatchObject({ calls: 3, ok: 2, errors: 1 });
  });
});

describe("CallsChart", () => {
  it("shows the load error of a failed query and no load error while the query loads", () => {
    const failed = renderToStaticMarkup(
      createElement(CallsChart, {
        query: {
          data: undefined,
          isError: true,
          error: new ApiError(503, { detail: "Stats store unavailable" }),
          isFetching: false,
          refetch: vi.fn(),
        },
      }),
    );
    expect(failed).toContain('data-testid="load-error"');
    // The reason comes from the fixture error, so the alert belongs to this query.
    expect(failed).toContain("Stats store unavailable");

    const loading = renderToStaticMarkup(
      createElement(CallsChart, {
        query: { data: undefined, isError: false, error: null, isFetching: true, refetch: vi.fn() },
      }),
    );
    expect(loading).not.toContain('data-testid="load-error"');
  });
});
