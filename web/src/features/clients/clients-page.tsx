import { getRouteApi, Link, useNavigate } from "@tanstack/react-router";
import { Activity, KeyRound, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import {
  type Client,
  useGetCallSummary,
  useGetSettings,
  useListClients,
  useListProfiles,
} from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { EraBadge } from "@/components/era-badge";
import { LoadError } from "@/components/load-error";
import { PresenceDot } from "@/components/presence-dot";
import { RelativeTime } from "@/components/relative-time";
import { RowActionsMenu } from "@/components/row-actions-menu";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { agentLabel } from "@/lib/agent";
import { useSearchShortcut } from "@/lib/use-search-shortcut";
import { useLive } from "@/live/live-store";
import {
  type ClientAction,
  ClientActionDialogs,
  hasNoToken,
  useIssueToken,
} from "./client-action-dialogs";
import { NewClientDialog } from "./new-client-dialog";
import { TokenDialog } from "./token-dialog";
import { ANONYMOUS_CLIENT_ID, visibleClients } from "./visible-clients";

/** Route API of the client list, for its search parameters. */
const route = getRouteApi("/_app/clients/");

/**
 * One grid row: the client plus its live facts and call count. The table caches values per row
 * object, so live changes must produce new row objects instead of changing the columns.
 */
type ClientRow = Client & {
  /** Presence value: `active`, `idle`, or `offline`. */
  presence: string;
  /** Agent name, empty when unknown. */
  agentName: string;
  /** Agent version, empty when unknown. */
  agentVersion: string;
  /** Protocol era, empty when unknown. */
  era: string;
  /** RFC 3339 time of the last request, or undefined when the client has no live data. */
  lastSeen: string | undefined;
  /** Calls of the last 24 hours. */
  calls24h: number;
  /** Name of the client's profile, or the profile ID when the profile is unknown. */
  profileName: string;
};

/** Clients page: the client grid with search, the New client dialog, and the one-time token dialog. */
export function ClientsPage() {
  /** Client list. */
  const clients = useListClients();
  /** Profiles, for the Profile column. */
  const profiles = useListProfiles();
  /** Live facts of each client by ID: presence, agent, era, and last seen. */
  const liveClients = useLive((state) => state.clients);
  /** Call totals of the last 24 hours per client. */
  const summary = useGetCallSummary({ window: "24h", groupBy: "client" });
  /** Settings; the anonymous client shows only in auth mode `none`. */
  const settings = useGetSettings();
  /** Navigation function for row clicks, menu items, and the `add` search parameter. */
  const navigate = useNavigate();
  /** True while the URL asks for the New client dialog (`?add=true`). */
  const creating = route.useSearch({ select: (search) => search.add === true });
  /** Search field that the `/` key focuses. */
  const searchRef = useRef<HTMLInputElement>(null);
  useSearchShortcut(searchRef);
  /** Text typed into the search field. */
  const [search, setSearch] = useState("");
  /** ID and token of the client just created, or undefined when the token dialog is closed. */
  const [created, setCreated] = useState<{ id: string; token: string }>();
  /** Client of the last row confirmation and its action; the client stays after close for the exit fade. */
  const [confirming, setConfirming] = useState<{ client: Client; action?: ClientAction }>();
  /** Token issuer of the Create token buttons, with its token dialog. */
  const { issue, pendingId, dialog: issuedTokenDialog } = useIssueToken();
  /** Opens or closes the New client dialog through the URL, so a link can open it too. */
  const setCreating = (open: boolean) =>
    void navigate({ to: "/clients", search: open ? { add: true } : {}, replace: !open });

  /** Profile names by ID. */
  const profileNames = useMemo(
    () => new Map((profiles.data ?? []).map((profile) => [profile.id, profile.name])),
    [profiles.data],
  );
  /** Call count of the last 24 hours by client ID; a client without calls has no entry. */
  const calls24h = useMemo(
    () => new Map((summary.data?.items ?? []).map((item) => [item.clientId, item.calls])),
    [summary.data],
  );
  /** Grid columns. */
  const columns = useMemo<DataColumn<ClientRow>[]>(
    () => [
      {
        id: "name",
        header: "Name",
        accessorFn: (row) => row.name,
        sortFn: "text",
        cell: ({ row }) => (
          // One fixed block height, so rows with and without a description line up.
          <div className="flex h-9 max-w-48 min-w-0 flex-col justify-center">
            <Link
              to="/clients/$clientId"
              params={{ clientId: row.original.id }}
              search={{ tab: "overview" }}
              className="w-fit truncate font-medium hover:underline"
            >
              {row.original.name}
            </Link>
            {row.original.description ? (
              <div className="truncate text-xs text-muted-foreground">
                {row.original.description}
              </div>
            ) : null}
          </div>
        ),
      },
      {
        id: "profile",
        header: "Profile",
        accessorFn: (row) => row.profileName,
        sortFn: "text",
        meta: { hideBelow: "md" },
      },
      {
        id: "tokenPrefix",
        header: "Token",
        accessorFn: (row) => row.tokenPrefix,
        sortFn: "text",
        meta: { hideBelow: "xl" },
        cell: ({ row }) =>
          row.original.tokenPrefix ? (
            <span className="font-mono">{row.original.tokenPrefix}…</span>
          ) : hasNoToken(row.original) ? (
            // Plain text and an icon button keep the column about as narrow as a token prefix, so
            // the grid still fits at 1440 px; the row menu and the client page name the action.
            <span className="inline-flex items-center gap-1.5">
              <span className="whitespace-nowrap text-warning">No token</span>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      type="button"
                      variant="outline"
                      size="icon-xs"
                      aria-label={`Create token for ${row.original.name}`}
                      disabled={pendingId !== undefined}
                      onClick={() => void issue(row.original, "Creating the token")}
                    />
                  }
                >
                  <KeyRound aria-hidden="true" />
                </TooltipTrigger>
                <TooltipContent>Create token</TooltipContent>
              </Tooltip>
            </span>
          ) : (
            <span className="text-muted-foreground">-</span>
          ),
      },
      {
        id: "presence",
        header: "Presence",
        accessorFn: (row) => row.presence,
        sortFn: "text",
        cell: ({ row }) => <PresenceDot presence={row.original.presence} />,
      },
      {
        id: "agent",
        header: "Agent",
        accessorFn: (row) => agentLabel(row.agentName, row.agentVersion),
        sortFn: "text",
        meta: { hideBelow: "xl" },
      },
      {
        id: "era",
        header: "Era",
        accessorFn: (row) => row.era,
        sortFn: "text",
        meta: { hideBelow: "xl" },
        cell: ({ row }) => <EraBadge era={row.original.era} />,
      },
      {
        id: "lastSeen",
        header: "Last seen",
        accessorFn: (row) => row.lastSeen ?? "",
        sortFn: "text",
        meta: { hideBelow: "xl" },
        cell: ({ row }) => <RelativeTime iso={row.original.lastSeen} />,
      },
      {
        id: "calls24h",
        header: "Calls 24h",
        accessorFn: (row) => row.calls24h,
        sortFn: "basic",
        meta: { align: "end" },
        cell: ({ row }) => <span className="tabular-nums">{row.original.calls24h}</span>,
      },
      {
        id: "created",
        header: "Created",
        accessorFn: (row) => row.createdAt,
        sortFn: "text",
        meta: { hideBelow: "xl" },
        cell: ({ row }) => <RelativeTime iso={row.original.createdAt} />,
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Actions</span>,
        enableSorting: false,
        meta: { align: "end" },
        cell: ({ row }) => (
          <RowActionsMenu label={`Actions for ${row.original.name}`}>
            <DropdownMenuItem
              onSelect={() =>
                void navigate({
                  to: "/activity",
                  search: { tab: "calls", client: row.original.id, range: "24h", type: "all" },
                })
              }
            >
              <Activity aria-hidden="true" />
              View calls
            </DropdownMenuItem>
            {/* The anonymous client has no token and cannot be deleted. */}
            {row.original.id === ANONYMOUS_CLIENT_ID ? null : (
              <>
                {/* A client without a token gets its first one at once; a token rotation needs a confirmation. */}
                {hasNoToken(row.original) ? (
                  <DropdownMenuItem
                    disabled={pendingId !== undefined}
                    onSelect={() => void issue(row.original, "Creating the token")}
                  >
                    <KeyRound aria-hidden="true" />
                    Create token
                  </DropdownMenuItem>
                ) : (
                  <DropdownMenuItem
                    onSelect={() => setConfirming({ client: row.original, action: "rotate" })}
                  >
                    <KeyRound aria-hidden="true" />
                    Rotate token
                  </DropdownMenuItem>
                )}
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  variant="destructive"
                  onSelect={() => setConfirming({ client: row.original, action: "delete" })}
                >
                  <Trash2 aria-hidden="true" />
                  Delete client
                </DropdownMenuItem>
              </>
            )}
          </RowActionsMenu>
        ),
      },
    ],
    [navigate, issue, pendingId],
  );

  /** Rows after the anonymous rule and the search, with live facts and call counts added. */
  const rows = useMemo<ClientRow[]>(() => {
    /** Lower-case search text. */
    const needle = search.trim().toLowerCase();
    return visibleClients(clients.data ?? [], settings.data?.clientAuthMode)
      .filter(
        (client) =>
          needle === "" ||
          client.name.toLowerCase().includes(needle) ||
          client.description.toLowerCase().includes(needle),
      )
      .map((client) => {
        /** Live facts of the client; undefined until the gateway has seen a request. */
        const live = liveClients[client.id];
        return {
          ...client,
          presence: live?.presence ?? "offline",
          agentName: live?.agentName ?? "",
          agentVersion: live?.agentVersion ?? "",
          era: live?.era ?? "",
          lastSeen: live?.lastSeen,
          calls24h: calls24h.get(client.id) ?? 0,
          profileName: profileNames.get(client.profileId) ?? client.profileId,
        };
      });
  }, [clients.data, settings.data, search, liveClients, calls24h, profileNames]);

  if (!clients.data || !settings.data) {
    /** Queries that the grid needs. */
    const required = [clients, settings];
    if (required.some((query) => query.isError)) {
      return <LoadError queries={required} />;
    }
    return <Skeleton className="h-64" />;
  }
  return (
    <div className="grid grid-cols-1 gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="sb-title">Clients</h1>
        <Badge variant="secondary" aria-label={`${rows.length} clients`}>
          {rows.length}
        </Badge>
        <div className="ml-auto flex items-center gap-2">
          <Button
            variant="outline"
            size="icon"
            aria-label="Refresh clients"
            onClick={() => void clients.refetch()}
          >
            <RefreshCw />
          </Button>
          <Button onClick={() => setCreating(true)}>
            <Plus />
            New client
          </Button>
        </div>
      </div>
      {/* Search sits on its own row, as on the Servers page, so a phone keeps the title row whole. */}
      <search className="flex sm:justify-end">
        <Input
          ref={searchRef}
          type="search"
          aria-label="Search clients"
          placeholder="Search clients"
          className="w-full sm:w-56"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      </search>
      <DataTable
        caption="Clients"
        columns={columns}
        data={rows}
        getRowId={(row) => row.id}
        onRowClick={(row) =>
          void navigate({
            to: "/clients/$clientId",
            params: { clientId: row.id },
            search: { tab: "overview" },
          })
        }
        empty={search.trim() === "" ? "No clients yet." : "No clients match the search."}
      />
      {creating ? (
        <NewClientDialog onCreated={setCreated} onClose={() => setCreating(false)} />
      ) : null}
      {created ? (
        <TokenDialog
          clientId={created.id}
          token={created.token}
          onClose={() => setCreated(undefined)}
        />
      ) : null}
      {issuedTokenDialog}
      <ClientActionDialogs
        client={confirming?.client}
        action={confirming?.action}
        onClose={() =>
          setConfirming((current) => current && { client: current.client, action: undefined })
        }
      />
    </div>
  );
}
