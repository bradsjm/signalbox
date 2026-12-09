import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { Pencil, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import {
  getListProfilesQueryKey,
  type Profile,
  useDeleteProfile,
  useGetSettings,
  useListClients,
  useListProfiles,
} from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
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
import { Skeleton } from "@/components/ui/skeleton";
import { useSearchShortcut } from "@/lib/use-search-shortcut";
import { visibleClients } from "../clients/visible-clients";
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
  return <span className="font-mono">{preview.data.tools?.length ?? 0}</span>;
}

/** Profiles page: the profile grid with search, row actions, and the delete confirmation. */
export function ProfilesPage() {
  /** Query client that refreshes the list after a delete. */
  const queryClient = useQueryClient();
  /** Profile list. */
  const profiles = useListProfiles();
  /** Clients, for the Clients column and the in-use message. */
  const clients = useListClients();
  /** Settings; the Clients column counts the anonymous client only in auth mode `none`. */
  const settings = useGetSettings();
  /** Mutation that deletes a profile. */
  const remove = useDeleteProfile();
  /** Navigation function for row clicks. */
  const navigate = useNavigate();
  /** Search field that the `/` key focuses. */
  const searchRef = useRef<HTMLInputElement>(null);
  useSearchShortcut(searchRef);
  /** Text typed into the search field. */
  const [search, setSearch] = useState("");
  /** Profile that the delete confirmation is open for. */
  const [deleting, setDeleting] = useState<Profile>();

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
      },
      {
        id: "tools",
        header: "Tools",
        enableSorting: false,
        cell: ({ row }) => <ToolCount profile={row.original} />,
      },
      {
        id: "clients",
        header: "Clients",
        accessorFn: (row) => row.clientCount,
        sortFn: "basic",
        cell: ({ row }) => <span className="font-mono">{row.original.clientCount}</span>,
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Actions</span>,
        enableSorting: false,
        cell: ({ row }) => (
          <div className="flex justify-end gap-0.5">
            <Button
              variant="ghost"
              size="icon-sm"
              render={
                <Link
                  to="/profiles/$profileId"
                  params={{ profileId: row.original.id }}
                  aria-label={`Edit ${row.original.name}`}
                />
              }
            >
              <Pencil />
            </Button>
            {row.original.builtIn ? null : (
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={`Delete ${row.original.name}`}
                onClick={() => setDeleting(row.original)}
              >
                <Trash2 />
              </Button>
            )}
          </div>
        ),
      },
    ],
    [],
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
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="text-[1.375rem] font-semibold tracking-[-0.022em]">Profiles</h1>
        <Badge variant="secondary" aria-label={`${profiles.data.length} profiles`}>
          {profiles.data.length}
        </Badge>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <Input
            ref={searchRef}
            type="search"
            aria-label="Search profiles"
            placeholder="Search profiles"
            className="w-56"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          <Button render={<Link to="/profiles/new" />}>
            <Plus />
            New profile
          </Button>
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
        </div>
      </div>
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
      <AlertDialog
        open={deleting !== undefined}
        onOpenChange={(open) => !open && setDeleting(undefined)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete profile {deleting?.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              Clients must move to another profile first.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={async () => {
                if (!deleting) {
                  return;
                }
                try {
                  await remove.mutateAsync({ id: deleting.id });
                  await queryClient.invalidateQueries({ queryKey: getListProfilesQueryKey() });
                } catch (error) {
                  /** Number of clients that use the profile, including the anonymous client that the API counts too. */
                  const used = (clients.data ?? []).filter(
                    (client) => client.profileId === deleting.id,
                  ).length;
                  if (error instanceof ApiError && error.status === 409 && used > 0) {
                    toast.error(
                      `Profile is in use by ${used} ${used === 1 ? "client" : "clients"}.`,
                    );
                  } else {
                    toast.error(
                      `Deleting ${deleting.name} failed. ${error instanceof Error ? error.message : String(error)}`,
                    );
                  }
                }
              }}
            >
              Delete profile
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
