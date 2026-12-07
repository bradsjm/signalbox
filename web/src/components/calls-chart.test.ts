// Contract: when the call statistics query failed and has no data, `CallsChart` shows the load
// error of that query (its reason and Retry) in place of the chart; while the query loads, it
// shows no load error.
// Defect: a failed statistics request left the chart area as a loading skeleton forever, with no
// reason and no way to retry short of a page reload.
// No stronger test covers it: `load-error.test.ts` covers the alert itself, not the chart that
// must choose it; no other test renders the chart.
// The file is `.ts` because Vitest collects only `src/**/*.test.ts`, so it uses `createElement`.
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "@/api/errors";
import { CallsChart } from "./calls-chart";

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
