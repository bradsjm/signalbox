import { Check, Loader } from "lucide-react";
import { useState } from "react";
import { CopyButton } from "@/components/copy-button";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ConnectPanel } from "@/features/connect/connect-panel";
import { agentLabel } from "@/lib/agent";
import { useLive } from "@/live/live-store";

/** Props of `TokenDialog`. */
type TokenDialogProps = {
  /** ID of the client that the token belongs to; the dialog watches its first request. */
  clientId: string;
  /** One-time token to show. The caller keeps it in state only while the dialog is open. */
  token: string;
  /** Closes the dialog; the caller then drops the token. */
  onClose: () => void;
};

/**
 * Dialog that shows a new client token once: a read-only field with a Copy button, and the
 * Connect panel with the token written into the snippets. The token lives only in the props of
 * this dialog, never in the query cache. A status line changes from waiting to connected when the
 * live stream shows a request from the client that is newer than the one known at open time.
 */
export function TokenDialog({ clientId, token, onClose }: TokenDialogProps) {
  /** Live facts of the client. */
  const live = useLive((state) => state.clients[clientId]);
  /**
   * Last seen time of the client when the dialog opened (empty when it was never seen). Comparing
   * gateway times with each other keeps a clock difference between browser and gateway harmless.
   */
  const [openedAt] = useState(() => live?.lastSeen ?? "");
  /** True once a request arrived after the dialog opened. */
  const connected = live !== undefined && live.lastSeen > openedAt;
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Client token</DialogTitle>
          <DialogDescription>Copy the token now. It is not shown again.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-1.5">
          <Label htmlFor="client-token">Token</Label>
          <div className="flex items-center gap-2">
            <Input
              id="client-token"
              readOnly
              autoComplete="off"
              spellCheck={false}
              className="font-mono"
              value={token}
              onFocus={(event) => event.currentTarget.select()}
            />
            <CopyButton text={token} label="Copy token" />
          </div>
        </div>
        <ConnectPanel token={token} />
        <p role="status" className="flex items-center gap-2 text-sm">
          {connected ? (
            <>
              <Check className="size-4 text-success" aria-hidden="true" />
              Connected: {agentLabel(live.agentName, live.agentVersion)}
              {live.era ? ` (${live.era})` : ""}
            </>
          ) : (
            <>
              <Loader className="size-4 motion-safe:animate-spin" aria-hidden="true" />
              Waiting for the first request...
            </>
          )}
        </p>
        <DialogFooter>
          <Button type="button" onClick={onClose}>
            Done
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
