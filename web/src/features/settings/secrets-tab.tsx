import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { KeyRound, Pencil, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import {
  getListSecretsQueryKey,
  type Secret,
  type Server,
  useCreateSecret,
  useDeleteSecret,
  useListSecrets,
  useListServers,
  useRenameSecret,
  useUpdateSecretValue,
} from "@/api/gen/signalbox";
import { CreateSecretBody, RenameSecretBody, UpdateSecretValueBody } from "@/api/gen/signalbox.zod";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
import { RelativeTime } from "@/components/relative-time";
import { RowActionsMenu } from "@/components/row-actions-menu";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { SecretDialog } from "./secret-dialog";

/** The dialog that is open: create, update value, rename, or delete confirmation. */
type Dialog =
  | { kind: "new" }
  | { kind: "value"; secret: Secret }
  | { kind: "rename"; secret: Secret }
  | { kind: "delete"; secret: SecretRow };

/** Grid row: the secret with the servers that use it, resolved from their slugs. */
type SecretRow = Secret & {
  /** Servers that use the secret; a slug that no listed server has keeps the slug as its name. */
  users: { slug: string; server: Server | undefined }[];
  /** Number of servers and registry credentials that use the secret; the API refuses a delete above 0. */
  useCount: number;
};

/** Props of `SecretsTab`. */
type SecretsTabProps = {
  /** ID of the secret whose value dialog a link opened; an unknown ID shows only the grid. */
  updateId: string | undefined;
  /** Called when that dialog closes, so the owner can drop the ID. */
  onUpdateClosed: () => void;
};

/** Secrets tab: the secret grid and the dialogs for create, update value, rename, and delete. */
export function SecretsTab({ updateId, onUpdateClosed }: SecretsTabProps) {
  /** Query client that refreshes the list after a change. */
  const queryClient = useQueryClient();
  /** Stored secrets without their values. */
  const secrets = useListSecrets();
  /** Servers, to show the display names of the servers that use a secret. */
  const servers = useListServers();
  /** Mutation that creates a secret; gcTime 0 drops its variables, which hold the value, after the call. */
  const create = useCreateSecret({ mutation: { gcTime: 0 } });
  /** Mutation that replaces a secret value; gcTime 0 drops its variables, which hold the value, after the call. */
  const updateValue = useUpdateSecretValue({ mutation: { gcTime: 0 } });
  /** Mutation that renames a secret. */
  const rename = useRenameSecret();
  /** Mutation that deletes a secret. */
  const remove = useDeleteSecret();
  /** The dialog that the admin opened on this tab. */
  const [opened, setDialog] = useState<Dialog>();
  /** Secret whose value dialog a link opened. */
  const linked = secrets.data?.find((secret) => secret.id === updateId);
  /** The open dialog, or undefined when none is open. */
  const dialog: Dialog | undefined =
    opened ?? (linked ? { kind: "value", secret: linked } : undefined);
  /** Closes the open dialog. */
  const close = () => {
    setDialog(undefined);
    if (updateId !== undefined) {
      onUpdateClosed();
    }
  };
  /** Reloads the secret list. */
  const refresh = () => queryClient.invalidateQueries({ queryKey: getListSecretsQueryKey() });

  /** Rows with the servers that use each secret; the API lists their slugs. */
  const rows = useMemo<SecretRow[]>(() => {
    /** Servers by slug. */
    const bySlug = new Map((servers.data ?? []).map((server) => [server.slug, server]));
    return (secrets.data ?? []).map((secret) => ({
      ...secret,
      users: (secret.usedBy ?? []).map((slug) => ({ slug, server: bySlug.get(slug) })),
      useCount: (secret.usedBy ?? []).length + (secret.usedByRegistries ?? []).length,
    }));
  }, [secrets.data, servers.data]);

  /** Grid columns. */
  const columns = useMemo<DataColumn<SecretRow>[]>(
    () => [
      {
        id: "name",
        header: "Name",
        accessorFn: (row) => row.name,
        sortFn: "text",
        cell: ({ row }) => <span className="font-mono">{row.original.name}</span>,
      },
      {
        id: "usedBy",
        header: "Used by",
        accessorFn: (row) => row.useCount,
        sortFn: "basic",
        cell: ({ row }) =>
          row.original.useCount === 0 ? (
            <span className="text-muted-foreground">-</span>
          ) : (
            <span className="flex flex-wrap gap-x-1">
              {row.original.users.map(({ slug, server }, index) => (
                <span key={slug}>
                  {server ? (
                    <Link
                      to="/servers/$serverId"
                      params={{ serverId: server.id }}
                      search={{ tab: "settings" }}
                      className="hover:underline"
                    >
                      {server.displayName}
                    </Link>
                  ) : (
                    <span className="font-mono">{slug}</span>
                  )}
                  {index < row.original.useCount - 1 ? "," : null}
                </span>
              ))}
              {(row.original.usedByRegistries ?? []).map((registry, index, list) => (
                <span key={`registry:${registry}`}>
                  <Link
                    to="/settings"
                    search={{ section: "docker" }}
                    className="font-mono hover:underline"
                  >
                    {registry}
                  </Link>
                  {index < list.length - 1 ? "," : null}
                </span>
              ))}
            </span>
          ),
      },
      {
        id: "updated",
        header: "Updated",
        accessorFn: (row) => row.updatedAt,
        sortFn: "text",
        meta: { hideBelow: "sm" },
        cell: ({ row }) => <RelativeTime iso={row.original.updatedAt} />,
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Actions</span>,
        enableSorting: false,
        meta: { align: "end" },
        cell: ({ row }) => (
          <RowActionsMenu label={`Actions for ${row.original.name}`}>
            <DropdownMenuItem onSelect={() => setDialog({ kind: "value", secret: row.original })}>
              <KeyRound aria-hidden="true" />
              Update value
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => setDialog({ kind: "rename", secret: row.original })}>
              <Pencil aria-hidden="true" />
              Rename
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            {/* A secret in use opens the dialog too, which states why the API refuses the delete. */}
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => setDialog({ kind: "delete", secret: row.original })}
            >
              <Trash2 aria-hidden="true" />
              Delete secret
            </DropdownMenuItem>
          </RowActionsMenu>
        ),
      },
    ],
    [],
  );

  if (!secrets.data) {
    return secrets.isError ? (
      <LoadError queries={[secrets]} className="max-w-2xl" />
    ) : (
      <Skeleton className="h-48 max-w-2xl" />
    );
  }
  return (
    <div className="grid max-w-2xl grid-cols-1 gap-4">
      <div className="flex justify-end">
        <Button onClick={() => setDialog({ kind: "new" })}>
          <Plus aria-hidden="true" />
          New secret
        </Button>
      </div>
      <DataTable
        caption="Secrets"
        columns={columns}
        data={rows}
        getRowId={(row) => row.id}
        empty="No secrets yet."
      />
      {dialog?.kind === "new" ? (
        <SecretDialog
          title="New secret"
          submitLabel="Create secret"
          nameSchema={CreateSecretBody.shape.name}
          valueSchema={CreateSecretBody.shape.value}
          onSubmit={async (values) => {
            await create.mutateAsync({ data: values });
            await refresh();
          }}
          onClose={close}
        />
      ) : null}
      {dialog?.kind === "value" ? (
        <SecretDialog
          title={`Update value of ${dialog.secret.name}`}
          submitLabel="Update value"
          valueLabel="New value"
          valueSchema={UpdateSecretValueBody.shape.value}
          onSubmit={async (values) => {
            await updateValue.mutateAsync({ id: dialog.secret.id, data: { value: values.value } });
            await refresh();
          }}
          onClose={close}
        />
      ) : null}
      {dialog?.kind === "rename" ? (
        <SecretDialog
          title={`Rename ${dialog.secret.name}`}
          submitLabel="Rename"
          initialName={dialog.secret.name}
          nameSchema={RenameSecretBody.shape.name}
          onSubmit={async (values) => {
            await rename.mutateAsync({ id: dialog.secret.id, data: { name: values.name } });
            await refresh();
          }}
          onClose={close}
        />
      ) : null}
      {dialog?.kind === "delete" ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => !open && close()}
          title={`Delete secret ${dialog.secret.name}?`}
          description="This cannot be undone."
          confirmLabel="Delete secret"
          blockedReason={
            dialog.secret.useCount > 0
              ? `${new Intl.ListFormat("en").format([
                  ...dialog.secret.users.map(({ slug, server }) => server?.displayName ?? slug),
                  ...(dialog.secret.usedByRegistries ?? []),
                ])} ${dialog.secret.useCount === 1 ? "uses" : "use"} this secret. Select another secret there first.`
              : undefined
          }
          onConfirm={async () => {
            await remove.mutateAsync({ id: dialog.secret.id });
            await refresh();
          }}
        />
      ) : null}
    </div>
  );
}
