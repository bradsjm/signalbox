import { useState } from "react";
import { type Server, useGetCallStats, useGetSettings } from "@/api/gen/signalbox";
import { CallsChart, type StatsWindow, WindowSelect } from "@/components/calls-chart";
import { StatePill } from "@/components/state-pill";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { kindLabel } from "@/features/wizard/server-form";
import { formatRelative } from "@/lib/format";
import type { ServerTabProps } from "./server-tab-props";

/** Returns the image reference or the URL of a server, or "-" when the spec has none. */
function sourceOf(server: Server): string {
  return (
    server.spec.container?.image ?? server.spec.package?.name ?? server.spec.remote?.url ?? "-"
  );
}

/** Calls section: a window select and the call charts of one server. */
function CallsSection({ server }: ServerTabProps) {
  /** Window of the statistics. */
  const [window, setWindow] = useState<StatsWindow>("24h");
  /** Call statistics of the server in the window. */
  const stats = useGetCallStats({ window, serverId: server.id });
  return (
    <section className="grid gap-3" aria-labelledby="server-calls-heading">
      <div className="flex items-center gap-3">
        <h2 id="server-calls-heading" className="text-lg font-medium">
          Calls
        </h2>
        <div className="ml-auto">
          <WindowSelect value={window} onChange={setWindow} />
        </div>
      </div>
      <CallsChart query={stats} />
    </section>
  );
}

/** Overview tab: state, last change, failure reason, connection facts, resource limits, and the call charts. */
export function OverviewTab({ server }: ServerTabProps) {
  /** Server status. */
  const status = server.status;
  /** Settings that hold the default call timeout. */
  const settings = useGetSettings();
  /** Call timeout as text: the server value, or the default with its current value when unset. */
  const callTimeoutText =
    server.callTimeoutMs > 0
      ? `${server.callTimeoutMs / 1000} s`
      : settings.data
        ? `Default (${settings.data.defaultCallTimeoutMs / 1000} s)`
        : "Default";
  /** Container limits, absent for a remote server. */
  const runtime = server.spec.runtime;
  /** Label and value of each fact row. */
  const rows: [string, React.ReactNode][] = [
    ["State", <StatePill key="state" state={status.state} healthy={status.healthy} />],
    [
      "Last change",
      <Tooltip key="change">
        <TooltipTrigger
          render={
            /* The tooltip trigger takes keyboard focus so the absolute time is reachable. */
            /* biome-ignore lint/a11y/noNoninteractiveTabindex: tooltip trigger must be keyboard reachable */
            <time dateTime={status.changedAt} tabIndex={0} className="tabular-nums" />
          }
        >
          {formatRelative(status.changedAt)}
        </TooltipTrigger>
        <TooltipContent>{new Date(status.changedAt).toLocaleString()}</TooltipContent>
      </Tooltip>,
    ],
    ["Era", status.era || "-"],
    ["Protocol version", status.protocolVersion || "-"],
    [
      "Server info",
      server.capabilities.serverInfo.name
        ? `${server.capabilities.serverInfo.title || server.capabilities.serverInfo.name} ${server.capabilities.serverInfo.version}`
        : "-",
    ],
    ["Kind", kindLabel(server.spec)],
    [
      server.spec.kind === "remote" ? "URL" : "Image or package",
      <code key="src" className="font-mono">
        {sourceOf(server)}
      </code>,
    ],
    [
      "Container name",
      status.containerName ? (
        <code key="cn" className="font-mono">
          {status.containerName}
        </code>
      ) : (
        "-"
      ),
    ],
    ["CPU limit", runtime ? `${runtime.cpus} CPU` : "-"],
    ["Memory limit", runtime ? `${runtime.memoryMiB} MiB` : "-"],
    ["Call timeout", callTimeoutText],
  ];
  return (
    <div className="grid gap-8">
      <section className="grid max-w-3xl gap-4" aria-labelledby="overview-heading">
        <h2 id="overview-heading" className="text-lg font-medium">
          Overview
        </h2>
        {status.state !== "Ready" && status.reason ? (
          <div className="grid gap-1">
            <h3 className="text-sm font-medium">Last failure reason</h3>
            <pre className="max-h-64 overflow-auto rounded-md bg-muted p-3 font-mono text-xs whitespace-pre-wrap">
              {status.reason}
            </pre>
          </div>
        ) : null}
        <dl className="grid grid-cols-[max-content_1fr] items-center gap-x-8 gap-y-2">
          {rows.map(([label, value]) => (
            <div key={label} className="contents">
              <dt className="text-muted-foreground">{label}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
      </section>
      <CallsSection server={server} />
    </div>
  );
}
