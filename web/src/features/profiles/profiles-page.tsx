import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { Pencil, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { type Profile, useGetSettings, useListClients, useListProfiles } from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
import { RowActionsMenu } from "@/components/row-actions-menu";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { useSearchShortcut } from "@/lib/use-search-shortcut";
import { visibleClients } from "../clients/visible-clients";
import { DeleteProfileDialog } from "./delete-profile-dialog";
import { PROFILE_PREVIEW_KEY, useProfilePreview } from "./use-profile-preview";

/** Profile with the number of clients that use it; the grid reads both from the row so sorting follows changes. */
type ProfileRow = Profile & {
  /** Number of clients that use the profile. */
  clientCount: number;
};

/** Props of `ToolCount`. */
type ToolCountProps = {
  /** Profile whose exposed tools the cell counts. */
  profile: Profile;
};

/** Tools cell: the number of tools that the rules of one profile expose now, from `preview-profile`. */
function ToolCount({ profile }: ToolCountProps) {
  /** Preview of the stored rules. */
  const preview = useProfilePreview(profile.id, profile.rules ?? []);
  if (!preview.data) {
    return <span className="text-muted-foreground">-</span>;
  }
  return <span className="tabular-nums">{preview.data.tools?.length ?? 0}</span>;
}

/** Profiles page: the profile grid with search, row actions, and the delete confirmation. */
export function ProfilesPage() {
  /** Query client that refreshes the Tools column. */
  const queryClient = useQueryClient();
  /** Profile list. */
  const profiles = useListProfiles();
  /** Clients, for the Clients column and the in-use message. */
  const clients = useListClients();
  /** Settings; the Clients column counts the anonymous client only in auth mode `none`. */
  const settings = useGetSettings();
  /** Navigation function for row clicks and the Edit menu item. */
  const navigate = useNavigate();
  /** Search field that the `/` key focuses. */
  const searchRef = useRef<HTMLInputElement>(null);
  useSearchShortcut(searchRef);
  /** Text typed into the search field. */
  const [search, setSearch] = useState("");
  /** Profile that the delete confirmation is open for. */
  const [deleting, setDeleting] = useState<Profile>();
  /** True while the delete confirmation is open. */
  const [deleteOpen, setDeleteOpen] = useState(false);

  /** Number of clients per profile ID. */
  const clientCounts = useMemo(() => {
    /** Counts under construction. */
    const counts = new Map<string, number>();
    /** One client. */
    for (const client of visibleClients(clients.data ?? [], settings.data?.clientAuthMode)) {
      counts.set(client.profileId, (counts.get(client.profileId) ?? 0) + 1);
    }
    return counts;
  }, [clients.data, settings.data]);

  /** Grid columns. */
  const columns = useMemo<DataColumn<ProfileRow>[]>(
    () => [
      {
        id: "name",
        header: "Name",
        accessorFn: (row) => row.name,
        sortFn: "text",
        cell: ({ row }) => (
          <div className="flex items-center gap-2">
            <Link
              to="/profiles/$profileId"
              params={{ profileId: row.original.id }}
              className="font-medium hover:underline"
            >
              {row.original.name}
            </Link>
            {row.original.builtIn ? <Badge variant="secondary">Built-in</Badge> : null}
          </div>
        ),
      },
      {
        id: "description",
        header: "Description",
        accessorFn: (row) => row.description,
        sortFn: "text",
        meta: { hideBelow: "md" },
      },
      {
        id: "tools",
        header: "Tools",
        enableSorting: false,
        meta: { align: "end" },
        cell: ({ row }) => <ToolCount profile={row.original} />,
      },
      {
        id: "clients",
        header: "Clients",
        accessorFn: (row) => row.clientCount,
        sortFn: "basic",
        meta: { align: "end" },
        cell: ({ row }) => <span className="tabular-nums">{row.original.clientCount}</span>,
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
                  to: "/profiles/$profileId",
                  params: { profileId: row.original.id },
                })
              }
            >
              <Pencil aria-hidden="true" />
              Edit profile
            </DropdownMenuItem>
            {row.original.builtIn ? null : (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  variant="destructive"
                  onSelect={() => {
                    setDeleting(row.original);
                    setDeleteOpen(true);
                  }}
                >
                  <Trash2 aria-hidden="true" />
                  Delete profile
                </DropdownMenuItem>
              </>
            )}
          </RowActionsMenu>
        ),
      },
    ],
    [navigate],
  );

  /** Rows after the search, with client counts added. */
  const rows = useMemo<ProfileRow[]>(() => {
    /** Lower-case search text. */
    const needle = search.trim().toLowerCase();
    return (profiles.data ?? [])
      .filter(
        (profile) =>
          needle === "" ||
          profile.name.toLowerCase().includes(needle) ||
          profile.description.toLowerCase().includes(needle),
      )
      .map((profile) => ({ ...profile, clientCount: clientCounts.get(profile.id) ?? 0 }));
  }, [profiles.data, search, clientCounts]);

  if (!profiles.data) {
    return profiles.isError ? <LoadError queries={[profiles]} /> : <Skeleton className="h-64" />;
  }
  return (
    <div className="grid grid-cols-1 gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="sb-title">Profiles</h1>
        <Badge variant="secondary" aria-label={`${profiles.data.length} profiles`}>
          {profiles.data.length}
        </Badge>
        <div className="ml-auto flex items-center gap-2">
          <Button
            variant="outline"
            size="icon"
            aria-label="Refresh profiles"
            onClick={() => {
              void profiles.refetch();
              void clients.refetch();
              // The Tools column comes from the previews, which a server change can make stale.
              void queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] });
            }}
          >
            <RefreshCw />
          </Button>
          <Button render={<Link to="/profiles/new" />}>
            <Plus />
            New profile
          </Button>
        </div>
      </div>
      {/* Search sits on its own row, as on the Servers page, so a phone keeps the title row whole. */}
      <search className="flex sm:justify-end">
        <Input
          ref={searchRef}
          type="search"
          aria-label="Search profiles"
          placeholder="Search profiles"
          className="w-full sm:w-56"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      </search>
      <DataTable
        caption="Profiles"
        columns={columns}
        data={rows}
        getRowId={(row) => row.id}
        onRowClick={(row) =>
          void navigate({ to: "/profiles/$profileId", params: { profileId: row.id } })
        }
        empty="No profiles match the search."
      />
      <DeleteProfileDialog
        profile={deleting}
        open={deleteOpen}
        clients={clients.data ?? []}
        onClose={() => setDeleteOpen(false)}
      />
    </div>
  );
}
