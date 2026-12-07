import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { CheckCircle2, Circle } from "lucide-react";
import { useMemo } from "react";
import { z } from "zod";
import {
  type GetCallSummaryWindow,
  useGetSettings,
  useListClients,
  useListProfiles,
  useListServers,
} from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { ANONYMOUS_CLIENT_ID, visibleClients } from "@/features/clients/visible-clients";
import { KpiCards } from "@/features/dashboard/kpi-cards";
import { LiveTopologyCard } from "@/features/dashboard/live-topology-card";
import { RecentCallsCard } from "@/features/dashboard/recent-calls-card";
import { ServerHealth } from "@/features/dashboard/server-health";
import { TopToolsCard } from "@/features/dashboard/top-tools-card";
import { useLive } from "@/live/live-store";

/** Windows that the Window select offers, with their labels. */
const WINDOWS: { value: GetCallSummaryWindow; label: string }[] = [
  { value: "1h", label: "1 h" },
  { value: "24h", label: "24 h" },
  { value: "7d", label: "7 days" },
];

/** Dashboard route; the search parameter `window` sets the window of the totals. */
export const Route = createFileRoute("/_app/")({
  /** Search parameter `window` means one hour when it is missing, so a plain link keeps a clean URL. */
  validateSearch: z.object({
    window: z.enum(["1h", "24h", "7d"]).optional().catch(undefined),
  }),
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
};

/** Dashboard page: the first-run checklist, KPI cards, live topology, recent calls, top tools, and server health. */
function Dashboard() {
  /** Window of the totals. */
  const window = Route.useSearch().window ?? "1h";
  /** Navigation function that changes the window. */
  const navigate = useNavigate({ from: Route.fullPath });
  /** Servers, used for the checklist and the cards. */
  const servers = useListServers();
  /** Clients, used for the checklist and the cards. */
  const clients = useListClients();
  /** Profiles, for the routes of the topology card. */
  const profiles = useListProfiles();
  /** Settings; the anonymous client shows only in auth mode `none`. */
  const settings = useGetSettings();
  /** True when the live stream reports a client that is not offline, before REST has its last seen time. */
  const liveConnected = useLive((state) =>
    Object.values(state.clients).some((client) => client.presence !== "offline"),
  );
  /** Clients that the UI shows. */
  const shown = useMemo(
    () => visibleClients(clients.data ?? [], settings.data?.clientAuthMode),
    [clients.data, settings.data],
  );
  /** Checklist items once both lists loaded. */
  const items: ChecklistItem[] | undefined =
    servers.data && clients.data
      ? [
          { label: "Add a server", done: servers.data.length > 0, to: "/servers" },
          {
            label: "Create a client",
            done: clients.data.some((client) => client.id !== ANONYMOUS_CLIENT_ID),
            to: "/clients",
          },
          {
            label: "Connect your client",
            done: liveConnected || clients.data.some((client) => client.lastSeenAt),
            to: "/clients",
          },
        ]
      : undefined;
  /** Queries that the cards need; the load error below the checklist covers all of them. */
  const required = [servers, clients, profiles, settings];
  /** True when a query of the dashboard failed. */
  const failed = required.some((query) => query.isError);
  return (
    <div className="grid gap-6">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">Dashboard</h1>
        <Select
          value={window}
          onValueChange={(value) =>
            void navigate({ search: { window: value as GetCallSummaryWindow } })
          }
        >
          <SelectTrigger aria-label="Window" className="ml-auto w-28">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {WINDOWS.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {items === undefined ? (
        failed ? null : (
          <Skeleton className="h-32 max-w-md" />
        )
      ) : items.every((item) => item.done) ? null : (
        <Card className="max-w-md">
          <CardHeader>
            <h2 className="font-medium">Get started</h2>
          </CardHeader>
          <CardContent>
            <ol className="grid gap-2">
              {items.map((item) => (
                <li key={item.label} className="flex items-center gap-2">
                  {item.done ? (
                    <CheckCircle2 className="size-4 text-success" aria-hidden="true" />
                  ) : (
                    <Circle className="size-4 text-muted-foreground" aria-hidden="true" />
                  )}
                  <Link to={item.to} className="text-link hover:underline">
                    {item.label}
                  </Link>
                  {item.done ? <span className="text-xs text-muted-foreground">Done</span> : null}
                </li>
              ))}
            </ol>
          </CardContent>
        </Card>
      )}
      {servers.data && clients.data && profiles.data && settings.data ? (
        <>
          <KpiCards servers={servers.data} clients={shown} window={window} />
          <div className="grid gap-4 xl:grid-cols-2">
            <LiveTopologyCard clients={shown} servers={servers.data} profiles={profiles.data} />
            <RecentCallsCard clients={shown} />
          </div>
          <TopToolsCard window={window} />
          <ServerHealth servers={servers.data} window={window} />
        </>
      ) : failed ? (
        <LoadError queries={required} />
      ) : (
        <Skeleton className="h-64" />
      )}
    </div>
  );
}
