// Contract: `stateDisplay` maps each of the 8 supervisor states to the label, icon, and tone of the
// TDS 6.2 state table, and adds the amber "Unhealthy" badge only for `Ready` with `healthy` false.
// Defect: a wrong tone or icon shows a failed server as healthy, and a missing badge hides a failing
// health check on the Servers grid and the server header.
// No stronger test covers it: no other code maps states to display values.
// Contract: `needsAttention` is true only for an enabled server that failed, needs auth or config,
// or is `Ready` and unhealthy. Defect: the sidebar badge, dashboard strip, palette, and Servers
// filter count different servers, or a stopped server raises an alert.
import { describe, expect, it } from "vitest";
import { needsAttention, stateDisplay } from "./state-display";

describe("stateDisplay", () => {
  it("returns the TDS 6.2 label, icon, and tone for every state", () => {
    expect(stateDisplay("Ready", true)).toEqual({
      label: "Ready",
      icon: "circle-check",
      tone: "success",
      spin: false,
    });
    expect(stateDisplay("Starting", false)).toEqual({
      label: "Starting",
      icon: "loader",
      tone: "info",
      spin: true,
    });
    expect(stateDisplay("Connecting", false)).toEqual({
      label: "Connecting",
      icon: "loader",
      tone: "info",
      spin: true,
    });
    expect(stateDisplay("NeedsConfig", false)).toEqual({
      label: "Needs config",
      icon: "key-round",
      tone: "warning",
      spin: false,
    });
    expect(stateDisplay("NeedsAuth", false)).toEqual({
      label: "Needs auth",
      icon: "log-in",
      tone: "warning",
      spin: false,
    });
    expect(stateDisplay("Failed", false)).toEqual({
      label: "Failed",
      icon: "circle-x",
      tone: "danger",
      spin: false,
    });
    expect(stateDisplay("Disabled", false)).toEqual({
      label: "Disabled",
      icon: "circle-pause",
      tone: "neutral",
      spin: false,
    });
    expect(stateDisplay("Stopping", false)).toEqual({
      label: "Stopping",
      icon: "circle-pause",
      tone: "neutral",
      spin: false,
    });
  });

  it("adds the amber Unhealthy badge only to Ready with healthy false", () => {
    expect(stateDisplay("Ready", false)).toEqual({
      label: "Ready",
      icon: "circle-check",
      tone: "success",
      spin: false,
      badge: { label: "Unhealthy", icon: "triangle-alert", tone: "warning" },
    });
    expect(stateDisplay("Failed", false).badge).toBeUndefined();
  });
});

describe("needsAttention", () => {
  it("flags enabled servers that need the admin and nothing else", () => {
    /** Builds the fields that the rule reads. */
    const server = (state: string, healthy: boolean, enabled = true) => ({
      enabled,
      status: { state, healthy },
    });
    expect(needsAttention(server("Failed", false))).toBe(true);
    expect(needsAttention(server("NeedsAuth", false))).toBe(true);
    expect(needsAttention(server("NeedsConfig", false))).toBe(true);
    expect(needsAttention(server("Ready", false))).toBe(true);
    expect(needsAttention(server("Ready", true))).toBe(false);
    expect(needsAttention(server("Starting", false))).toBe(false);
    expect(needsAttention(server("Disabled", false))).toBe(false);
    expect(needsAttention(server("Failed", false, false))).toBe(false);
  });
});
