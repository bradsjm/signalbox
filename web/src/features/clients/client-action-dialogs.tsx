import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import {
  type Client,
  getGetClientQueryKey,
  getListClientsQueryKey,
  useDeleteClient,
  useRotateClientToken,
} from "@/api/gen/signalbox";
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
import { TokenDialog } from "./token-dialog";

/** Client action that needs a confirmation. */
export type ClientAction = "rotate" | "delete";

/** Props of `ClientActionDialogs`. */
type ClientActionDialogsProps = {
  /** Client of the action, or undefined while no confirmation is open. */
  client: Client | undefined;
  /** Action to confirm, or undefined while no confirmation is open. */
  action: ClientAction | undefined;
  /** Closes the confirmation. */
  onClose: () => void;
  /** Called after the client is deleted, for example to leave its detail page. */
  onDeleted?: () => Promise<void> | void;
};

/**
 * Confirmations of the Rotate token and Delete client actions, and the one-time token dialog
 * after a rotation. The client list and the client detail page share them.
 */
export function ClientActionDialogs({
  client,
  action,
  onClose,
  onDeleted,
}: ClientActionDialogsProps) {
  /** Query client that refreshes the client queries after a change. */
  const queryClient = useQueryClient();
  /** Mutation that rotates the token; the cache drops its result, which holds the token, at once. */
  const rotate = useRotateClientToken({ mutation: { gcTime: 0 } });
  /** Mutation that deletes the client. */
  const remove = useDeleteClient();
  /** Client ID and token of the rotation just done, or undefined while the token dialog is closed. */
  const [rotated, setRotated] = useState<{ clientId: string; token: string }>();
  return (
    <>
      <AlertDialog
        open={client !== undefined && action === "rotate"}
        onOpenChange={(open) => !open && onClose()}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Rotate token of {client?.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              The current token stops working immediately.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={async () => {
                if (!client) {
                  return;
                }
                try {
                  /** Client with its new token. */
                  const result = await rotate.mutateAsync({ id: client.id });
                  rotate.reset();
                  await Promise.all([
                    queryClient.invalidateQueries({ queryKey: getGetClientQueryKey(client.id) }),
                    queryClient.invalidateQueries({ queryKey: getListClientsQueryKey() }),
                  ]);
                  setRotated({ clientId: client.id, token: result.token });
                } catch (error) {
                  toast.error(
                    `Rotating the token failed. ${error instanceof Error ? error.message : String(error)}`,
                  );
                }
              }}
            >
              Rotate token
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      <AlertDialog
        open={client !== undefined && action === "delete"}
        onOpenChange={(open) => !open && onClose()}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete client {client?.name}?</AlertDialogTitle>
            <AlertDialogDescription>Its token stops working immediately.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={async () => {
                if (!client) {
                  return;
                }
                try {
                  await remove.mutateAsync({ id: client.id });
                  await queryClient.invalidateQueries({ queryKey: getListClientsQueryKey() });
                  await onDeleted?.();
                  queryClient.removeQueries({ queryKey: getGetClientQueryKey(client.id) });
                } catch (error) {
                  toast.error(
                    `Deleting ${client.name} failed. ${error instanceof Error ? error.message : String(error)}`,
                  );
                }
              }}
            >
              Delete client
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      {rotated ? (
        <TokenDialog
          clientId={rotated.clientId}
          token={rotated.token}
          onClose={() => setRotated(undefined)}
        />
      ) : null}
    </>
  );
}
