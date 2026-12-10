import { useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { toast } from "sonner";
import {
  getListRegistryCredentialsQueryKey,
  type RegistryCredential,
  useCreateRegistryCredential,
  useDeleteRegistryCredential,
  useListRegistryCredentials,
  useUpdateRegistryCredential,
} from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
import { RelativeTime } from "@/components/relative-time";
import { RowActionsMenu } from "@/components/row-actions-menu";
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
import { Button } from "@/components/ui/button";
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { RegistryDialog } from "./registry-dialog";

/** The dialog that is open: add, edit, or delete confirmation. */
type Dialog =
  | { kind: "add" }
  | { kind: "edit"; credential: RegistryCredential }
  | { kind: "delete"; credential: RegistryCredential };

/**
 * Registry credentials of the Docker tab: the credential grid and the dialogs for add, edit, and
 * delete. The gateway sends a credential when it pulls an image from that registry.
 */
export function RegistriesSection() {
  /** Query client that refreshes the list after a change. */
  const queryClient = useQueryClient();
  /** Stored credentials without their passwords. */
  const registries = useListRegistryCredentials();
  /** Mutation that adds a credential. */
  const create = useCreateRegistryCredential();
  /** Mutation that replaces the fields of a credential. */
  const update = useUpdateRegistryCredential();
  /** Mutation that deletes a credential. */
  const remove = useDeleteRegistryCredential();
  /** The open dialog, or undefined when none is open. */
  const [dialog, setDialog] = useState<Dialog>();
  /** Closes the open dialog. */
  const close = () => setDialog(undefined);
  /** Reloads the credential list. */
  const refresh = () =>
    queryClient.invalidateQueries({ queryKey: getListRegistryCredentialsQueryKey() });
  /** Rows of the grid; the API returns null for an empty list. */
  const rows = useMemo(() => registries.data ?? [], [registries.data]);

  /** Grid columns. */
  const columns = useMemo<DataColumn<RegistryCredential>[]>(
    () => [
      {
        id: "registry",
        header: "Registry",
        accessorFn: (row) => row.registry,
        sortFn: "text",
        cell: ({ row }) => <span className="font-mono">{row.original.registry}</span>,
      },
      {
        id: "username",
        header: "Username",
        accessorFn: (row) => row.username,
        sortFn: "text",
      },
      {
        id: "secret",
        header: "Secret",
        accessorFn: (row) => row.secretName,
        sortFn: "text",
        meta: { hideBelow: "sm" },
        cell: ({ row }) => <span className="font-mono">{row.original.secretName}</span>,
      },
      {
        id: "updated",
        header: "Updated",
        accessorFn: (row) => row.updatedAt,
        sortFn: "text",
        meta: { hideBelow: "md" },
        cell: ({ row }) => <RelativeTime iso={row.original.updatedAt} />,
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Actions</span>,
        enableSorting: false,
        meta: { align: "end" },
        cell: ({ row }) => (
          <RowActionsMenu label={`Actions for ${row.original.registry}`}>
            <DropdownMenuItem
              onSelect={() => setDialog({ kind: "edit", credential: row.original })}
            >
              <Pencil aria-hidden="true" />
              Edit
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => setDialog({ kind: "delete", credential: row.original })}
            >
              <Trash2 aria-hidden="true" />
              Delete credential
            </DropdownMenuItem>
          </RowActionsMenu>
        ),
      },
    ],
    [],
  );

  return (
    <section aria-labelledby="registries-heading" className="grid grid-cols-1 gap-2">
      <div className="flex min-h-8 items-center justify-between gap-3 px-1">
        <h2 id="registries-heading" className="sb-heading">
          Registry credentials
        </h2>
        <Button
          variant="outline"
          size="sm"
          data-testid="add-registry-credential"
          onClick={() => setDialog({ kind: "add" })}
        >
          <Plus aria-hidden="true" />
          Add credential
        </Button>
      </div>
      {registries.data !== undefined ? (
        <DataTable
          caption="Registry credentials"
          columns={columns}
          data={rows}
          getRowId={(row) => row.id}
          empty="No registry credentials."
        />
      ) : registries.isError ? (
        <LoadError queries={[registries]} />
      ) : (
        <Skeleton className="h-32" />
      )}
      {dialog?.kind === "add" ? (
        <RegistryDialog
          title="Add registry credential"
          submitLabel="Add credential"
          onSubmit={async (values) => {
            await create.mutateAsync({ data: values });
            await refresh();
          }}
          onClose={close}
        />
      ) : null}
      {dialog?.kind === "edit" ? (
        <RegistryDialog
          title={`Edit credential for ${dialog.credential.registry}`}
          submitLabel="Save"
          initial={{
            registry: dialog.credential.registry,
            username: dialog.credential.username,
            secretId: dialog.credential.secretId,
          }}
          onSubmit={async (values) => {
            await update.mutateAsync({ id: dialog.credential.id, data: values });
            await refresh();
          }}
          onClose={close}
        />
      ) : null}
      {dialog?.kind === "delete" ? (
        <AlertDialog open onOpenChange={(open) => !open && close()}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>
                Delete the credential for {dialog.credential.registry}?
              </AlertDialogTitle>
              <AlertDialogDescription>
                Image pulls from {dialog.credential.registry} run without authentication.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                onClick={async () => {
                  try {
                    await remove.mutateAsync({ id: dialog.credential.id });
                    await refresh();
                  } catch (error) {
                    toast.error(
                      `Delete failed. ${error instanceof Error ? error.message : String(error)}`,
                    );
                  }
                }}
              >
                Delete credential
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      ) : null}
    </section>
  );
}
