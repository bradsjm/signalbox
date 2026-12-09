import { Link, useNavigate } from "@tanstack/react-router";
import { Plus, RefreshCw } from "lucide-react";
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { agentLabel } from "@/lib/agent";
import { useSearchShortcut } from "@/lib/use-search-shortcut";
import { useLive } from "@/live/live-store";
import { NewClientDialog } from "./new-client-dialog";
import { TokenDialog } from "./token-dialog";
import { visibleClients } from "./visible-clients";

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
  /** Navigation function for row clicks. */
  const navigate = useNavigate();
  /** Search field that the `/` key focuses. */
  const searchRef = useRef<HTMLInputElement>(null);
  useSearchShortcut(searchRef);
  /** Text typed into the search field. */
  const [search, setSearch] = useState("");
  /** True while the New client dialog is open. */
  const [creating, setCreating] = useState(false);
  /** ID and token of the client just created, or undefined when the token dialog is closed. */
  const [created, setCreated] = useState<{ id: string; token: string }>();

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
          <div>
            <Link
              to="/clients/$clientId"
              params={{ clientId: row.original.id }}
              search={{ tab: "overview" }}
              className="font-medium hover:underline"
            >
              {row.original.name}
            </Link>
            {row.original.description ? (
              <div className="text-xs text-muted-foreground">{row.original.description}</div>
            ) : null}
          </div>
        ),
      },
      {
        id: "profile",
        header: "Profile",
        accessorFn: (row) => row.profileName,
        sortFn: "text",
      },
      {
        id: "tokenPrefix",
        header: "Token prefix",
        accessorFn: (row) => row.tokenPrefix,
        sortFn: "text",
        cell: ({ row }) =>
          row.original.tokenPrefix ? (
            <span className="font-mono">{row.original.tokenPrefix}…</span>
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
      },
      {
        id: "era",
        header: "Era",
        accessorFn: (row) => row.era,
        sortFn: "text",
        cell: ({ row }) => <EraBadge era={row.original.era} />,
      },
      {
        id: "lastSeen",
        header: "Last seen",
        accessorFn: (row) => row.lastSeen ?? "",
        sortFn: "text",
        cell: ({ row }) => <RelativeTime iso={row.original.lastSeen} />,
      },
      {
        id: "calls24h",
        header: "Calls 24h",
        accessorFn: (row) => row.calls24h,
        sortFn: "basic",
      },
      {
        id: "created",
        header: "Created",
        accessorFn: (row) => row.createdAt,
        sortFn: "text",
        cell: ({ row }) => <RelativeTime iso={row.original.createdAt} />,
      },
    ],
    [],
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
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="text-[1.375rem] font-semibold tracking-[-0.022em]">Clients</h1>
        <Badge variant="secondary" aria-label={`${rows.length} clients`}>
          {rows.length}
        </Badge>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <Input
            ref={searchRef}
            type="search"
            aria-label="Search clients"
            placeholder="Search clients"
            className="w-56"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          <Button onClick={() => setCreating(true)}>
            <Plus />
            New client
          </Button>
          <Button
            variant="outline"
            size="icon"
            aria-label="Refresh clients"
            onClick={() => void clients.refetch()}
          >
            <RefreshCw />
          </Button>
        </div>
      </div>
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
        empty={
          search.trim() === ""
            ? "No clients yet. Select New client to create the first one."
            : "No clients match the search."
        }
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
    </div>
  );
}
