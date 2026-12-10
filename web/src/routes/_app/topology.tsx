import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useCallback, useMemo, useState, useSyncExternalStore } from "react";
import {
  getGetSettingsQueryOptions,
  getListClientsQueryOptions,
  getListProfilesQueryOptions,
  getListServersQueryOptions,
  useGetSettings,
  useListClients,
  useListProfiles,
  useListServers,
} from "@/api/gen/signalbox";
import { bannerClass } from "@/components/banner";
import { LoadError } from "@/components/load-error";
import { ClearFilters } from "@/components/search-field";
import { Button } from "@/components/ui/button";
import { Combobox } from "@/components/ui/combobox";
import { Label } from "@/components/ui/label";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { visibleClients } from "@/features/clients/visible-clients";
import { TopologyGraph } from "@/features/topology/topology-graph";
import type { TopologySelection, TopologyWindow } from "@/features/topology/topology-model";
import { TopologyPanel } from "@/features/topology/topology-panel";
import { TopologyTable } from "@/features/topology/topology-table";
import { SIGNALBOX_SERVER_ID, SIGNALBOX_SERVER_NAME } from "@/lib/server-names";
import { reconnectLive } from "@/live/live-provider";
import { useLive, useLiveStatus } from "@/live/live-store";
import { flag, oneOf, optional, text } from "@/routes/-search";

/** Windows that the segmented control offers, with their labels. */
const WINDOWS: SegmentedOption<TopologyWindow>[] = [
  { value: "1m", label: "1m" },
  { value: "5m", label: "5m" },
  { value: "1h", label: "1h" },
];

/** View mode options for the topology segmented control. */
const VIEWS: SegmentedOption<"graph" | "table">[] = [
  { value: "graph", label: "Graph" },
  { value: "table", label: "Table" },
];

/** Media query of the `md` breakpoint, from which the graph view is available and the default. */
const WIDE_QUERY = "(min-width: 48rem)";

/** Subscribes to changes of the `md` media query. */
function subscribeWide(onChange: () => void): () => void {
  /** Media query list of the breakpoint. */
  const query = window.matchMedia(WIDE_QUERY);
  query.addEventListener("change", onChange);
  return () => query.removeEventListener("change", onChange);
}

/** Returns true while the viewport is at least as wide as the `md` breakpoint. */
function readWide(): boolean {
  return window.matchMedia(WIDE_QUERY).matches;
}

/** Topology route; the search parameters keep the filters in the URL. */
export const Route = createFileRoute("/_app/topology")({
  /** Search parameters: the window, the client and server filters, the two switches, and the view; a missing one means its default, so a plain link keeps a clean URL. */
  validateSearch: (search: Record<string, unknown>) =>
    optional({
      window: oneOf(search.window, ["1m", "5m", "1h"]),
      client: text(search.client),
      server: text(search.server),
      tools: flag(search.tools),
      active: flag(search.active),
      view: oneOf(search.view, ["graph", "table"]),
    }),
  /**
   * Starts the lists that the topology needs.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context }) => {
    void Promise.all([
      context.queryClient.prefetchQuery(getListClientsQueryOptions()),
      context.queryClient.prefetchQuery(getListServersQueryOptions()),
      context.queryClient.prefetchQuery(getListProfilesQueryOptions()),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]);
  },
  /** Renders the Topology page. */
  component: TopologyPage,
});

/** Topology page: filters, the graph or the table, the side panel, and the offline banner. */
function TopologyPage() {
  /** Search parameters as the URL holds them. */
  const urlSearch = Route.useSearch();
  /** True on a screen wide enough for a readable graph; a narrower screen shows only the table. */
  const wide = useSyncExternalStore(subscribeWide, readWide);
  /** Search parameters with their defaults filled in. */
  const search = {
    ...urlSearch,
    window: urlSearch.window ?? "5m",
    tools: urlSearch.tools ?? false,
    active: urlSearch.active ?? false,
    // Below `md` the fitted graph is too small to read or tap, so the page shows only the table.
    view: wide ? (urlSearch.view ?? "graph") : "table",
  };
  /** Navigation function that changes the search parameters. */
  const navigate = useNavigate({ from: Route.fullPath });
  /** Client list. */
  const clients = useListClients();
  /** Server list. */
  const servers = useListServers();
  /** Profiles, for the routes that each client may use. */
  const profiles = useListProfiles();
  /** Settings; the anonymous client shows only in auth mode `none`. */
  const settings = useGetSettings();
  /** Live state. */
  const live = useLive((state) => state);
  /** Status of the live stream. */
  const status = useLiveStatus();
  /** Item whose details the side panel shows. */
  const [selection, setSelection] = useState<TopologySelection>();
  /** Server whose tools the tool column shows when no server filter is set; the last server the user selected, kept after the panel closes. */
  const [toolServer, setToolServer] = useState<string>();
  /** Opens the panel for an item; selecting a server also makes it the server of the tool column. */
  const select = useCallback((next: TopologySelection) => {
    if (next.kind === "server") {
      setToolServer(next.serverId);
    }
    setSelection(next);
  }, []);
  /** Clients that the UI shows. */
  const shown = useMemo(
    () => visibleClients(clients.data ?? [], settings.data?.clientAuthMode),
    [clients.data, settings.data],
  );

  /** Changes search parameters in place, without a history entry, and keeps the others. */
  const update = (next: Partial<typeof search>) =>
    void navigate({ search: (previous) => ({ ...previous, ...next }), replace: true });

  if (!clients.data || !servers.data || !profiles.data || !settings.data) {
    /** Queries that the view needs. */
    const required = [clients, servers, profiles, settings];
    if (required.some((query) => query.isError)) {
      return <LoadError queries={required} />;
    }
    return <Skeleton className="h-64" />;
  }
  /** Removes the client, server, and Active only filters; undefined while none is set. */
  const clearFilters =
    search.client || search.server || search.active
      ? () => update({ client: undefined, server: undefined, active: undefined })
      : undefined;
  /** Server of the tool column: the server filter, or the server that the user selected last. */
  const toolsOf = search.tools ? (search.server ?? toolServer) : undefined;
  /** Input that the graph and the table share. */
  const input = {
    clients: shown,
    servers: servers.data,
    profiles: profiles.data,
    live,
    window: search.window,
    clientId: search.client,
    serverId: search.server,
    activeOnly: search.active,
    toolsOf,
  };
  return (
    <div
      className={
        search.view === "graph"
          ? // The graph fills the viewport below the top bar (3rem) and the main padding (2.5rem, 3rem from sm).
            "flex min-h-[calc(100svh-5.5rem)] flex-col gap-4 sm:min-h-[calc(100svh-6rem)]"
          : "grid grid-cols-1 gap-4"
      }
    >
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="sb-title">Topology</h1>
        <div className="grid w-full grid-cols-2 items-center gap-2.5 sm:ml-auto sm:flex sm:w-auto sm:flex-wrap">
          <SegmentedControl
            aria-label="Window"
            size="sm"
            className="col-span-2 sm:col-auto"
            options={WINDOWS}
            value={search.window}
            onValueChange={(value) => update({ window: value })}
          />
          <Combobox
            aria-label="Client filter"
            size="sm"
            className="w-full sm:w-40"
            items={[
              { value: "", label: "All clients" },
              ...shown.map((client) => ({ value: client.id, label: client.name })),
            ]}
            value={search.client ?? ""}
            onValueChange={(value) => update({ client: value || undefined })}
            placeholder="Unknown client"
            searchLabel="Search clients"
            emptyText="No matching clients."
          />
          <Combobox
            aria-label="Server filter"
            size="sm"
            className="w-full sm:w-40"
            items={[
              { value: "", label: "All servers" },
              ...servers.data.map((server) => ({ value: server.id, label: server.displayName })),
              // The graph shows the built-in Signalbox tools as a server node.
              { value: SIGNALBOX_SERVER_ID, label: SIGNALBOX_SERVER_NAME },
            ]}
            value={search.server ?? ""}
            onValueChange={(value) => update({ server: value || undefined })}
            placeholder="Unknown server"
            searchLabel="Search servers"
            emptyText="No matching servers."
          />
          <div className="flex items-center gap-2 px-1">
            <Switch
              id="topology-tools"
              size="sm"
              checked={search.tools}
              onCheckedChange={(checked) => update({ tools: checked })}
            />
            <Label htmlFor="topology-tools" className="text-xs">
              Show tools
            </Label>
          </div>
          <div className="flex items-center gap-2 px-1">
            <Switch
              id="topology-active"
              size="sm"
              checked={search.active}
              onCheckedChange={(checked) => update({ active: checked })}
            />
            <Label htmlFor="topology-active" className="text-xs">
              Active only
            </Label>
          </div>
          {clearFilters ? <ClearFilters onClick={clearFilters} /> : null}
          {wide ? (
            <SegmentedControl
              aria-label="Topology view"
              size="sm"
              options={VIEWS}
              value={search.view}
              onValueChange={(value) => update({ view: value })}
            />
          ) : null}
        </div>
      </div>
      {status === "offline" ? (
        <div role="alert" className={bannerClass("caution", "flex flex-wrap items-center gap-3")}>
          <span className="flex-1 font-medium text-warning">
            Live data stopped. Reconnecting...
          </span>
          <Button variant="outline" size="sm" onClick={reconnectLive}>
            Reconnect
          </Button>
        </div>
      ) : null}
      {search.tools && toolsOf === undefined ? (
        <p className="text-sm text-muted-foreground">Select a server to show its tools.</p>
      ) : null}
      {search.view === "graph" ? (
        <TopologyGraph {...input} onSelect={select} selected={selection} />
      ) : (
        <TopologyTable {...input} onSelect={select} onClearFilters={clearFilters} />
      )}
      <TopologyPanel
        selection={selection}
        onClose={() => setSelection(undefined)}
        clients={shown}
        servers={servers.data}
        live={live}
        window={search.window}
      />
    </div>
  );
}
