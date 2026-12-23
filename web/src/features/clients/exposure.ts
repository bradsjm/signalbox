import type { ClientBody, Profile } from "@/api/gen/signalbox";

/** Exposure mode that the admin selects for a client. */
export type ExposureMode = NonNullable<ClientBody["exposure"]>;

/** Tool counts, token estimates, and automatic mode that the API reports for a profile. */
export type ExposureEstimate = NonNullable<Profile["exposure"]>;

/** Exposure mode that the gateway applies, after it resolves Automatic. */
export type EffectiveExposure = ExposureEstimate["automatic"];

/** Visible label of each exposure mode. */
export const EXPOSURE_LABELS: Record<ExposureMode, string> = {
  auto: "Automatic",
  direct: "Direct",
  deferred: "Deferred",
};

/** Number of server tools from which Automatic considers Deferred. */
const AUTO_MIN_TOOLS = 30;

/** Direct token estimate from which Automatic considers Deferred. */
const AUTO_MIN_TOKENS = 5_000;

/** Tools that Deferred lists in place of the server tools: `search_tools` and `call_tool`. */
const DEFERRED_GATEWAY_TOOLS = 2;

/**
 * Returns the mode that the gateway applies to a client: the selected mode, or the automatic mode
 * of the profile. It is undefined for Automatic while the profile has no estimate.
 */
export function effectiveExposure(
  mode: ExposureMode,
  estimate: ExposureEstimate | undefined,
): EffectiveExposure | undefined {
  return mode === "auto" ? estimate?.automatic : mode;
}

/** Returns the number of tools that a client sees in its tool list in each mode. */
export function listedTools(estimate: ExposureEstimate): Record<EffectiveExposure, number> {
  return {
    direct: estimate.upstreamTools + estimate.systemTools,
    deferred: DEFERRED_GATEWAY_TOOLS + estimate.systemTools,
  };
}

/** States which condition made the gateway select the automatic mode of a profile. */
export function automaticReason(estimate: ExposureEstimate): string {
  /** Size conditions that the profile meets; one is enough for Deferred. */
  const met = [
    estimate.upstreamTools >= AUTO_MIN_TOOLS ? "30 or more server tools" : "",
    estimate.directTokens >= AUTO_MIN_TOKENS ? "5,000 or more Direct tokens" : "",
  ].filter(Boolean);
  if (estimate.automatic === "deferred") {
    return `The profile has ${met.join(" and ")}.`;
  }
  return met.length === 0
    ? "The profile has fewer than 30 server tools and fewer than 5,000 Direct tokens."
    : "Deferred saves fewer than 2,000 tokens.";
}
