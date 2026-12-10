import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { CheckCircle2, Circle } from "lucide-react";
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
import { ANONYMOUS_CLIENT_ID, visibleClients } from "@/features/clients/visible-clients";
import { ActiveRoutesCard } from "@/features/dashboard/active-routes-card";
import { AttentionStrip } from "@/features/dashboard/attention-strip";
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

/** One first-run checklist item. */
type ChecklistItem = {
  /** Item label. */
  label: string;
  /** True when the step is complete. */
  done: boolean;
  /** Page that completes the step. */
  to: "/servers" | "/clients";
  /** True when the link opens the create dialog of the page. */
  add: boolean;
};

/**
 * Triage-first Dashboard: attention list, health strip, server fleet and recent calls, then active
 * routes and top tools.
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
  /** True when the live stream reports an active or idle client. */
  const liveConnected = useLive((state) =>
    Object.values(state.clients).some((client) => client.presence !== "offline"),
  );
  /** Clients visible under the current authentication mode. */
  const shown = useMemo(
    () => visibleClients(clients.data ?? [], settings.data?.clientAuthMode),
    [clients.data, settings.data],
  );
  /** First-run checklist once both lists have loaded. */
  const items: ChecklistItem[] | undefined =
    servers.data && clients.data
      ? [
          { label: "Add a server", done: servers.data.length > 0, to: "/servers", add: true },
          {
            label: "Create a client",
            done: clients.data.some((client) => client.id !== ANONYMOUS_CLIENT_ID),
            to: "/clients",
            add: true,
          },
          {
            label: "Connect your client",
            done: liveConnected || clients.data.some((client) => client.lastSeenAt),
            to: "/clients",
            add: false,
          },
        ]
      : undefined;
  /** Required queries for the main dashboard surfaces. */
  const required = [servers, clients, settings];
  /** True when any required query failed. */
  const failed = required.some((query) => query.isError);

  return (
    <div className="grid grid-cols-1 gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="sb-title text-foreground">Dashboard</h1>
        <SegmentedControl
          aria-label="Window"
          options={WINDOWS}
          value={window}
          onValueChange={(value) => void navigate({ search: { window: value }, replace: true })}
        />
      </div>

      {items === undefined ? (
        failed ? null : (
          <Skeleton className="h-28 max-w-md" />
        )
      ) : items.every((item) => item.done) ? null : (
        <section aria-labelledby="onboarding-heading" className="sb-surface max-w-md p-4">
          <h2 id="onboarding-heading" className="sb-heading mb-2.5 text-foreground">
            Get started
          </h2>
          <ol className="grid gap-2">
            {items.map((item) => (
              <li key={item.label} className="flex items-center gap-2.5 text-sm">
                {item.done ? (
                  <CheckCircle2 className="size-4 shrink-0 text-success" aria-hidden="true" />
                ) : (
                  <Circle className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                )}
                <Link
                  to={item.to}
                  search={item.add ? { add: true } : {}}
                  className="font-medium text-link hover:underline"
                >
                  {item.label}
                </Link>
                {item.done ? (
                  <span className="ml-auto text-xs text-muted-foreground">Done</span>
                ) : null}
              </li>
            ))}
          </ol>
        </section>
      )}

      {servers.data && clients.data && settings.data ? (
        <>
          <AttentionStrip servers={servers.data} settings={settings.data} docker={docker.data} />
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
      ) : failed ? (
        <LoadError queries={required} />
      ) : (
        <Skeleton className="h-64" />
      )}
    </div>
  );
}
