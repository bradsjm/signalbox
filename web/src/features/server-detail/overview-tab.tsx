import { type ReactNode, useState } from "react";
import { type Server, useGetCallStats, useGetSettings } from "@/api/gen/signalbox";
import { BANNER_TITLE, bannerClass } from "@/components/banner";
import { LazyCallsChart, type StatsWindow, WindowSelect } from "@/components/calls-chart-lazy";
import { FactGrid } from "@/components/fact-grid";
import { RelativeTime } from "@/components/relative-time";
import { SecretLink } from "@/features/servers/secret-link";
import { kindLabel } from "@/features/wizard/server-form";
import { needsAttention, stateDisplay } from "@/lib/state-display";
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

/** Title of the status block for each state that needs the admin. */
const STATUS_TITLES: Record<string, string> = {
  NeedsAuth: "Authentication required",
  NeedsConfig: "Configuration required",
  Failed: "Server failed",
  Ready: "Health check failed",
};

/**
 * Status block of a server that needs the admin or reports a reason: the problem, its reason, and
 * the action that fixes it. For an OAuth server the block stays mounted without its look in every
 * state, so the sign-in dialog stays open while the server restarts.
 */
function StatusBlock({ server }: ServerTabProps) {
  /** Server status. */
  const status = server.status;
  /** True when the block shows. */
  const shown = needsAttention(server) || (status.state !== "Ready" && status.reason !== "");
  /** True when an OAuth sign-in is the fix; the title and the button then say all of the reason. */
  const signIn = usesOAuth(server) && status.state === "NeedsAuth";
  if (!shown && !usesOAuth(server)) {
    return null;
  }
  /** Label and tone of the state. */
  const display = stateDisplay(status.state, status.healthy);
  /** Tone of the banner: a failure is red, and every other state is amber. */
  const tone = display.tone === "danger" ? "fail" : "caution";
  return (
    <div
      className={
        shown
          ? bannerClass(tone, "flex flex-wrap items-center gap-x-4 gap-y-2.5 px-4 py-3")
          : "contents"
      }
      data-testid={shown ? "server-status-block" : undefined}
    >
      {shown ? (
        <div className="grid min-w-0 flex-1 basis-64 gap-1">
          <h3 className={cn("text-sm font-medium", BANNER_TITLE[tone])}>
            {STATUS_TITLES[status.state] ?? display.label}
          </h3>
          {status.reason && !signIn ? (
            <pre className="m-0 max-h-64 overflow-auto font-mono text-xs whitespace-pre-wrap break-words">
              {status.reason}
            </pre>
          ) : null}
          <p className="text-ink-2">
            Started <RelativeTime iso={status.changedAt} />
          </p>
        </div>
      ) : null}
      {usesOAuth(server) ? <SignInAction server={server} /> : null}
      {shown ? <SecretLink server={server} /> : null}
    </div>
  );
}

/**
 * Overview tab: the status block of a server that needs the admin, the call charts, then the
 * connection facts and the container limits of a local server. The page header shows the state.
 */
export function OverviewTab({ server }: ServerTabProps) {
  /** Server status. */
  const status = server.status;
  /** Settings that hold the default call timeout. */
  const settings = useGetSettings();
  /** True for a remote server, which has no container. */
  const remote = server.spec.kind === "remote";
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
    ["Kind", kindLabel(server.spec)],
    [
      remote ? "URL" : "Image or package",
      <code key="src" className="font-mono text-xs">
        {sourceOf(server)}
      </code>,
    ],
    [
      "Protocol",
      status.protocolVersion ? `${status.protocolVersion} (${status.era})` : status.era || "-",
    ],
    [
      "Server info",
      server.capabilities.serverInfo.name
        ? `${server.capabilities.serverInfo.title || server.capabilities.serverInfo.name} ${server.capabilities.serverInfo.version}`
        : "-",
    ],
    ["Last change", <RelativeTime key="change" iso={status.changedAt} />],
    ["Call timeout", callTimeoutText],
    ...(remote
      ? []
      : ([
          [
            "Container name",
            status.containerName ? (
              <code key="cn" className="font-mono text-xs">
                {status.containerName}
              </code>
            ) : (
              "-"
            ),
          ],
          ["CPU limit", runtime ? `${runtime.cpus} CPU` : "-"],
          ["Memory limit", runtime ? `${runtime.memoryMiB} MiB` : "-"],
        ] satisfies [string, ReactNode][])),
  ];
  return (
    <div className="grid grid-cols-1 gap-6">
      <h2 className="sr-only">Overview</h2>
      <StatusBlock server={server} />
      <CallsSection server={server} />
      <section className="grid grid-cols-1 gap-3" aria-labelledby="server-details-heading">
        <h3 id="server-details-heading" className="sb-heading">
          Details
        </h3>
        <FactGrid rows={rows} />
      </section>
    </div>
  );
}
