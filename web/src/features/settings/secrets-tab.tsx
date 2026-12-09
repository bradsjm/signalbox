import { useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import {
  getListSecretsQueryKey,
  type Secret,
  useCreateSecret,
  useDeleteSecret,
  useListSecrets,
  useRenameSecret,
  useUpdateSecretValue,
} from "@/api/gen/signalbox";
import { CreateSecretBody, RenameSecretBody, UpdateSecretValueBody } from "@/api/gen/signalbox.zod";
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
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { SecretDialog } from "./secret-dialog";

/** The dialog that is open: create, update value, rename, or delete confirmation. */
type Dialog =
  | { kind: "new" }
  | { kind: "value"; secret: Secret }
  | { kind: "rename"; secret: Secret }
  | { kind: "delete"; secret: Secret };

/** Secrets tab: the secret grid and the dialogs for create, update value, rename, and delete. */
export function SecretsTab() {
  /** Query client that refreshes the list after a change. */
  const queryClient = useQueryClient();
  /** Stored secrets without their values. */
  const secrets = useListSecrets();
  /** Mutation that creates a secret. */
  const create = useCreateSecret();
  /** Mutation that replaces a secret value. */
  const updateValue = useUpdateSecretValue();
  /** Mutation that renames a secret. */
  const rename = useRenameSecret();
  /** Mutation that deletes a secret. */
  const remove = useDeleteSecret();
  /** The open dialog, or undefined when none is open. */
  const [dialog, setDialog] = useState<Dialog>();
  /** Closes the open dialog. */
  const close = () => setDialog(undefined);
  /** Reloads the secret list. */
  const refresh = () => queryClient.invalidateQueries({ queryKey: getListSecretsQueryKey() });

  if (!secrets.data) {
    return secrets.isError ? <LoadError queries={[secrets]} /> : <Skeleton className="h-40" />;
  }
  return (
    <div className="grid gap-4">
      <div>
        <Button onClick={() => setDialog({ kind: "new" })}>New secret</Button>
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>Used by</TableHead>
            <TableHead>Updated</TableHead>
            <TableHead>
              <span className="sr-only">Actions</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {secrets.data.map((secret) => {
            /** Slugs of the servers that use the secret. */
            const usedBy = secret.usedBy ?? [];
            return (
              <TableRow key={secret.id}>
                <TableCell className="font-mono">{secret.name}</TableCell>
                <TableCell className="font-mono">{usedBy.join(", ")}</TableCell>
                <TableCell>
                  <time dateTime={secret.updatedAt}>
                    {new Date(secret.updatedAt).toLocaleString()}
                  </time>
                </TableCell>
                <TableCell>
                  <div className="flex justify-end gap-1">
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={`Update value of ${secret.name}`}
                      onClick={() => setDialog({ kind: "value", secret })}
                    >
                      Update value
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={`Rename ${secret.name}`}
                      onClick={() => setDialog({ kind: "rename", secret })}
                    >
                      Rename
                    </Button>
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <Button
                            variant="ghost"
                            size="sm"
                            aria-label={`Delete ${secret.name}`}
                            aria-disabled={usedBy.length > 0}
                            className={usedBy.length > 0 ? "opacity-50" : undefined}
                            onClick={() => {
                              if (usedBy.length === 0) {
                                setDialog({ kind: "delete", secret });
                              }
                            }}
                          />
                        }
                      >
                        <Trash2 />
                        Delete
                      </TooltipTrigger>
                      {usedBy.length > 0 ? (
                        <TooltipContent>Used by {usedBy.join(", ")}</TooltipContent>
                      ) : null}
                    </Tooltip>
                  </div>
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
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
        <AlertDialog open onOpenChange={(open) => !open && close()}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Delete secret {dialog.secret.name}?</AlertDialogTitle>
              <AlertDialogDescription>
                Servers that use it stop at their next start.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                onClick={async () => {
                  try {
                    await remove.mutateAsync({ id: dialog.secret.id });
                    await refresh();
                  } catch (error) {
                    toast.error(
                      `Delete failed. ${error instanceof Error ? error.message : String(error)}`,
                    );
                  }
                }}
              >
                Delete secret
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      ) : null}
    </div>
  );
}
