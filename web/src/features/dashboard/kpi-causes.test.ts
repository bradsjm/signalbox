// Contract: `kpiCauses` names the server with the most errors and the listed server with the
// highest p95 of the window. Errors of the built-in Signalbox tools count as a cause, but the
// tools have no server page, so they are never the slowest server that the cell links to. A row
// of a deleted server or without a server names nobody.
// Defect: the dashboard blames the wrong server, shows a raw ID, or links to a page that does not
// exist.
// No stronger test covers it: the e2e specs have one server with calls, so any pick is right there.
import { describe, expect, it } from "vitest";
import type { CallSummaryItem } from "@/api/gen/signalbox";
import { kpiCauses } from "./kpi-causes";

/** Builds the totals of one server. */
const item = (serverId: string, calls: number, errors: number, p95Ms: number): CallSummaryItem => ({
  serverId,
  calls,
  errors,
  p95Ms,
  clientId: "",
  clients: 1,
  kind: "",
  name: "",
});

/** Names of the listed servers and of the built-in tools. */
const NAMES = new Map([
  ["a", "Alpha"],
  ["b", "Beta"],
  ["signalbox", "Signalbox tools"],
]);

/** Servers with a page. */
const LISTED = new Set(["a", "b"]);

describe("kpiCauses", () => {
  it("picks by error count and p95, and skips servers without a name or a page", () => {
    const causes = kpiCauses(
      [
        item("deleted", 90, 90, 9000),
        item("", 50, 50, 8000),
        item("a", 100, 2, 700),
        item("b", 3, 3, 40),
        item("signalbox", 10, 5, 5000),
      ],
      NAMES,
      LISTED,
    );
    expect(causes.mostErrors?.serverId).toBe("signalbox");
    expect(causes.slowest?.serverId).toBe("a");
  });

  it("names nobody without errors or calls", () => {
    expect(kpiCauses([item("a", 0, 0, 0)], NAMES, LISTED)).toEqual({
      mostErrors: undefined,
      slowest: undefined,
    });
  });
});
