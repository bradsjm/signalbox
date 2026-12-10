import { type ReactNode, useState } from "react";
import { type Server, useGetCallStats, useGetSettings } from "@/api/gen/signalbox";
import { LazyCallsChart, type StatsWindow, WindowSelect } from "@/components/calls-chart-lazy";
import { RelativeTime } from "@/components/relative-time";
import { StatePill } from "@/components/state-pill";
import { kindLabel } from "@/features/wizard/server-form";
import { stateDisplay } from "@/lib/state-display";
import { cn } from "@/lib/utils";
import type { ServerTabProps } from "./server-tab-props";
import { SignInAction, usesOAuth } from "./sign-in";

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
        <h3 id="server-calls-heading" className="sb-heading">
          Calls
        </h3>
        <div className="ml-auto">
          <WindowSelect value={window} onChange={setWindow} />
        </div>
      </div>
      <LazyCallsChart query={stats} />
    </section>
  );
}

/**
 * Overview tab: the reason of a server that is not ready, "Sign in" for an OAuth server that
 * needs it, the connection facts, the container limits of a local server, and the call charts.
 */
export function OverviewTab({ server }: ServerTabProps) {
  /** Server status. */
  const status = server.status;
  /** Settings that hold the default call timeout. */
  const settings = useGetSettings();
  /** True for a remote server, which has no container. */
  const remote = server.spec.kind === "remote";
  /** True when the state is an error, so the reason uses the danger tone instead of the warning tone. */
  const danger = stateDisplay(status.state, status.healthy).tone === "danger";
  /** Call timeout as text: the server value, or the default with its current value when unset. */
  const callTimeoutText =
    server.callTimeoutMs > 0
      ? `${server.callTimeoutMs / 1000} s`
      : settings.data
        ? `Default (${settings.data.defaultCallTimeoutMs / 1000} s)`
        : "Default";
  /** Container limits; a remote server has none. */
  const runtime = server.spec.runtime;
  /** Label and value of each fact row; rows that do not apply to the kind are left out. */
  const rows: [string, ReactNode][] = [
    ["State", <StatePill key="state" state={status.state} healthy={status.healthy} />],
    ["Last change", <RelativeTime key="change" iso={status.changedAt} />],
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
      remote ? "URL" : "Image or package",
      <code key="src" className="font-mono text-xs break-all">
        {sourceOf(server)}
      </code>,
    ],
    ...(remote
      ? []
      : ([
          [
            "Container name",
            status.containerName ? (
              <code key="cn" className="font-mono text-xs break-all">
                {status.containerName}
              </code>
            ) : (
              "-"
            ),
          ],
          ["CPU limit", runtime ? `${runtime.cpus} CPU` : "-"],
          ["Memory limit", runtime ? `${runtime.memoryMiB} MiB` : "-"],
        ] satisfies [string, ReactNode][])),
    ["Call timeout", callTimeoutText],
  ];
  return (
    <div className="grid gap-8">
      <section className="grid max-w-3xl gap-4" aria-labelledby="overview-heading">
        <h2 id="overview-heading" className="sr-only">
          Overview
        </h2>
        {status.state !== "Ready" && status.reason ? (
          <div className="grid gap-1.5">
            <h3 className="sb-heading">Reason</h3>
            <pre
              className={cn(
                "m-0 max-h-64 overflow-auto rounded-lg border p-3 font-mono text-xs whitespace-pre-wrap break-words",
                danger
                  ? "border-[color-mix(in_oklab,var(--destructive)_30%,transparent)] bg-[color-mix(in_oklab,var(--destructive)_9%,var(--card))] text-destructive"
                  : "border-[color-mix(in_oklab,var(--warning)_30%,transparent)] bg-[color-mix(in_oklab,var(--warning)_9%,var(--card))] text-warning",
              )}
            >
              {status.reason}
            </pre>
          </div>
        ) : null}
        {/* Outside the reason block, so the sign-in dialog stays open while the server restarts. */}
        {usesOAuth(server) ? <SignInAction server={server} /> : null}
        <dl className="sb-inset-group m-0">
          {rows.map(([label, value]) => (
            <div
              key={label}
              className="sb-inset-row grid grid-cols-[minmax(7rem,11rem)_1fr] items-center gap-4 px-4 py-2.5"
            >
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="m-0 min-w-0">{value}</dd>
            </div>
          ))}
        </dl>
      </section>
      <CallsSection server={server} />
    </div>
  );
}
