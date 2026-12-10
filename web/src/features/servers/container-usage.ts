import type { ServerLive, ServerSpec } from "@/api/gen/signalbox";
import type { MeterTone } from "@/components/ui/meter";

/** CPU limit of a container whose spec has no runtime block, as the API default sets it. */
const DEFAULT_CPUS = 1;

/** Bytes in one MiB. */
const MIB = 1024 * 1024;

/** One resource reading of a container, ready for a meter and its text. */
export type UsageReading = {
  /** Share of the limit in use: 0 is idle, 1 is at the limit; a CPU burst can exceed 1. */
  share: number;
  /** Short value for a table cell, the share of the limit as a percent, for example `42%`. */
  text: string;
  /** Full value for the inspector and the meter's `aria-valuetext`, for example `42% of 1 CPU`. */
  valueText: string;
  /** Meter tone: warning from 80% of the limit, danger from 95%. */
  tone: MeterTone;
};

/** CPU and memory readings of one container server. */
export type ContainerUsage = {
  /** CPU in use as a share of the configured CPU limit. */
  cpu: UsageReading;
  /** Memory in use as a share of the container memory limit. */
  memory: UsageReading;
};

/** Formats a share as a percent: one decimal below 10%, whole numbers from 10% up. */
function percentText(share: number): string {
  /** Share in percent. */
  const percent = share * 100;
  return percent < 10 ? `${percent.toFixed(1)}%` : `${Math.round(percent)}%`;
}

/** Formats a byte count in MiB, or in GiB with one decimal from 1024 MiB up. */
function bytesText(bytes: number): string {
  /** Byte count in MiB. */
  const mib = bytes / MIB;
  return mib >= 1024 ? `${(mib / 1024).toFixed(1)} GiB` : `${Math.round(mib)} MiB`;
}

/** Returns the meter tone of a share of a limit. */
function toneOf(share: number): MeterTone {
  if (share >= 0.95) {
    return "danger";
  }
  return share >= 0.8 ? "warning" : "default";
}

/**
 * Returns the CPU and memory readings of a container server from its live statistics, or
 * undefined when the live state has none (a remote server, a container before its second sample,
 * or a server that is not Ready). CPU is `cpuPercent / (cpus × 100)`, where `cpuPercent` counts
 * 100 for one full CPU and `cpus` is the configured limit; memory is `memoryBytes / memoryLimitBytes`.
 */
export function containerUsage(
  spec: ServerSpec,
  live: ServerLive | undefined,
): ContainerUsage | undefined {
  if (
    live?.cpuPercent === undefined ||
    live.memoryBytes === undefined ||
    live.memoryLimitBytes === undefined ||
    live.memoryLimitBytes <= 0
  ) {
    return undefined;
  }
  /** Configured CPU limit of the container. */
  const cpus = spec.runtime?.cpus ?? DEFAULT_CPUS;
  /** CPU share of the limit. */
  const cpuShare = live.cpuPercent / (cpus * 100);
  /** Memory share of the limit. */
  const memoryShare = live.memoryBytes / live.memoryLimitBytes;
  return {
    cpu: {
      share: cpuShare,
      text: percentText(cpuShare),
      valueText: `${percentText(cpuShare)} of ${cpus} CPU`,
      tone: toneOf(cpuShare),
    },
    memory: {
      share: memoryShare,
      text: percentText(memoryShare),
      valueText: `${bytesText(live.memoryBytes)} of ${bytesText(live.memoryLimitBytes)}`,
      tone: toneOf(memoryShare),
    },
  };
}
