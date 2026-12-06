import { Link, useNavigate } from "@tanstack/react-router";
import { Plus, RefreshCw } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { type Client, useGetSettings, useListClients, useListProfiles } from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { RelativeTime } from "@/components/relative-time";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { useSearchShortcut } from "@/lib/use-search-shortcut";
import { NewClientDialog } from "./new-client-dialog";
import { TokenDialog } from "./token-dialog";

/** ID of the built-in anonymous client. */
export const ANONYMOUS_CLIENT_ID = "anonymous";

/** Clients page: the client grid with search, the New client dialog, and the one-time token dialog. */
export function ClientsPage() {
  /** Client list. */
  const clients = useListClients();
  /** Profiles, for the Profile column. */
  const profiles = useListProfiles();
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
  /** Token of the client just created, or undefined when the token dialog is closed. */
  const [token, setToken] = useState<string>();

  /** Profile names by ID. */
  const profileNames = useMemo(
    () => new Map((profiles.data ?? []).map((profile) => [profile.id, profile.name])),
    [profiles.data],
  );
  /** Grid columns. */
  const columns = useMemo<DataColumn<Client>[]>(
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
        accessorFn: (row) => profileNames.get(row.profileId) ?? row.profileId,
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
        id: "lastSeen",
        header: "Last seen",
        accessorFn: (row) => row.lastSeenAt ?? "",
        sortFn: "text",
        cell: ({ row }) => <RelativeTime iso={row.original.lastSeenAt} />,
      },
      {
        id: "created",
        header: "Created",
        accessorFn: (row) => row.createdAt,
        sortFn: "text",
        cell: ({ row }) => <RelativeTime iso={row.original.createdAt} />,
      },
    ],
    [profileNames],
  );

  /** Rows after the anonymous rule and the search. */
  const rows = useMemo(() => {
    /** Lower-case search text. */
    const needle = search.trim().toLowerCase();
    return (clients.data ?? []).filter(
      (client) =>
        (client.id !== ANONYMOUS_CLIENT_ID || settings.data?.clientAuthMode === "none") &&
        (needle === "" ||
          client.name.toLowerCase().includes(needle) ||
          client.description.toLowerCase().includes(needle)),
    );
  }, [clients.data, settings.data, search]);

  if (!clients.data || !settings.data) {
    return <Skeleton className="h-64" />;
  }
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="text-xl font-semibold">Clients</h1>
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
        <NewClientDialog onCreated={setToken} onClose={() => setCreating(false)} />
      ) : null}
      {token ? <TokenDialog token={token} onClose={() => setToken(undefined)} /> : null}
    </div>
  );
}
