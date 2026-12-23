import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useMemo } from "react";
import {
  type GetCallSummaryWindow,
  getGetSettingsQueryOptions,
  getListClientsQueryOptions,
  getListServersQueryOptions,
  useGetDockerStatus,
  useGetSettings,
  useListClients,
  useListServers,
} from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { visibleClients } from "@/features/clients/visible-clients";
import { ActiveRoutesCard } from "@/features/dashboard/active-routes-card";
import { AttentionStrip } from "@/features/dashboard/attention-strip";
import { FirstRun, firstRunDone } from "@/features/dashboard/first-run";
import { KpiCards } from "@/features/dashboard/kpi-cards";
import { RecentCallsCard } from "@/features/dashboard/recent-calls-card";
import { ServerHealth } from "@/features/dashboard/server-health";
import { TopToolsCard } from "@/features/dashboard/top-tools-card";
import { useLive } from "@/live/live-store";
import { oneOf, optional } from "@/routes/-search";

/** Time window options for the dashboard segmented control. */
const WINDOWS: SegmentedOption<GetCallSummaryWindow>[] = [
  { value: "1h", label: "1h" },
  { value: "24h", label: "24h" },
  { value: "7d", label: "7d" },
];

/** Dashboard route; the search parameter `window` sets the window of the totals. */
export const Route = createFileRoute("/_app/")({
  /** Search parameter `window` defaults to one hour when absent. */
  validateSearch: (search: Record<string, unknown>) =>
    optional({ window: oneOf(search.window, ["1h", "24h", "7d"]) }),
  /**
   * Starts the lists that the dashboard needs, so they load with the route code.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context }) => {
    void Promise.all([
      context.queryClient.prefetchQuery(getListServersQueryOptions()),
      context.queryClient.prefetchQuery(getListClientsQueryOptions()),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]);
  },
  /** Renders the dashboard. */
  component: Dashboard,
});

/**
 * Triage-first Dashboard: attention list, health strip, server fleet and recent calls, then active
 * routes and top tools. The first-run steps take the place of the empty panels until a client has
 * sent a request.
 */
function Dashboard() {
  /** Window of the totals. */
  const window = Route.useSearch().window ?? "1h";
  /** Navigation function that updates the window search parameter. */
  const navigate = useNavigate({ from: Route.fullPath });
  /** Servers list. */
  const servers = useListServers();
  /** Clients list. */
  const clients = useListClients();
  /** Settings; controls anonymous client visibility and auth warning. */
  const settings = useGetSettings();
  /** Docker status for the runtime disconnect banner. */
  const docker = useGetDockerStatus();
  /** Clients visible under the current authentication mode. */
  const shown = useMemo(
    () => visibleClients(clients.data ?? [], settings.data?.clientAuthMode),
    [clients.data, settings.data],
  );
  /**
   * True after a listed client sent a request. The live state is newer than the list, and it can
   * still hold a deleted client, so only listed clients count.
   */
  const connected = useLive((state) =>
    shown.some(
      (client) =>
        client.lastSeenAt || (state.clients[client.id]?.presence ?? "offline") !== "offline",
    ),
  );
  /** Inputs of the first-run steps. */
  const setup = {
    servers: servers.data ?? [],
    clients: shown,
    connected,
  };
  /** True when the lists have loaded and a first-run step is open. */
  const firstRun = Boolean(servers.data && clients.data && settings.data && !firstRunDone(setup));
  /** Required queries for the main dashboard surfaces. */
  const required = [servers, clients, settings];
  /** True when any required query failed. */
  const failed = required.some((query) => query.isError);

  return (
    <div className="grid grid-cols-1 gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="sb-title text-foreground">Dashboard</h1>
        {/* The first-run steps have no figures, so the window has no effect there. */}
        {firstRun ? null : (
          <SegmentedControl
            aria-label="Window"
            options={WINDOWS}
            value={window}
            onValueChange={(value) => void navigate({ search: { window: value }, replace: true })}
          />
        )}
      </div>

      {servers.data && clients.data && settings.data ? (
        <>
          <AttentionStrip servers={servers.data} settings={settings.data} docker={docker.data} />
          {firstRun ? (
            <FirstRun {...setup} />
          ) : (
            <>
              <KpiCards servers={servers.data} clients={shown} window={window} />
              <div className="grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1.45fr)_minmax(0,1fr)]">
                <ServerHealth servers={servers.data} window={window} />
                <RecentCallsCard clients={shown} />
              </div>
              <div className="grid grid-cols-1 gap-4 lg:grid-cols-2 lg:items-start">
                <ActiveRoutesCard clients={shown} servers={servers.data} />
                <TopToolsCard window={window} />
              </div>
            </>
          )}
        </>
      ) : failed ? (
        <LoadError queries={required} />
      ) : (
        <Skeleton className="h-64" />
      )}
    </div>
  );
}
