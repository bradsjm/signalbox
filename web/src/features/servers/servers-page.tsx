import { Link, useNavigate } from "@tanstack/react-router";
import { FileText, Pencil, Play, Plus, RefreshCw, RotateCw, Square, Trash2 } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { type Server, useGetServerCapabilities, useListServers } from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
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
import { Input } from "@/components/ui/input";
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
import { stateDisplay } from "@/lib/state-display";
import { useSearchShortcut } from "@/lib/use-search-shortcut";
import { ServerIcon } from "./server-icon";
import { type ServerActions, useServerActions } from "./use-server-actions";

/** Server states that the state filter offers. */
const STATE_FILTERS = [
  "Ready",
  "Starting",
  "Connecting",
  "NeedsConfig",
  "NeedsAuth",
  "Failed",
  "Disabled",
  "Stopping",
];

/** Milliseconds between list refreshes; slice 7 replaces polling with live data. */
const POLL_MS = 5000;

/** Props of `ToolsCount`. */
type ToolsCountProps = {
  /** Server whose tool counts the cell shows. */
  server: Server;
};

/** Tools cell: enabled and total tool counts of one server, loaded from its capabilities. */
function ToolsCount({ server }: ToolsCountProps) {
  /** Cached capabilities of the server. */
  const capabilities = useGetServerCapabilities(server.id, {
    query: { refetchInterval: POLL_MS },
  });
  if (!capabilities.data || !server.capabilities.fetchedAt) {
    return <span className="text-muted-foreground">-</span>;
  }
  /** Tools with their enabled flag. */
  const tools = capabilities.data.tools ?? [];
  return (
    <span className="font-mono">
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

/** Row actions of one server: Logs, Restart, Stop or Start, Edit, and Delete. */
function RowActions({ server, actions, onDelete }: RowActionsProps) {
  return (
    <div className="flex justify-end gap-0.5">
      <Button variant="ghost" size="icon-sm" asChild>
        <Link
          to="/servers/$serverId"
          params={{ serverId: server.id }}
          search={{ tab: "logs" }}
          aria-label={`Logs of ${server.displayName}`}
        >
          <FileText />
        </Link>
      </Button>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={`Restart ${server.displayName}`}
        disabled={!server.enabled}
        onClick={() => void actions.restart(server)}
      >
        <RotateCw />
      </Button>
      {server.enabled ? (
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Stop ${server.displayName}`}
          onClick={() => void actions.stop(server)}
        >
          <Square />
        </Button>
      ) : (
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Start ${server.displayName}`}
          onClick={() => void actions.start(server)}
        >
          <Play />
        </Button>
      )}
      <Button variant="ghost" size="icon-sm" asChild>
        <Link
          to="/servers/$serverId"
          params={{ serverId: server.id }}
          search={{ tab: "settings" }}
          aria-label={`Edit ${server.displayName}`}
        >
          <Pencil />
        </Link>
      </Button>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={`Delete ${server.displayName}`}
        onClick={() => onDelete(server)}
      >
        <Trash2 />
      </Button>
    </div>
  );
}

/** Servers page: the grid with search, filters, and row actions, plus the Add server wizard. */
export function ServersPage() {
  /** Server list; it refetches every few seconds while the page is visible. */
  const servers = useListServers({ query: { refetchInterval: POLL_MS } });
  /** Lifecycle actions shared with the server header. */
  const actions = useServerActions();
  /** Navigation function for row clicks. */
  const navigate = useNavigate();
  /** Search field that the `/` key focuses. */
  const searchRef = useRef<HTMLInputElement>(null);
  useSearchShortcut(searchRef);
  /** Text typed into the search field. */
  const [search, setSearch] = useState("");
  /** Selected state filter; `all` shows every state. */
  const [stateFilter, setStateFilter] = useState("all");
  /** Selected kind filter; `all` shows every kind. */
  const [kindFilter, setKindFilter] = useState("all");
  /** True while the wizard is open. */
  const [wizardOpen, setWizardOpen] = useState(false);
  /** Server that the delete confirmation is open for. */
  const [deleting, setDeleting] = useState<Server>();

  /** Grid columns; the cell renderers read only the row and the stable actions. */
  const columns = useMemo<DataColumn<Server>[]>(
    () => [
      {
        id: "name",
        header: "Name",
        accessorFn: (row) => row.displayName,
        sortFn: "text",
        cell: ({ row }) => (
          <div className="flex items-center gap-2">
            <ServerIcon name={row.original.icon} className="size-4 shrink-0" />
            <div className="min-w-0">
              <Link
                to="/servers/$serverId"
                params={{ serverId: row.original.id }}
                search={{ tab: "overview" }}
                className="font-medium hover:underline"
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

  /** Rows after the search and both filters. */
  const rows = useMemo(() => {
    /** Lower-case search text. */
    const needle = search.trim().toLowerCase();
    return (servers.data ?? []).filter(
      (server) =>
        (stateFilter === "all" || server.status.state === stateFilter) &&
        (kindFilter === "all" || kindLabel(server.spec) === kindFilter) &&
        (needle === "" ||
          server.displayName.toLowerCase().includes(needle) ||
          server.slug.includes(needle)),
    );
  }, [servers.data, search, stateFilter, kindFilter]);

  if (!servers.data) {
    return <Skeleton className="h-64" />;
  }
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="text-xl font-semibold">Servers</h1>
        <Badge variant="secondary" aria-label={`${servers.data.length} servers`}>
          {servers.data.length}
        </Badge>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <Input
            ref={searchRef}
            type="search"
            aria-label="Search servers"
            placeholder="Search servers"
            className="w-56"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          <Select value={stateFilter} onValueChange={setStateFilter}>
            <SelectTrigger aria-label="State filter" className="w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All states</SelectItem>
              {STATE_FILTERS.map((state) => (
                <SelectItem key={state} value={state}>
                  {stateDisplay(state, true).label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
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
      <DataTable
        caption="Servers"
        columns={columns}
        data={rows}
        getRowId={(row) => row.id}
        onRowClick={(row) =>
          void navigate({
            to: "/servers/$serverId",
            params: { serverId: row.id },
            search: { tab: "overview" },
          })
        }
        empty={
          servers.data.length === 0
            ? "No servers yet. Select Add server to connect the first one."
            : "No servers match the search and filters."
        }
      />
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
