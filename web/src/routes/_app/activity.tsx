import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { X } from "lucide-react";
import {
  getGetSettingsQueryOptions,
  getListClientsQueryOptions,
  getListServersQueryOptions,
  useGetSettings,
  useListClients,
  useListServers,
} from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { CallsFeed } from "@/features/activity/calls-feed";
import { EventsFeed, type EventType } from "@/features/activity/events-feed";
import { type ActivityRange, RANGES } from "@/features/activity/range";
import { visibleClients } from "@/features/clients/visible-clients";
import { SIGNALBOX_SERVER_ID, SIGNALBOX_SERVER_NAME } from "@/lib/server-names";
import { oneOf, optional, text } from "@/routes/-search";

/** Value of the filter selects that stands for no filter. */
const ALL = "all";

/** Outcomes that the Outcome select offers. */
const OUTCOMES = [
  "ok",
  "tool_error",
  "protocol_error",
  "denied",
  "unknown",
  "not_ready",
  "timeout",
  "cancelled",
  "input_required",
];

/** Event types that the Type select offers, with their labels. */
const EVENT_TYPES: { value: EventType; label: string }[] = [
  { value: "all", label: "All events" },
  { value: "configuration", label: "Configuration" },
  { value: "lifecycle", label: "Lifecycle" },
];

/** Activity route; the search parameters keep the tab and the filters in the URL. */
export const Route = createFileRoute("/_app/activity")({
  /** Search parameters; an invalid or missing value falls back to its default. */
  validateSearch: (search: Record<string, unknown>) => ({
    tab: oneOf(search.tab, ["calls", "events"]) ?? "calls",
    range: oneOf(search.range, ["1h", "24h", "7d", "14d"]) ?? "24h",
    type: oneOf(search.type, ["all", "configuration", "lifecycle"]) ?? "all",
    ...optional({
      client: text(search.client),
      server: text(search.server),
      outcome: text(search.outcome),
      tool: text(search.tool),
    }),
  }),
  /**
   * Starts the lists that the filters need; the feeds load their own pages.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context }) => {
    void Promise.all([
      context.queryClient.prefetchQuery(getListClientsQueryOptions()),
      context.queryClient.prefetchQuery(getListServersQueryOptions()),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]);
  },
  /** Renders the Activity page. */
  component: ActivityPage,
});

/** Activity page: the Tool calls and System events tabs, each with its filters and live feed. */
function ActivityPage() {
  /** Search parameters. */
  const search = Route.useSearch();
  /** Navigation function that changes the search parameters. */
  const navigate = useNavigate({ from: Route.fullPath });
  /** Client list. */
  const clients = useListClients();
  /** Server list. */
  const servers = useListServers();
  /** Settings; the anonymous client shows in the filter only in auth mode `none`. */
  const settings = useGetSettings();

  /** Changes search parameters in place, without a history entry, and keeps the others. */
  const update = (next: Partial<typeof search>) =>
    void navigate({ search: (previous) => ({ ...previous, ...next }), replace: true });

  if (!clients.data || !servers.data || !settings.data) {
    /** Queries that the view needs. */
    const required = [clients, servers, settings];
    if (required.some((query) => query.isError)) {
      return <LoadError queries={required} />;
    }
    return <Skeleton className="h-64" />;
  }
  /** Range select, shared by both tabs. */
  const rangeSelect = (
    <Select
      value={search.range}
      onValueChange={(value) => update({ range: value as ActivityRange })}
    >
      <SelectTrigger aria-label="Range" className="w-full sm:w-40">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {RANGES.map((range) => (
          <SelectItem key={range.value} value={range.value}>
            {range.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
  return (
    <div className="grid grid-cols-1 gap-4">
      <h1 className="sb-title">Activity</h1>
      <Tabs
        value={search.tab}
        onValueChange={(value) => update({ tab: value as "calls" | "events" })}
      >
        <TabsList variant="line">
          <TabsTrigger value="calls">Tool calls</TabsTrigger>
          <TabsTrigger value="events">System events</TabsTrigger>
        </TabsList>
        <TabsContent value="calls" className="grid gap-3">
          <div className="grid grid-cols-2 gap-3 sm:flex sm:flex-wrap sm:items-center">
            <Select
              value={search.client ?? ALL}
              onValueChange={(value) => update({ client: value === ALL ? undefined : value })}
            >
              <SelectTrigger aria-label="Client filter" className="w-full sm:w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>All clients</SelectItem>
                {visibleClients(clients.data, settings.data.clientAuthMode).map((client) => (
                  <SelectItem key={client.id} value={client.id}>
                    {client.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select
              value={search.server ?? ALL}
              onValueChange={(value) => update({ server: value === ALL ? undefined : value })}
            >
              <SelectTrigger aria-label="Server filter" className="w-full sm:w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>All servers</SelectItem>
                {servers.data.map((server) => (
                  <SelectItem key={server.id} value={server.id}>
                    {server.displayName}
                  </SelectItem>
                ))}
                {/* Calls of the built-in Signalbox tools carry this server ID. */}
                <SelectItem value={SIGNALBOX_SERVER_ID}>{SIGNALBOX_SERVER_NAME}</SelectItem>
              </SelectContent>
            </Select>
            <Select
              value={search.outcome ?? ALL}
              onValueChange={(value) => update({ outcome: value === ALL ? undefined : value })}
            >
              <SelectTrigger aria-label="Outcome filter" className="w-full sm:w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>All outcomes</SelectItem>
                {OUTCOMES.map((outcome) => (
                  <SelectItem key={outcome} value={outcome}>
                    {outcome.replaceAll("_", " ")}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {rangeSelect}
            {search.tool ? (
              <Button
                variant="outline"
                size="sm"
                className="col-span-2 w-fit max-w-full font-mono sm:col-auto"
                aria-label={`Clear tool filter ${search.tool}`}
                onClick={() => update({ tool: undefined })}
              >
                <span className="truncate">{search.tool}</span>
                <X aria-hidden="true" />
              </Button>
            ) : null}
          </div>
          <CallsFeed
            // A filter change mounts a new feed, which starts at the top and unfrozen.
            key={`${search.client}|${search.server}|${search.outcome}|${search.tool}|${search.range}`}
            filters={{
              clientId: search.client,
              serverId: search.server,
              outcome: search.outcome,
              tool: search.tool,
              range: search.range,
            }}
            clients={clients.data}
            servers={servers.data}
            onFilterTool={(call) => update({ server: call.serverId || undefined, tool: call.name })}
          />
        </TabsContent>
        <TabsContent value="events" className="grid gap-3">
          <div className="grid grid-cols-2 gap-3 sm:flex sm:flex-wrap sm:items-center">
            <Select
              value={search.type}
              onValueChange={(value) => update({ type: value as EventType })}
            >
              <SelectTrigger aria-label="Type filter" className="w-full sm:w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {EVENT_TYPES.map((type) => (
                  <SelectItem key={type.value} value={type.value}>
                    {type.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {rangeSelect}
          </div>
          <EventsFeed
            // A filter change mounts a new feed, which starts at the top and unfrozen.
            key={`${search.type}|${search.range}`}
            type={search.type}
            range={search.range}
          />
        </TabsContent>
      </Tabs>
    </div>
  );
}
