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

/** Props of `TokenDialog`. */
type TokenDialogProps = {
  /** One-time token to show. The caller keeps it in state only while the dialog is open. */
  token: string;
  /** Closes the dialog; the caller then drops the token. */
  onClose: () => void;
};

/**
 * Dialog that shows a new client token once: a read-only field with a Copy button, and the
 * Connect panel with the token written into the snippets. The token lives only in the props of
 * this dialog, never in the query cache.
 */
export function TokenDialog({ token, onClose }: TokenDialogProps) {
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
        <DialogFooter>
          <Button type="button" onClick={onClose}>
            Done
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
