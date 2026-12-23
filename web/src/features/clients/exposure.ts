import type { ClientBody, Profile } from "@/api/gen/signalbox";

/** Exposure mode that the admin selects for a client. */
export type ExposureMode = NonNullable<ClientBody["exposure"]>;

/** Tool counts, token estimates, and automatic mode that the API reports for a profile. */
export type ExposureEstimate = NonNullable<Profile["exposure"]>;

/** Estimate of a profile for one client, after `clientEstimate` applies its always-direct tools. */
export type ClientEstimate = ExposureEstimate & {
  /** Number of always-direct tools that the profile exposes; the others are inactive. */
  activePins: number;
};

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

/** Token savings from which Automatic selects Deferred. */
const AUTO_MIN_SAVINGS = 2_000;

/** Tools that Deferred lists in place of the server tools: `search_tools` and `call_tool`. */
const DEFERRED_GATEWAY_TOOLS = 2;

/** Returns true when the profile exposes the tool; tool names can match `Object.prototype` keys. */
export function isExposed(estimate: ExposureEstimate, name: string): boolean {
  return Object.hasOwn(estimate.toolBytes, name);
}

/**
 * Returns the estimate of a profile for a client with the given always-direct tools. Deferred also
 * lists the tools that the profile exposes, so its token estimate and the automatic mode change.
 * The gateway makes the same calculation. Without such a tool, the API values stay unchanged.
 */
export function clientEstimate(
  estimate: ExposureEstimate | undefined,
  pinnedTools: string[],
): ClientEstimate | undefined {
  if (!estimate) {
    return undefined;
  }
  /** Always-direct tools that the profile exposes. */
  const active = pinnedTools.filter((name) => isExposed(estimate, name));
  if (active.length === 0) {
    return { ...estimate, activePins: 0 };
  }
  /** Definition bytes of the Deferred list; the sum is rounded once, as in the gateway. */
  const bytes = active.reduce(
    (sum, name) => sum + (estimate.toolBytes[name] ?? 0),
    estimate.deferredBytes,
  );
  /** Token estimate of the Deferred list. */
  const deferredTokens = Math.ceil(bytes / 4);
  /** True when the profile meets a size condition; the always-direct tools do not change it. */
  const large =
    estimate.upstreamTools >= AUTO_MIN_TOOLS || estimate.directTokens >= AUTO_MIN_TOKENS;
  return {
    ...estimate,
    activePins: active.length,
    deferredTokens,
    automatic:
      large && estimate.directTokens - deferredTokens >= AUTO_MIN_SAVINGS ? "deferred" : "direct",
  };
}

/**
 * Returns the mode that the gateway applies to a client: the selected mode, or the automatic mode
 * of its estimate. It is undefined for Automatic while the profile has no estimate.
 */
export function effectiveExposure(
  mode: ExposureMode,
  estimate: ClientEstimate | undefined,
): EffectiveExposure | undefined {
  return mode === "auto" ? estimate?.automatic : mode;
}

/** Returns the number of tools that a client sees in its tool list in each mode. */
export function listedTools(estimate: ClientEstimate): Record<EffectiveExposure, number> {
  return {
    direct: estimate.upstreamTools + estimate.systemTools,
    deferred: DEFERRED_GATEWAY_TOOLS + estimate.systemTools + estimate.activePins,
  };
}

/** States which condition made the gateway select the automatic mode of a client. */
export function automaticReason(estimate: ClientEstimate): string {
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
