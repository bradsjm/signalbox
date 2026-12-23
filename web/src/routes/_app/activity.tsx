import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import {
  getGetSettingsQueryOptions,
  getListClientsQueryOptions,
  getListServersQueryOptions,
  useGetCallSummary,
  useGetSettings,
  useListClients,
  useListServers,
} from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { isErrorOutcome, OUTCOME_LABELS } from "@/components/outcome";
import { ClearFilters } from "@/components/search-field";
import { Combobox } from "@/components/ui/combobox";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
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
import { type ActivityRange, RANGES, useRangeStart } from "@/features/activity/range";
import { visibleClients } from "@/features/clients/visible-clients";
import { SIGNALBOX_SERVER_ID, SIGNALBOX_SERVER_NAME } from "@/lib/server-names";
import { oneOf, optional, text } from "@/routes/-search";

/** Options of the outcome filter: no filter, every error outcome (`error`), then each outcome. */
const OUTCOME_OPTIONS = [
  { value: "", label: "All outcomes" },
  { value: "error", label: "Any error" },
  ...Object.entries(OUTCOME_LABELS).map(([value, label]) => ({ value, label })),
];

/**
 * Quick filter in front of the outcome filter. No option is selected while the outcome filter names
 * an outcome that is not an error, for example `cancelled`.
 */
const QUICK_OPTIONS: SegmentedOption<"all" | "error" | "other">[] = [
  { value: "all", label: "All" },
  { value: "error", label: "Errors" },
];

/** Classes of the toolbar: a two-column grid on a phone, and one wrapping line from `sm`. */
const TOOLBAR = "grid grid-cols-2 items-center gap-2 sm:flex sm:flex-wrap";

/** Classes of a toolbar filter. */
const FILTER = "w-full sm:w-36";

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
  /** The tool filter and every page of calls use the same lower bound. */
  const from = useRangeStart(search.range);
  /** Only the calls tab needs the tool filter and its summary scan. */
  const called = useGetCallSummary(
    {
      groupBy: "name",
      from,
      // The API uses from instead of window. Keep the named window for the refresh interval.
      window: search.range === "14d" ? undefined : search.range,
      serverId: search.server,
    },
    { query: { enabled: search.tab === "calls" } },
  );

  /** Toolbar element of the open tab that takes the controls of its feed. */
  const [controls, setControls] = useState<HTMLElement | null>(null);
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
  /** True while a call filter differs from its default. */
  const callsFiltered = [search.client, search.server, search.outcome, search.tool].some(Boolean);
  /** Removes the client, server, outcome, and tool filters. */
  const clearCallFilters = () =>
    update({ client: undefined, server: undefined, outcome: undefined, tool: undefined });
  /** Range select, shared by both tabs. */
  const rangeSelect = (
    <Select
      value={search.range}
      onValueChange={(value) => update({ range: value as ActivityRange })}
    >
      <SelectTrigger aria-label="Range" className={FILTER}>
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
          <div className={TOOLBAR}>
            <SegmentedControl
              aria-label="Calls to show"
              options={QUICK_OPTIONS}
              value={
                // `isErrorOutcome` is also true for `error`, the filter value of any error.
                !search.outcome ? "all" : isErrorOutcome(search.outcome) ? "error" : "other"
              }
              onValueChange={(value) =>
                update({ outcome: value === "error" ? "error" : undefined })
              }
            />
            <Combobox
              aria-label="Client filter"
              className={FILTER}
              items={[
                { value: "", label: "All clients" },
                ...visibleClients(clients.data, settings.data.clientAuthMode).map((client) => ({
                  value: client.id,
                  label: client.name,
                })),
              ]}
              value={search.client ?? ""}
              onValueChange={(value) => update({ client: value || undefined })}
              placeholder="Unknown client"
              searchLabel="Search clients"
              emptyText="No matching clients."
            />
            <Combobox
              aria-label="Server filter"
              className={FILTER}
              items={[
                { value: "", label: "All servers" },
                ...servers.data.map((server) => ({ value: server.id, label: server.displayName })),
                // Calls of the built-in Signalbox tools carry this server ID.
                { value: SIGNALBOX_SERVER_ID, label: SIGNALBOX_SERVER_NAME },
              ]}
              value={search.server ?? ""}
              onValueChange={(value) => update({ server: value || undefined })}
              placeholder="Unknown server"
              searchLabel="Search servers"
              emptyText="No matching servers."
            />
            <Combobox
              aria-label="Outcome filter"
              className={FILTER}
              items={OUTCOME_OPTIONS}
              value={search.outcome ?? ""}
              onValueChange={(value) => update({ outcome: value || undefined })}
              placeholder="Unknown outcome"
              searchLabel="Search outcomes"
              emptyText="No matching outcomes."
            />
            <Combobox
              aria-label="Tool filter"
              className={FILTER}
              items={[
                { value: "", label: "All tools" },
                ...[...new Set(called.data?.items?.map((item) => item.name))].map((name) => ({
                  value: name,
                  label: name,
                })),
              ]}
              value={search.tool ?? ""}
              onValueChange={(value) => update({ tool: value || undefined })}
              // A tool without calls in the range shows its name.
              placeholder={search.tool ?? ""}
              searchLabel="Search tools"
              emptyText="No matching tools."
            />
            {rangeSelect}
            {callsFiltered ? <ClearFilters onClick={clearCallFilters} /> : null}
            <div ref={setControls} className="sm:ml-auto" />
          </div>
          <CallsFeed
            // A filter change mounts a new feed, which starts at the top and unfrozen.
            key={`${search.client}|${search.server}|${search.outcome}|${search.tool}|${search.range}`}
            filters={{
              clientId: search.client,
              serverId: search.server,
              outcome: search.outcome,
              tool: search.tool,
              from,
            }}
            controls={controls}
            clients={clients.data}
            servers={servers.data}
            onClearFilters={callsFiltered ? clearCallFilters : undefined}
            onFilterTool={(call) => update({ server: call.serverId || undefined, tool: call.name })}
          />
        </TabsContent>
        <TabsContent value="events" className="grid gap-3">
          <div className={TOOLBAR}>
            <Select
              value={search.type}
              onValueChange={(value) => update({ type: value as EventType })}
            >
              <SelectTrigger aria-label="Type filter" className={FILTER}>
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
            {search.type === "all" ? null : (
              <ClearFilters onClick={() => update({ type: "all" })} />
            )}
            <div ref={setControls} className="sm:ml-auto" />
          </div>
          <EventsFeed
            // A filter change mounts a new feed, which starts at the top and unfrozen.
            key={`${search.type}|${search.range}`}
            type={search.type}
            range={search.range}
            servers={servers.data}
            controls={controls}
          />
        </TabsContent>
      </Tabs>
    </div>
  );
}
