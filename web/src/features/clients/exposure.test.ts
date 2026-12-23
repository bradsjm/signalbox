/**
 * Contract: `clientEstimate` makes the same calculation as the gateway for the always-direct tools
 * of a client: the exposed ones add their definition bytes to Deferred, the sum is rounded once,
 * and Automatic keeps its size conditions and its minimum savings of 2,000 tokens (TDS 5.5.1).
 * Defect: a rounding per tool, a changed threshold, or a counted unavailable tool shows a mode in
 * the client list and the form that differs from the mode that the gateway applies.
 * No stronger test exists: the Go tests cover the gateway, not this copy of the calculation.
 */
import { describe, expect, it } from "vitest";
import { clientEstimate, type ExposureEstimate, listedTools } from "./exposure";

/** Estimate of a profile at the size limit that saves 2,001 tokens without always-direct tools. */
const estimate = (over: Partial<ExposureEstimate> = {}): ExposureEstimate => ({
  automatic: "deferred",
  directTokens: 3_001,
  deferredTokens: 1_000,
  deferredBytes: 3_998,
  upstreamTools: 30,
  systemTools: 1,
  toolBytes: { a: 1, b: 1, c: 4, d: 1 },
  ...over,
});

describe("clientEstimate", () => {
  it.each([
    // 3,998 + 1 + 1 bytes are 1,000 tokens; a rounding per tool gives 1,002.
    ["rounds the sum once", ["a", "b"], {}, 1_000, "deferred", 5],
    ["keeps Deferred at 2,000 saved tokens", ["a", "c"], {}, 1_001, "deferred", 5],
    ["selects Direct below 2,000 saved tokens", ["a", "b", "c", "d"], {}, 1_002, "direct", 7],
    ["requires a size condition", ["a"], { upstreamTools: 29 }, 1_000, "direct", 4],
    [
      "accepts the token condition alone",
      ["a"],
      { upstreamTools: 29, directTokens: 5_000 },
      1_000,
      "deferred",
      4,
    ],
  ] as const)("%s", (_, pins, over, tokens, automatic, deferredList) => {
    const result = clientEstimate(estimate(over), [...pins]);
    expect(result?.deferredTokens).toBe(tokens);
    expect(result?.automatic).toBe(automatic);
    expect(result && listedTools(result).deferred).toBe(deferredList);
  });

  it("ignores unavailable tools, also when a name is a key of Object.prototype", () => {
    // The API values contradict the byte count here, so a new calculation would show.
    const api = estimate({ automatic: "direct", deferredTokens: 7 });
    for (const pins of [[], ["gone", "constructor"]]) {
      const result = clientEstimate(api, pins);
      expect(result).toMatchObject({ automatic: "direct", deferredTokens: 7 });
      expect(result && listedTools(result).deferred).toBe(3);
    }
    expect(clientEstimate(estimate(), ["a", "constructor"])?.deferredTokens).toBe(1_000);
  });
});
