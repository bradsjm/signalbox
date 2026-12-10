// Contract: `containerUsage` turns the live statistics of a container server into the CPU share of
// the configured CPU limit (`cpuPercent / (cpus × 100)`, default limit 1 CPU) and the memory share
// of the memory limit, with percent and byte texts and the meter tone (warning from 80%, danger
// from 95%), and returns undefined when the live state has no complete statistics.
// Defect: a CPU bar that ignores the configured limit (a 0.5 CPU container at its limit shows
// 50%), a wrong MiB or GiB conversion, a missing warning near the limit, or a bar for a server
// without statistics.
// No stronger test covers it: no other code maps live statistics to the dashboard and inspector
// meters.
import { describe, expect, it } from "vitest";
import type { ServerLive, ServerSpec } from "@/api/gen/signalbox";
import { containerUsage } from "./container-usage";

/** Bytes in one MiB. */
const MIB = 1024 * 1024;

/** Returns a stdio container spec with the given CPU limit, or without a runtime block. */
function spec(cpus?: number): ServerSpec {
  return {
    kind: "container-stdio",
    env: null,
    ...(cpus === undefined
      ? {}
      : {
          runtime: {
            cpus,
            memoryMiB: 512,
            mounts: null,
            network: "network",
            readOnlyRootFs: true,
            keepDefaultCapabilities: false,
          },
        }),
  };
}

/** Returns a Ready live state with the given statistics. */
function live(cpuPercent: number, memoryBytes: number, memoryLimitBytes: number): ServerLive {
  return { id: "s1", state: "Ready", healthy: true, cpuPercent, memoryBytes, memoryLimitBytes };
}

describe("containerUsage", () => {
  it("divides the CPU percent by the configured CPU limit and the memory by its limit", () => {
    expect(containerUsage(spec(0.5), live(40, 256 * MIB, 512 * MIB))).toEqual({
      cpu: { share: 0.8, text: "80%", valueText: "80% of 0.5 CPU", tone: "warning" },
      memory: { share: 0.5, text: "50%", valueText: "256 MiB of 512 MiB", tone: "default" },
    });
    expect(containerUsage(spec(4), live(200, 1536 * MIB, 2048 * MIB))).toEqual({
      cpu: { share: 0.5, text: "50%", valueText: "50% of 4 CPU", tone: "default" },
      memory: { share: 0.75, text: "75%", valueText: "1.5 GiB of 2.0 GiB", tone: "default" },
    });
  });

  it("uses a limit of 1 CPU when the spec has no runtime block", () => {
    expect(containerUsage(spec(), live(25, 100 * MIB, 1024 * MIB))?.cpu).toEqual({
      share: 0.25,
      text: "25%",
      valueText: "25% of 1 CPU",
      tone: "default",
    });
  });

  it("shows one decimal below 10% and the real value above the limit", () => {
    /** Readings of a nearly idle container. */
    const idle = containerUsage(spec(1), live(4.2, 0, 512 * MIB));
    expect([idle?.cpu.text, idle?.memory.text, idle?.memory.valueText]).toEqual([
      "4.2%",
      "0.0%",
      "0 MiB of 512 MiB",
    ]);
    /** Readings of a container whose CPU sample exceeds its limit. */
    const burst = containerUsage(spec(1), live(120, 512 * MIB, 512 * MIB));
    expect([burst?.cpu.text, burst?.cpu.tone, burst?.memory.text, burst?.memory.tone]).toEqual([
      "120%",
      "danger",
      "100%",
      "danger",
    ]);
  });

  it("changes the tone at 80% and 95% of the limit", () => {
    /** Tone of the CPU reading at `percent` of a 1 CPU limit. */
    const tone = (percent: number) => containerUsage(spec(1), live(percent, 0, MIB))?.cpu.tone;
    expect([tone(79.9), tone(80), tone(94.9), tone(95)]).toEqual([
      "default",
      "warning",
      "warning",
      "danger",
    ]);
  });

  it("returns undefined without complete statistics", () => {
    /** Live state of a Ready remote server, which reports no statistics. */
    const remote: ServerLive = { id: "s1", state: "Ready", healthy: true };
    expect(containerUsage(spec(1), undefined)).toBeUndefined();
    expect(containerUsage(spec(1), remote)).toBeUndefined();
    expect(
      containerUsage(spec(1), { ...remote, cpuPercent: 10, memoryBytes: MIB }),
    ).toBeUndefined();
    expect(containerUsage(spec(1), live(10, MIB, 0))).toBeUndefined();
  });
});
