import { Link } from "@tanstack/react-router";
import {
  FileText,
  MoreHorizontal,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
  Square,
  Trash2,
} from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { Group, Panel, Separator } from "react-resizable-panels";
import {
  type CallSummaryItem,
  type Server,
  useGetCallSummary,
  useGetServerCapabilities,
  useListServers,
} from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { AddServerWizard } from "@/features/wizard/add-server-wizard";
import { KIND_FILTERS, kindLabel } from "@/features/wizard/server-form";
import { formatErrorRate, formatLatency } from "@/lib/format";
import { stateDisplay } from "@/lib/state-display";
import { useSearchShortcut } from "@/lib/use-search-shortcut";
import { ServerIcon } from "./server-icon";
import { ServerInspector } from "./server-inspector";
import { type ServerActions, useServerActions } from "./use-server-actions";

/** Segmented triage filter buckets for the Servers page. */
type StateBucket = "all" | "ready" | "attention" | "stopped";

/** Returns true when a server requires admin attention. */
function isAttention(server: Server): boolean {
  return (
    server.status.state === "Failed" ||
    server.status.state === "NeedsAuth" ||
    server.status.state === "NeedsConfig" ||
    (server.status.state === "Ready" && !server.status.healthy)
  );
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
};

/** Returns hour totals of a server that had no calls. */
function emptyTotals(serverId: string): CallSummaryItem {
  return { serverId, clientId: "", kind: "", name: "", calls: 0, errors: 0, clients: 0, p95Ms: 0 };
}

/** Props of `ToolsCount`. */
type ToolsCountProps = {
  /** Server whose tool counts the cell shows. */
  server: Server;
};

/** Tools cell: enabled and total tool counts of one server, loaded from its capabilities. */
function ToolsCount({ server }: ToolsCountProps) {
  /** Cached capabilities of the server. */
  const capabilities = useGetServerCapabilities(server.id);
  if (!capabilities.data || !server.capabilities.fetchedAt) {
    return <span className="text-muted-foreground">-</span>;
  }
  /** Tools with their enabled flag. */
  const tools = capabilities.data.tools ?? [];
  return (
    <span className="font-mono tabular-nums">
      {tools.filter((tool) => tool.enabled).length}/{tools.length}
    </span>
  );
}

/** Props of `RowActions`. */
type RowActionsProps = {
  /** Server that the row shows. */
  server: Server;
  /** Lifecycle actions shared with the server header. */
  actions: ServerActions;
  /** Opens the delete confirmation for the server. */
  onDelete: (server: Server) => void;
};

/**
 * Safe row actions: one direct Logs link plus a single overflow menu that separates destructive
 * deletion from everyday lifecycle actions.
 */
function RowActions({ server, actions, onDelete }: RowActionsProps) {
  return (
    <div className="flex items-center justify-end gap-1">
      <Button
        variant="ghost"
        size="xs"
        render={
          <Link
            to="/servers/$serverId"
            params={{ serverId: server.id }}
            search={{ tab: server.spec.kind === "remote" ? "settings" : "logs" }}
            aria-label={
              server.spec.kind === "remote"
                ? `Settings of ${server.displayName}`
                : `Logs of ${server.displayName}`
            }
          />
        }
      >
        {server.spec.kind === "remote" ? "Settings" : "Logs"}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={`Actions for ${server.displayName}`}
            />
          }
        >
          <MoreHorizontal className="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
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
          <DropdownMenuItem
            disabled={!server.enabled}
            onSelect={() => void actions.restart(server)}
          >
            <RotateCw />
            Restart
          </DropdownMenuItem>
          {server.enabled ? (
            <DropdownMenuItem onSelect={() => void actions.stop(server)}>
              <Square />
              Stop
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem onSelect={() => void actions.start(server)}>
              <Play />
              Start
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
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => onDelete(server)}>
            <Trash2 />
            Delete server
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

/** Servers page: segmented triage filters, resizable master-detail inspector, and Add server wizard. */
export function ServersPage() {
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
  /** Search field that the `/` key focuses. */
  const searchRef = useRef<HTMLInputElement>(null);
  useSearchShortcut(searchRef);
  /** Text typed into the search field. */
  const [search, setSearch] = useState("");
  /** Selected state triage bucket. */
  const [stateFilter, setStateFilter] = useState<StateBucket>("all");
  /** Selected kind filter; `all` shows every kind. */
  const [kindFilter, setKindFilter] = useState("all");
  /** True while the wizard is open. */
  const [wizardOpen, setWizardOpen] = useState(false);
  /** Server that the delete confirmation is open for. */
  const [deleting, setDeleting] = useState<Server>();
  /** ID of the server open in the side inspector, or undefined when closed. */
  const [inspectedId, setInspectedId] = useState<string>();

  /** Segmented filter options with live counts. */
  const bucketOptions = useMemo<SegmentedOption<StateBucket>[]>(() => {
    /** Full list of servers. */
    const all = servers.data ?? [];
    return [
      { value: "all", label: "All", count: all.length },
      {
        value: "ready",
        label: "Ready",
        count: all.filter((s) => s.status.state === "Ready" && s.status.healthy).length,
      },
      {
        value: "attention",
        label: "Attention",
        count: all.filter(isAttention).length,
      },
      {
        value: "stopped",
        label: "Stopped",
        count: all.filter((s) => !s.enabled || s.status.state === "Disabled").length,
      },
    ];
  }, [servers.data]);

  /** Grid columns. */
  const columns = useMemo<DataColumn<ServerRow>[]>(
    () => [
      {
        id: "name",
        header: "Name",
        accessorFn: (row) => row.displayName,
        sortFn: "text",
        cell: ({ row }) => (
          <div className="flex items-center gap-2.5">
            <span
              aria-hidden="true"
              className="inline-flex size-7 shrink-0 items-center justify-center rounded-xs border border-border bg-muted/60 text-foreground"
            >
              <ServerIcon name={row.original.icon} className="size-3.5" />
            </span>
            <div className="min-w-0">
              <Link
                to="/servers/$serverId"
                params={{ serverId: row.original.id }}
                search={{ tab: "overview" }}
                className="font-semibold text-foreground hover:text-link hover:underline"
              >
                {row.original.displayName}
              </Link>
              <div className="font-mono text-[0.6875rem] text-muted-foreground">
                {row.original.slug}
              </div>
            </div>
          </div>
        ),
      },
      {
        id: "kind",
        header: "Kind",
        accessorFn: (row) => kindLabel(row.spec),
        sortFn: "text",
        cell: ({ row }) => (
          <span className="text-muted-foreground">{kindLabel(row.original.spec)}</span>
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
        cell: ({ row }) => <ToolsCount server={row.original} />,
      },
      {
        id: "calls",
        header: "Calls 1h",
        accessorFn: (row) => row.totals.calls,
        sortFn: "basic",
        cell: ({ row }) => (
          <span className="font-mono tabular-nums">
            {row.original.hasTotals ? row.original.totals.calls : "-"}
          </span>
        ),
      },
      {
        id: "errors",
        header: "Errors",
        accessorFn: (row) => (row.totals.calls > 0 ? row.totals.errors / row.totals.calls : 0),
        sortFn: "basic",
        cell: ({ row }) => (
          <span className="font-mono tabular-nums">
            {row.original.hasTotals
              ? formatErrorRate(row.original.totals.calls, row.original.totals.errors)
              : "-"}
          </span>
        ),
      },
      {
        id: "p95",
        header: "p95",
        accessorFn: (row) => row.totals.p95Ms,
        sortFn: "basic",
        cell: ({ row }) => (
          <span className="font-mono tabular-nums">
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
        cell: ({ row }) => (
          <RowActions server={row.original} actions={actions} onDelete={setDeleting} />
        ),
      },
    ],
    [actions],
  );

  /** Rows after search and faceted filters. */
  const rows = useMemo<ServerRow[]>(() => {
    /** Lower-case search text. */
    const needle = search.trim().toLowerCase();
    return (servers.data ?? [])
      .filter((server) => {
        if (
          stateFilter === "ready" &&
          !(server.status.state === "Ready" && server.status.healthy)
        ) {
          return false;
        }
        if (stateFilter === "attention" && !isAttention(server)) {
          return false;
        }
        if (stateFilter === "stopped" && server.enabled && server.status.state !== "Disabled") {
          return false;
        }
        return (
          (kindFilter === "all" || kindLabel(server.spec) === kindFilter) &&
          (needle === "" ||
            server.displayName.toLowerCase().includes(needle) ||
            server.slug.includes(needle))
        );
      })
      .map((server) => ({
        ...server,
        totals: totals.get(server.id) ?? emptyTotals(server.id),
        hasTotals,
      }));
  }, [servers.data, search, stateFilter, kindFilter, totals, hasTotals]);

  /** Server object currently shown in the inspector, if still present. */
  const inspected = useMemo(
    () => (servers.data ?? []).find((server) => server.id === inspectedId),
    [servers.data, inspectedId],
  );

  if (!servers.data) {
    return servers.isError ? <LoadError queries={[servers]} /> : <Skeleton className="h-64" />;
  }

  /** Main servers data table shared by full-width and split-pane views. */
  const tableView = (
    <DataTable
      caption="Servers"
      columns={columns}
      data={rows}
      getRowId={(row) => row.id}
      onRowClick={(row) => setInspectedId((current) => (current === row.id ? undefined : row.id))}
      empty={
        servers.data.length === 0
          ? "No servers yet. Select Add server to connect the first one."
          : "No servers match the search and filters."
      }
    />
  );

  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <div className="flex items-center gap-2">
          <h1 className="text-[1.375rem] font-semibold tracking-[-0.022em] text-foreground">
            Servers
          </h1>
          <Badge variant="secondary" aria-label={`${servers.data.length} servers`}>
            {servers.data.length}
          </Badge>
        </div>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <Button onClick={() => setWizardOpen(true)}>
            <Plus />
            Add server
          </Button>
          <Button
            variant="outline"
            size="icon"
            aria-label="Refresh servers"
            onClick={() => void servers.refetch()}
          >
            <RefreshCw />
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2.5">
        <SegmentedControl
          aria-label="Filter servers by state"
          options={bucketOptions}
          value={stateFilter}
          onValueChange={setStateFilter}
        />
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <Input
            ref={searchRef}
            type="search"
            aria-label="Search servers"
            placeholder="Search servers"
            className="w-52"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          <Select value={kindFilter} onValueChange={setKindFilter}>
            <SelectTrigger aria-label="Kind filter" className="w-44">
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
        </div>
      </div>

      <Group orientation="horizontal" className="min-h-[28rem] items-start gap-0">
        <Panel id="servers-table" defaultSize={inspected ? "58%" : "100%"} minSize="38%">
          <div className={inspected ? "pr-2" : undefined}>{tableView}</div>
        </Panel>
        {inspected ? (
          <>
            <Separator
              aria-label="Resize inspector pane"
              className="mx-1 w-1.5 self-stretch rounded-full bg-transparent transition-colors hover:bg-primary/25 focus-visible:bg-primary/40 outline-none"
            />
            <Panel id="servers-inspector" defaultSize="42%" minSize="28%">
              <div className="pl-2">
                <ServerInspector
                  server={inspected}
                  actions={actions}
                  onClose={() => setInspectedId(undefined)}
                />
              </div>
            </Panel>
          </>
        ) : null}
      </Group>

      {wizardOpen ? <AddServerWizard onClose={() => setWizardOpen(false)} /> : null}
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
                    setInspectedId(undefined);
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
    </div>
  );
}
