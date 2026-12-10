import { getRouteApi, Link } from "@tanstack/react-router";
import {
  FileText,
  PanelRight,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
  Square,
  Trash2,
} from "lucide-react";
import { useCallback, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Group, Panel, Separator } from "react-resizable-panels";
import {
  type CallSummaryItem,
  type Server,
  useGetCallSummary,
  useListServers,
} from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { ErrorRate } from "@/components/error-rate";
import { LoadError } from "@/components/load-error";
import { RowActionsMenu } from "@/components/row-actions-menu";
import { StatePill } from "@/components/state-pill";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Pill } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Sheet, SheetContent } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useSignInResult } from "@/features/server-detail/sign-in";
import { AddServerWizard } from "@/features/wizard/add-server-wizard";
import { KIND_FILTERS, kindLabel } from "@/features/wizard/server-form";
import { formatLatency } from "@/lib/format";
import { needsAttention, stateDisplay } from "@/lib/state-display";
import { useSearchShortcut } from "@/lib/use-search-shortcut";
import { ServerIcon } from "./server-icon";
import { ServerInspector } from "./server-inspector";
import { type ServerActions, useServerActions } from "./use-server-actions";

/** Route API of the Servers page, for its URL search state. */
const route = getRouteApi("/_app/servers/");

/** Segmented triage filter buckets for the Servers page. */
type StateBucket = "all" | "ready" | "attention" | "stopped";

/** Returns true when a server is in the triage bucket. */
function inBucket(server: Server, bucket: StateBucket): boolean {
  switch (bucket) {
    case "ready":
      return server.status.state === "Ready" && server.status.healthy;
    case "attention":
      return needsAttention(server);
    case "stopped":
      return !server.enabled || server.status.state === "Disabled";
    default:
      return true;
  }
}

/** Media query of the split view: from the `lg` breakpoint the inspector sits beside the grid. */
const SPLIT_QUERY = "(min-width: 64rem)";

/** Subscribes to changes of the split-view media query. */
function subscribeSplit(onChange: () => void): () => void {
  /** Media query list of the split view. */
  const list = window.matchMedia(SPLIT_QUERY);
  list.addEventListener("change", onChange);
  return () => list.removeEventListener("change", onChange);
}

/** Returns true while the viewport is wide enough to show the inspector beside the grid. */
function useSplitView(): boolean {
  return useSyncExternalStore(subscribeSplit, () => window.matchMedia(SPLIT_QUERY).matches);
}

/**
 * One grid row: the server plus its hour totals. The table caches values per row object, so a
 * change of the totals must produce new row objects instead of changing the columns.
 */
type ServerRow = Server & {
  /** Hour totals of the server; zero when it had no calls. */
  totals: CallSummaryItem;
  /** True when the summary loaded; without it the zero totals are placeholders, not counts. */
  hasTotals: boolean;
  /** True while the inspector shows this server. */
  inspected: boolean;
};

/** Columns that leave the grid while the inspector pane narrows it. */
const WIDE_ONLY_COLUMNS = new Set(["kind", "p95"]);

/** Count columns that show only from the `xl` breakpoint while the inspector pane narrows the grid. */
const XL_WHEN_NARROW_COLUMNS = new Set(["tools", "calls", "errors"]);

/** Returns hour totals of a server that had no calls. */
function emptyTotals(serverId: string): CallSummaryItem {
  return { serverId, clientId: "", kind: "", name: "", calls: 0, errors: 0, clients: 0, p95Ms: 0 };
}

/** Props of `RowActions`. */
type RowActionsProps = {
  /** Server that the row shows. */
  server: Server;
  /** True while the inspector shows this server. */
  inspected: boolean;
  /** Opens or closes the inspector for the server. */
  onInspect: (server: Server) => void;
  /** Lifecycle actions shared with the server header. */
  actions: ServerActions;
  /** Opens the delete confirmation for the server. */
  onDelete: (server: Server) => void;
};

/**
 * Row actions: the inspector toggle, which is the keyboard path to the row click, then the shared
 * overflow menu with the lifecycle actions and Delete last.
 */
function RowActions({ server, inspected, onInspect, actions, onDelete }: RowActionsProps) {
  return (
    <div className="flex items-center justify-end gap-0.5">
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={`Inspect ${server.displayName}`}
              aria-pressed={inspected}
              className="aria-pressed:bg-muted aria-pressed:text-foreground"
              onClick={() => onInspect(server)}
            />
          }
        >
          <PanelRight className="size-3.5" aria-hidden="true" />
        </TooltipTrigger>
        <TooltipContent>{inspected ? "Close inspector" : "Inspect"}</TooltipContent>
      </Tooltip>
      <RowActionsMenu label={`Actions for ${server.displayName}`}>
        {server.spec.kind === "remote" ? null : (
          <DropdownMenuItem
            render={
              <Link
                to="/servers/$serverId"
                params={{ serverId: server.id }}
                search={{ tab: "logs" }}
              />
            }
          >
            <FileText />
            View logs
          </DropdownMenuItem>
        )}
        <DropdownMenuItem
          render={
            <Link
              to="/servers/$serverId"
              params={{ serverId: server.id }}
              search={{ tab: "settings" }}
            />
          }
        >
          <Pencil />
          Edit settings
        </DropdownMenuItem>
        <DropdownMenuItem disabled={!server.enabled} onClick={() => void actions.restart(server)}>
          <RotateCw />
          Restart
        </DropdownMenuItem>
        {server.enabled ? (
          <DropdownMenuItem onClick={() => void actions.stop(server)}>
            <Square />
            Stop
          </DropdownMenuItem>
        ) : (
          <DropdownMenuItem onClick={() => void actions.start(server)}>
            <Play />
            Start
          </DropdownMenuItem>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive" onClick={() => onDelete(server)}>
          <Trash2 />
          Delete server
        </DropdownMenuItem>
      </RowActionsMenu>
    </div>
  );
}

/**
 * Servers page: segmented triage filters, the grid, the inspector (a resizable side pane from the
 * `lg` breakpoint, a sheet below it), and the Add server wizard. The triage filter, the inspected
 * server, and the open wizard live in the URL, so reload, Back, and links restore them.
 */
export function ServersPage() {
  /** URL search state: triage filter, inspected server ID, and the open wizard. */
  const search = route.useSearch();
  /** Navigation function that writes the URL search state. */
  const navigate = route.useNavigate();
  /** Server list; the live stream invalidates it when a server changes. */
  const servers = useListServers();
  /** Call totals of the last hour per server. */
  const summary = useGetCallSummary({ window: "1h", groupBy: "server" });
  /** Hour totals by server ID. */
  const totals = useMemo(
    () => new Map((summary.data?.items ?? []).map((item) => [item.serverId, item])),
    [summary.data],
  );
  /** True when the summary loaded. */
  const hasTotals = summary.data !== undefined;
  /** Lifecycle actions shared with the server header and inspector. */
  const actions = useServerActions();
  /** True when the inspector sits beside the grid; false when it opens as a sheet. */
  const split = useSplitView();
  /** Search field that the `/` key focuses. */
  const searchRef = useRef<HTMLInputElement>(null);
  useSearchShortcut(searchRef);
  /** Text typed into the search field; it stays local, so typing does not write history. */
  const [query, setQuery] = useState("");
  /** Selected kind filter; `all` shows every kind. */
  const [kindFilter, setKindFilter] = useState("all");
  /** Server that the delete confirmation is open for. */
  const [deleting, setDeleting] = useState<Server>();
  /** Selected state triage bucket from the URL. */
  const stateFilter: StateBucket = search.state ?? "all";
  /** ID of the server open in the inspector, or undefined when it is closed. */
  const inspectedId = search.inspect;

  /** Writes the URL search state in place, so filter and selection changes add no history entries. */
  const setSearch = useCallback(
    (patch: { state?: StateBucket; inspect?: string; add?: boolean }) =>
      void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true }),
    [navigate],
  );

  /** Removes the sign-in outcome of an unknown or expired sign-in from the URL in place. */
  const clearSignIn = useCallback(
    () =>
      void navigate({
        search: (prev) => ({ ...prev, signin: undefined, message: undefined }),
        replace: true,
      }),
    [navigate],
  );
  useSignInResult(search, clearSignIn);

  /**
   * Opens the inspector for a server, or closes it when it already shows that server. It reads the
   * current ID from the URL, so it keeps its identity and the grid cells do not remount.
   */
  const toggleInspect = useCallback(
    (server: Server) =>
      void navigate({
        search: (prev) => ({
          ...prev,
          inspect: prev.inspect === server.id ? undefined : server.id,
        }),
        replace: true,
      }),
    [navigate],
  );

  /** Server object currently shown in the inspector, if still present. */
  const inspected = useMemo(
    () => (servers.data ?? []).find((server) => server.id === inspectedId),
    [servers.data, inspectedId],
  );
  /** True while the inspector pane narrows the grid. */
  const narrowGrid = split && inspected !== undefined;

  /** Segmented filter options with live counts. */
  const bucketOptions = useMemo<SegmentedOption<StateBucket>[]>(() => {
    /** Full list of servers. */
    const all = servers.data ?? [];
    return (
      [
        ["all", "All"],
        ["ready", "Ready"],
        ["attention", "Attention"],
        ["stopped", "Stopped"],
      ] as const
    ).map(([value, label]) => ({
      value,
      label,
      count: all.filter((server) => inBucket(server, value)).length,
    }));
  }, [servers.data]);

  /**
   * Grid columns of the full-width grid; secondary columns hide first on narrow screens. The cell
   * renderers keep their identity, because the table renders each one as a component and a new
   * function would remount the cells and drop the keyboard focus.
   */
  const wideColumns = useMemo<DataColumn<ServerRow>[]>(
    () => [
      {
        id: "name",
        header: "Name",
        accessorFn: (row) => row.displayName,
        sortFn: "text",
        cell: ({ row }) => (
          <div className="flex min-w-0 items-center gap-2.5">
            <span
              aria-hidden="true"
              className="inline-flex size-6 shrink-0 items-center justify-center rounded-xs border bg-muted text-ink-2"
            >
              <ServerIcon name={row.original.icon} className="size-4" />
            </span>
            <div className="min-w-0">
              <Link
                to="/servers/$serverId"
                params={{ serverId: row.original.id }}
                search={{ tab: "overview" }}
                className="rounded-xs font-medium text-foreground outline-none hover:text-link hover:underline focus-visible:ring-3 focus-visible:ring-ring"
              >
                {row.original.displayName}
              </Link>
              <div className="font-mono text-xs text-muted-foreground">{row.original.slug}</div>
            </div>
          </div>
        ),
      },
      {
        id: "kind",
        header: "Kind",
        accessorFn: (row) => kindLabel(row.spec),
        sortFn: "text",
        meta: { hideBelow: "xl" },
        cell: ({ row }) => (
          <span className="whitespace-nowrap text-muted-foreground">
            {kindLabel(row.original.spec)}
          </span>
        ),
      },
      {
        id: "state",
        header: "State",
        accessorFn: (row) => stateDisplay(row.status.state, row.status.healthy).label,
        sortFn: "text",
        cell: ({ row }) => (
          <StatePill state={row.original.status.state} healthy={row.original.status.healthy} />
        ),
      },
      {
        id: "tools",
        header: "Tools",
        accessorFn: (row) => row.capabilities.tools,
        sortFn: "basic",
        meta: { align: "end", hideBelow: "md" },
        cell: ({ row }) =>
          row.original.capabilities.fetchedAt ? (
            <span
              className="tabular-nums"
              title={`${row.original.capabilities.enabledTools} of ${row.original.capabilities.tools} enabled`}
            >
              {row.original.capabilities.enabledTools}/{row.original.capabilities.tools}
            </span>
          ) : (
            <span className="text-muted-foreground">-</span>
          ),
      },
      {
        id: "calls",
        header: "Calls 1h",
        accessorFn: (row) => row.totals.calls,
        sortFn: "basic",
        meta: { align: "end", hideBelow: "sm" },
        cell: ({ row }) => (
          <span className="tabular-nums">
            {row.original.hasTotals ? row.original.totals.calls : "-"}
          </span>
        ),
      },
      {
        id: "errors",
        header: "Errors",
        accessorFn: (row) => (row.totals.calls > 0 ? row.totals.errors / row.totals.calls : 0),
        sortFn: "basic",
        meta: { align: "end", hideBelow: "sm" },
        cell: ({ row }) =>
          row.original.hasTotals ? (
            <ErrorRate calls={row.original.totals.calls} errors={row.original.totals.errors} />
          ) : (
            <span className="text-muted-foreground">-</span>
          ),
      },
      {
        id: "p95",
        header: "p95",
        accessorFn: (row) => row.totals.p95Ms,
        sortFn: "basic",
        meta: { align: "end", hideBelow: "lg" },
        cell: ({ row }) => (
          <span className="whitespace-nowrap tabular-nums">
            {row.original.hasTotals && row.original.totals.calls > 0
              ? formatLatency(row.original.totals.p95Ms)
              : "-"}
          </span>
        ),
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Actions</span>,
        enableSorting: false,
        meta: { align: "end" },
        cell: ({ row }) => (
          <RowActions
            server={row.original}
            inspected={row.original.inspected}
            onInspect={toggleInspect}
            actions={actions}
            onDelete={setDeleting}
          />
        ),
      },
    ],
    [actions, toggleInspect],
  );

  /**
   * Grid columns in use: while the inspector pane narrows the grid, Kind and p95 leave it and the
   * counts show only from the `xl` breakpoint. The columns keep the cell renderers of `wideColumns`.
   */
  const columns = useMemo(
    () =>
      narrowGrid
        ? wideColumns
            .filter((column) => !WIDE_ONLY_COLUMNS.has(column.id ?? ""))
            .map((column) =>
              XL_WHEN_NARROW_COLUMNS.has(column.id ?? "")
                ? { ...column, meta: { ...column.meta, hideBelow: "xl" as const } }
                : column,
            )
        : wideColumns,
    [wideColumns, narrowGrid],
  );

  /** Rows after search and faceted filters. */
  const rows = useMemo<ServerRow[]>(() => {
    /** Lower-case search text. */
    const needle = query.trim().toLowerCase();
    return (servers.data ?? [])
      .filter(
        (server) =>
          inBucket(server, stateFilter) &&
          (kindFilter === "all" || kindLabel(server.spec) === kindFilter) &&
          (needle === "" ||
            server.displayName.toLowerCase().includes(needle) ||
            server.slug.includes(needle)),
      )
      .map((server) => ({
        ...server,
        totals: totals.get(server.id) ?? emptyTotals(server.id),
        hasTotals,
        inspected: server.id === inspectedId,
      }));
  }, [servers.data, query, stateFilter, kindFilter, totals, hasTotals, inspectedId]);

  /**
   * Wizard element. It renders before the list loads, so a `?add=true` link opens it at once, and
   * it keeps one position in the tree, so the list arriving does not remount it.
   */
  const wizard = search.add ? (
    <AddServerWizard onClose={() => setSearch({ add: undefined })} />
  ) : null;

  if (!servers.data) {
    return (
      <>
        {servers.isError ? (
          <LoadError queries={[servers]} />
        ) : (
          <div className="grid gap-4" aria-busy="true">
            <Skeleton className="h-8 w-40" />
            <Skeleton className="h-8 w-full max-w-md" />
            <Skeleton className="h-72 w-full" />
          </div>
        )}
        {wizard}
      </>
    );
  }

  /** Main servers data table shared by full-width and split-pane views. */
  const tableView = (
    <DataTable
      caption="Servers"
      columns={columns}
      data={rows}
      getRowId={(row) => row.id}
      selectedId={inspected?.id}
      onRowClick={toggleInspect}
      empty={servers.data.length === 0 ? "No servers." : "No servers match the filters."}
    />
  );

  return (
    <>
      {/* One `minmax(0, 1fr)` column, so a wide grid scrolls instead of widening the page. */}
      <div className="grid grid-cols-1 gap-4">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2">
            <h1 className="sb-title">Servers</h1>
            <Pill aria-label={`${servers.data.length} servers`}>{servers.data.length}</Pill>
          </div>
          <div className="ml-auto flex items-center gap-2">
            <Button
              variant="outline"
              size="icon"
              aria-label="Refresh servers"
              onClick={() => void servers.refetch()}
            >
              <RefreshCw />
            </Button>
            <Button onClick={() => setSearch({ add: true })}>
              <Plus />
              Add server
            </Button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          {/* On a phone the four filters stay on one line and scroll sideways. */}
          <div className="-m-1 max-w-[calc(100%+0.5rem)] overflow-x-auto p-1 [scrollbar-width:none]">
            <SegmentedControl
              aria-label="Filter servers by state"
              options={bucketOptions}
              value={stateFilter}
              onValueChange={(value) => setSearch({ state: value === "all" ? undefined : value })}
              className="max-w-none flex-nowrap"
            />
          </div>
          <search className="flex w-full flex-wrap items-center gap-2 sm:ml-auto sm:w-auto">
            <Input
              ref={searchRef}
              type="search"
              aria-label="Search servers"
              placeholder="Search servers"
              className="min-w-0 flex-1 sm:w-52 sm:flex-none"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
            <Select value={kindFilter} onValueChange={setKindFilter}>
              <SelectTrigger aria-label="Kind filter" className="w-40">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All kinds</SelectItem>
                {KIND_FILTERS.map((label) => (
                  <SelectItem key={label} value={label}>
                    {label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </search>
        </div>

        <Group
          orientation="horizontal"
          // The library clips the group with `overflow: hidden`, which would make the group the
          // scroll container of the sticky inspector; `clip` clips the same without scrolling.
          style={{ overflow: "clip" }}
          className="items-start [&>#servers-inspector]:sticky [&>#servers-inspector]:top-16"
        >
          <Panel id="servers-table" defaultSize={narrowGrid ? "60%" : "100%"} minSize="40%">
            <div className={narrowGrid ? "pr-2" : undefined}>{tableView}</div>
          </Panel>
          {narrowGrid && inspected ? (
            <>
              <Separator
                aria-label="Resize inspector pane"
                className="relative mx-0.5 w-2 self-stretch outline-none before:absolute before:inset-y-0 before:left-1/2 before:w-px before:-translate-x-1/2 before:bg-border before:transition-colors hover:before:w-0.5 hover:before:bg-selection focus-visible:before:w-0.5 focus-visible:before:bg-selection data-[separator=active]:before:w-0.5 data-[separator=active]:before:bg-selection"
              />
              <Panel id="servers-inspector" defaultSize="40%" minSize="28%">
                <div className="pl-2">
                  <ServerInspector
                    key={inspected.id}
                    server={inspected}
                    actions={actions}
                    onClose={() => setSearch({ inspect: undefined })}
                    className="sb-surface max-h-[calc(100svh-5rem)]"
                  />
                </div>
              </Panel>
            </>
          ) : null}
        </Group>

        {!split ? (
          <Sheet
            open={inspected !== undefined}
            onOpenChange={(open) => !open && setSearch({ inspect: undefined })}
          >
            <SheetContent
              showCloseButton={false}
              aria-label={inspected ? `Inspector: ${inspected.displayName}` : "Inspector"}
              className="gap-0 overflow-hidden p-0"
            >
              {inspected ? (
                <ServerInspector
                  key={inspected.id}
                  server={inspected}
                  actions={actions}
                  onClose={() => setSearch({ inspect: undefined })}
                  className="h-full"
                />
              ) : null}
            </SheetContent>
          </Sheet>
        ) : null}
      </div>
      {wizard}
      <AlertDialog
        open={deleting !== undefined}
        onOpenChange={(open) => !open && setDeleting(undefined)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete server {deleting?.displayName}?</AlertDialogTitle>
            <AlertDialogDescription>
              Its container stops and clients lose its tools.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (deleting) {
                  if (inspectedId === deleting.id) {
                    setSearch({ inspect: undefined });
                  }
                  void actions.remove(deleting);
                }
              }}
            >
              Delete server
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
