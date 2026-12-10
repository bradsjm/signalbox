import { useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useCallback, useState } from "react";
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
import { Badge } from "@/components/ui/badge";
import { TokenDialog } from "./token-dialog";
import { ANONYMOUS_CLIENT_ID } from "./visible-clients";

/** Client action that needs a confirmation. */
export type ClientAction = "rotate" | "delete";

/** Amber "No token" badge: a client without a token cannot connect until the admin creates one. */
export function NoTokenBadge() {
  return <Badge variant="warning">No token</Badge>;
}

/** True when a client has no token: the anonymous client never has one, so it does not count. */
export function hasNoToken(client: Client): boolean {
  return client.tokenPrefix === "" && client.id !== ANONYMOUS_CLIENT_ID;
}

/** Focusable controls, for the focus target after the token dialog closes. */
const FOCUSABLE =
  "a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex='-1'])";

/**
 * Returns the focus target for the token dialog close: the control that requested the token while
 * it is still on the page, else the first control of its nearest ancestor that still is. A Create
 * token button leaves the page once the client has a token, so without this the focus would fall
 * to the page body. A menu item stands for the button of its menu, which names it in
 * `aria-labelledby`. Any other control outside `main`, such as a confirmation, keeps the default.
 */
function returnFocusOf(focused: Element | null): () => HTMLElement | true {
  /** Open menu of a focused menu item. */
  const menu = focused?.closest('[role="menu"]');
  /** Control on the page that requested the token. */
  const origin = menu
    ? document.getElementById(menu.getAttribute("aria-labelledby") ?? "")
    : focused;
  /** Ancestors of the origin up to `main`, nearest first, recorded while the origin is on the page. */
  const chain: Element[] = [];
  if (origin?.closest("main")) {
    for (let node: Element | null = origin; node && node.tagName !== "MAIN"; ) {
      chain.push(node);
      node = node.parentElement;
    }
  }
  return () => {
    /** One recorded ancestor, nearest first. */
    for (const node of chain) {
      if (!node.isConnected) {
        continue;
      }
      if (node === origin && node instanceof HTMLElement) {
        return node;
      }
      /** First control inside the ancestor. */
      const target = node.querySelector<HTMLElement>(FOCUSABLE);
      if (target) {
        return target;
      }
    }
    return true;
  };
}

/** Result of `useIssueToken`. */
type IssueToken = {
  /**
   * Creates a new token for the client with `rotate-client-token` and opens the token dialog. A
   * failure shows a toast; `verb` names the action in it, for example "Creating the token".
   */
  issue: (client: Client, verb: string) => Promise<void>;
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
    async (client: Client, verb: string) => {
      /** Focus target on close, recorded before the pending state or the refresh re-renders the control. */
      const finalFocus = returnFocusOf(document.activeElement);
      try {
        /** Client with its new token. */
        const result = await mutateAsync({ id: client.id });
        reset();
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: getGetClientQueryKey(client.id) }),
          queryClient.invalidateQueries({ queryKey: getListClientsQueryKey() }),
        ]);
        setIssued({ clientId: client.id, token: result.token, finalFocus });
      } catch (error) {
        toast.error(`${verb} failed. ${error instanceof Error ? error.message : String(error)}`);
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
                if (client) {
                  await tokens.issue(client, "Rotating the token");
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
      {tokens.dialog}
    </>
  );
}
