import { Check, Loader } from "lucide-react";
import { useEffect, useState } from "react";
import { useDiscardGuard } from "@/components/confirm-dialog";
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
import { useLive, useLiveStatus } from "@/live/live-store";

/** Props of `TokenDialog`. */
type TokenDialogProps = {
  /** ID of the client that the token belongs to; the dialog watches its first request. */
  clientId: string;
  /** One-time token to show. The caller keeps it in state only while the dialog is open. */
  token: string;
  /** Closes the dialog; the caller then drops the token. */
  onClose: () => void;
  /** Element that takes the focus when the dialog closes; undefined keeps the default return. */
  finalFocus?: () => HTMLElement | true;
};

/**
 * Dialog that shows a new client token once: a read-only field with a Copy button, and the
 * Connect panel with the token written into the snippets. The token lives only in the props of
 * this dialog, never in the query cache. A status line changes from waiting to connected when the
 * live stream shows a request from the client that is newer than the one known at open time.
 * An outside click does nothing, and a close before a copy of the token (the token field, its Copy
 * button, or a snippet that holds the token) asks first, because a lost token means a rotation.
 */
export function TokenDialog({ clientId, token, onClose, finalFocus }: TokenDialogProps) {
  /** Live facts of the client. */
  const live = useLive((state) => state.clients[clientId]);
  /** Status of the live stream; the baseline below waits for live data. */
  const status = useLiveStatus();
  /** Last seen time of the client in ms, parsed so that time zone offsets compare correctly. */
  const lastSeenMs = live ? Date.parse(live.lastSeen) || 0 : 0;
  /**
   * Last seen time in ms when live data first became available after the dialog opened, or null
   * before that. Comparing gateway times with each other keeps a clock difference between browser
   * and gateway harmless; waiting for live data keeps an empty store from counting as never seen.
   */
  const [baselineMs, setBaselineMs] = useState<number | null>(null);
  useEffect(() => {
    if (baselineMs === null && status === "live") {
      setBaselineMs(lastSeenMs);
    }
  }, [baselineMs, status, lastSeenMs]);
  /** True once a request arrived after the baseline. */
  const connected = live !== undefined && baselineMs !== null && lastSeenMs > baselineMs;
  /** True after the first copy of the token. */
  const [copied, setCopied] = useState(false);
  /** Close guard that asks before the admin leaves without a copy of the token. */
  const guard = useDiscardGuard({
    dirty: !copied,
    onDiscard: onClose,
    title: "Close without copying?",
    description: "The token is not shown again.",
    confirmLabel: "Close",
  });
  return (
    <Dialog open {...guard.rootProps}>
      <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-2xl" finalFocus={finalFocus}>
        <DialogHeader>
          <DialogTitle>Client token</DialogTitle>
          <DialogDescription>Copy the token now. It is not shown again.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-1.5">
          <Label htmlFor="client-token">Token</Label>
          <div className="flex items-center gap-2" onCopy={() => setCopied(true)}>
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
        {/* A snippet copy counts only while the shown snippets hold the token (not in env mode). */}
        <div
          className="contents"
          onCopy={(event) => event.currentTarget.textContent?.includes(token) && setCopied(true)}
        >
          <ConnectPanel token={token} />
        </div>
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
          <Button type="button" onClick={guard.requestClose}>
            Done
          </Button>
        </DialogFooter>
        {guard.confirm}
      </DialogContent>
    </Dialog>
  );
}
