import { type ReactNode, useId, useState } from "react";
import { errorMessage } from "@/api/errors";
import { bannerClass } from "@/components/banner";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";

/** Props of `ConfirmDialog`. */
type ConfirmDialogProps = {
  /** True while the dialog shows. */
  open: boolean;
  /** Receives false when the dialog closes: Cancel, Escape, or a successful confirm. */
  onOpenChange: (open: boolean) => void;
  /** Question that names the action, for example "Delete secret GITHUB_TOKEN?". */
  title: ReactNode;
  /** Consequence of the action. */
  description: ReactNode;
  /** Label of the confirm button; it names the action. */
  confirmLabel: string;
  /** Runs the action; a returned promise keeps the dialog open and busy until it settles. */
  onConfirm: () => void | Promise<void>;
  /** Look of the confirm button: Destroy (default) for a delete, rotate, or discard. */
  variant?: "destroy" | "default";
  /** Reason why the action is not possible now; the confirm button then does nothing. */
  blockedReason?: string;
  /** Extra content between the description and the buttons. */
  children?: ReactNode;
};

/**
 * Confirmation dialog of an action. While an async action runs, Confirm is busy, and Escape and
 * Cancel do nothing. On success the dialog closes; on failure it stays open and shows the error as
 * a fail banner, so the admin can retry or cancel.
 */
export function ConfirmDialog(props: ConfirmDialogProps) {
  const { open, onOpenChange, title, description, confirmLabel, onConfirm, blockedReason } = props;
  /** True while the action runs. */
  const [busy, setBusy] = useState(false);
  /** Message of the last failed action; empty when there is none. */
  const [failure, setFailure] = useState("");
  /** Id of the blocked reason, which describes the confirm button. */
  const reasonId = useId();
  /** Runs the action and closes the dialog when it succeeds. */
  const confirm = async () => {
    setBusy(true);
    setFailure("");
    try {
      await onConfirm();
      onOpenChange(false);
    } catch (error) {
      setFailure(errorMessage(error));
    } finally {
      setBusy(false);
    }
  };
  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (!busy) {
          setFailure("");
          onOpenChange(next);
        }
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        {props.children}
        {blockedReason ? (
          <p id={reasonId} className={bannerClass("caution")}>
            {blockedReason}
          </p>
        ) : null}
        {failure ? (
          <p role="alert" className={bannerClass("fail")}>
            {failure}
          </p>
        ) : null}
        <AlertDialogFooter>
          <AlertDialogCancel aria-disabled={busy}>Cancel</AlertDialogCancel>
          <Button
            variant={props.variant ?? "destroy"}
            busy={busy}
            aria-disabled={blockedReason !== undefined}
            aria-describedby={blockedReason ? reasonId : undefined}
            onClick={() => void confirm()}
          >
            {confirmLabel}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/**
 * Guards a dialog or sheet with unsaved input. An outside click does nothing; Escape, the close
 * button, and `requestClose` close at once while the input is clean and ask first while it is
 * dirty. Spread `rootProps` on the `Dialog` or `Sheet` root and render `confirm` inside it.
 */
export function useDiscardGuard({
  dirty,
  onDiscard,
  title = "Discard changes?",
  description = "The values you entered are lost.",
  confirmLabel = "Discard",
}: Partial<Pick<ConfirmDialogProps, "title" | "description" | "confirmLabel">> & {
  /** True while the dialog or sheet holds input that a close would lose. */
  dirty: boolean;
  /** Closes the dialog or sheet and drops its input. */
  onDiscard: () => void;
}) {
  /** True while the discard question shows. */
  const [asking, setAsking] = useState(false);
  /** Closes at once while clean; asks first while dirty. */
  const requestClose = () => (dirty ? setAsking(true) : onDiscard());
  return {
    /** Props of the Dialog or Sheet root. */
    rootProps: {
      disablePointerDismissal: true as const,
      onOpenChange: (open: boolean, details: { cancel: () => void }) => {
        if (!open) {
          details.cancel();
          requestClose();
        }
      },
    },
    /** Discard question; render it inside the root. */
    confirm: (
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={title}
        description={description}
        confirmLabel={confirmLabel}
        onConfirm={onDiscard}
      />
    ),
    requestClose,
  };
}
