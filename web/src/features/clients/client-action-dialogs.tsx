import { useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useCallback, useState } from "react";
import {
  type Client,
  getGetClientQueryKey,
  getListClientsQueryKey,
  useDeleteClient,
  useRotateClientToken,
} from "@/api/gen/signalbox";
import { reportFailure } from "@/api/submit-error";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Chip } from "@/components/ui/badge";
import { returnFocusOf } from "@/lib/return-focus";
import { TokenDialog } from "./token-dialog";
import { ANONYMOUS_CLIENT_ID } from "./visible-clients";

/** Client action that needs a confirmation. */
export type ClientAction = "rotate" | "delete";

/** Caution "No token" chip: a client without a token cannot connect until the admin creates one. */
export function NoTokenBadge() {
  return <Chip tone="caution">No token</Chip>;
}

/** True when a client has no token: the anonymous client never has one, so it does not count. */
export function hasNoToken(client: Client): boolean {
  return client.tokenPrefix === "" && client.id !== ANONYMOUS_CLIENT_ID;
}

/** Result of `useIssueToken`. */
type IssueToken = {
  /**
   * Creates a new token for the client with `rotate-client-token` and opens the token dialog. With
   * `verb`, a failure shows a toast that names the action, for example "Creating the token";
   * without it, the promise rejects, so a confirmation can show the failure.
   */
  issue: (client: Client, verb?: string) => Promise<void>;
  /** ID of the client whose token request runs now, or undefined. */
  pendingId: string | undefined;
  /** One-time token dialog after a success, or null; render it once. */
  dialog: ReactNode;
};

/**
 * Issues client tokens: the Rotate token confirmation and the Create token button of a client
 * without a token share it. The token stays only in the state of the open token dialog.
 */
export function useIssueToken(): IssueToken {
  /** Query client that refreshes the client queries after a change. */
  const queryClient = useQueryClient();
  /** Mutation that sets a new token; the cache drops its result, which holds the token, at once. */
  const { mutateAsync, reset, isPending, variables } = useRotateClientToken({
    mutation: { gcTime: 0 },
  });
  /** Token just issued with its client and the focus target on close, or undefined while closed. */
  const [issued, setIssued] = useState<{
    clientId: string;
    token: string;
    finalFocus: () => HTMLElement | true;
  }>();
  /** Stable issue function, so memoized grid cells can call it. */
  const issue = useCallback(
    async (client: Client, verb?: string) => {
      /** Focus target on close, recorded before the pending state or the refresh re-renders the control. */
      const finalFocus = returnFocusOf(document.activeElement);
      try {
        /** Keep the one-time token out of both client queries. */
        const { token, tokenPrefix } = await mutateAsync({ id: client.id });
        /** Detail and list reads started before issuance can still report an empty prefix. */
        const detailKey = getGetClientQueryKey(client.id);
        /** List cache shared by the grid and client selectors. */
        const listKey = getListClientsQueryKey();
        await Promise.all([
          queryClient.cancelQueries({ queryKey: detailKey }),
          queryClient.cancelQueries({ queryKey: listKey }),
        ]);
        /** Preserve edits saved while the token response was in flight. */
        const withPrefix = (row: Client) => (row.id === client.id ? { ...row, tokenPrefix } : row);
        queryClient.setQueryData<Client>(detailKey, (row) => row && withPrefix(row));
        queryClient.setQueryData<Client[] | null>(listKey, (rows) => rows?.map(withPrefix));
        reset();
        setIssued({ clientId: client.id, token, finalFocus });
        void queryClient.invalidateQueries({ queryKey: detailKey });
        void queryClient.invalidateQueries({ queryKey: listKey });
      } catch (error) {
        if (verb === undefined) {
          throw error;
        }
        reportFailure(error, verb);
      }
    },
    [mutateAsync, reset, queryClient],
  );
  return {
    issue,
    pendingId: isPending ? variables?.id : undefined,
    dialog: issued ? (
      <TokenDialog
        clientId={issued.clientId}
        token={issued.token}
        finalFocus={issued.finalFocus}
        onClose={() => setIssued(undefined)}
      />
    ) : null,
  };
}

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
  /** Token issuer of the rotation, with its token dialog. */
  const tokens = useIssueToken();
  /** Mutation that deletes the client. */
  const remove = useDeleteClient();
  return (
    <>
      <ConfirmDialog
        open={client !== undefined && action === "rotate"}
        onOpenChange={(open) => !open && onClose()}
        title={`Rotate token of ${client?.name}?`}
        description="The current token stops working immediately."
        confirmLabel="Rotate token"
        onConfirm={() => (client ? tokens.issue(client) : undefined)}
      />
      <ConfirmDialog
        open={client !== undefined && action === "delete"}
        onOpenChange={(open) => !open && onClose()}
        title={`Delete client ${client?.name}?`}
        description="Its token stops working immediately."
        confirmLabel="Delete client"
        onConfirm={async () => {
          if (client) {
            await remove.mutateAsync({ id: client.id });
            await queryClient.invalidateQueries({ queryKey: getListClientsQueryKey() });
            await onDeleted?.();
            queryClient.removeQueries({ queryKey: getGetClientQueryKey(client.id) });
          }
        }}
      />
      {tokens.dialog}
    </>
  );
}
