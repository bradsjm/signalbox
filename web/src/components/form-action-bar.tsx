import { type AnyFormApi, useStore } from "@tanstack/react-form";
import { useBlocker } from "@tanstack/react-router";
import { type ReactNode, useCallback, useEffect, useState } from "react";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

/**
 * Save bars whose form has unsaved changes, oldest first. Only the first one asks before a
 * navigation, so a page with two dirty forms shows one dialog.
 */
const dirtyBars: object[] = [];

/** Props of `FormActionBar`. */
type FormActionBarProps = {
  /** TanStack form of the bar: its default-value and submit state drive the buttons. */
  form: AnyFormApi;
  /** Text of the submit button; defaults to "Save". */
  submitLabel?: string;
  /** True when the submit button acts without changes, for a form that creates an item. */
  allowPristineSubmit?: boolean;
  /** Extra buttons between Cancel and the submit button, for example "Save and restart". */
  extraActions?: ReactNode;
  /** Spinner of the submit button; false while an extra action's submit runs, so only it spins. */
  submitBusy?: boolean;
  /** Short summary of the edit before "Unsaved changes"; screen readers do not announce it. */
  status?: ReactNode;
  /** Runs on Cancel; defaults to a reset of the form to its saved values. */
  onCancel?: () => void;
  /** Extra classes, for example a negative margin that lines the bar up with a padded parent. */
  className?: string;
};

/**
 * The one save bar of every edit form (Settings tabs, server settings, profile editor). It sticks
 * to the bottom of the viewport, so Save stays in reach on a long form, and it states when the
 * form has unsaved changes. On a narrow screen the buttons wrap, so the bar never widens the form.
 * Place it as the last child of the `<form>`, outside any inset group, so its top hairline is the
 * only rule above the buttons. Save and Cancel use `aria-disabled`, never `disabled`, so they keep
 * the focus after a save, and Save is busy while the form submits.
 *
 * While the form is dirty, the bar holds every in-app navigation until the admin answers the leave
 * dialog, and a reload or a tab close shows the browser's leave prompt. A navigation that must not
 * ask (after a successful save, create, or delete, or the login redirect of a lost session) passes
 * `ignoreBlocker: true`.
 */
export function FormActionBar({
  form,
  submitLabel = "Save",
  allowPristineSubmit = false,
  extraActions,
  submitBusy,
  status,
  onCancel,
  className,
}: FormActionBarProps) {
  /** True while the form differs from its saved values. */
  const dirty = useStore(form.store, (state) => !state.isDefaultValue);
  /** True while the form submits. */
  const busy = useStore(form.store, (state) => state.isSubmitting);
  /** Identity of this bar in `dirtyBars`. */
  const [bar] = useState(() => ({}));
  // A dirty form guards navigation until it is clean or unmounts.
  useEffect(() => {
    if (!dirty) {
      return;
    }
    dirtyBars.push(bar);
    return () => {
      dirtyBars.splice(dirtyBars.indexOf(bar), 1);
    };
  }, [dirty, bar]);
  /** Returns true when this bar is the one that asks; it reads the list at navigation time. */
  const shouldBlock = useCallback(() => dirtyBars[0] === bar, [bar]);
  /** Navigation that waits for the answer of the leave dialog. */
  const blocker = useBlocker({ shouldBlockFn: shouldBlock, disabled: !dirty, withResolver: true });
  return (
    <div
      className={cn(
        "sticky bottom-0 z-10 flex min-h-14 flex-wrap items-center justify-end gap-2 border-t border-border bg-background py-3",
        className,
      )}
    >
      <span className="mr-auto flex flex-wrap gap-x-3 text-xs text-muted-foreground">
        {status}
        <span aria-live="polite">{dirty ? "Unsaved changes" : ""}</span>
      </span>
      <Button
        type="button"
        variant="outline"
        aria-disabled={!dirty || busy}
        onClick={onCancel ?? (() => form.reset())}
      >
        Cancel
      </Button>
      {extraActions}
      <Button
        type="submit"
        busy={submitBusy ?? busy}
        aria-disabled={(!dirty && !allowPristineSubmit) || busy}
      >
        {submitLabel}
      </Button>
      <ConfirmDialog
        open={blocker.status === "blocked"}
        onOpenChange={(open) => !open && blocker.reset?.()}
        title="Leave without saving?"
        description="Unsaved changes on this page are lost."
        confirmLabel="Discard changes"
        // The dialog closes when the blocker settles; the reset after the proceed does nothing.
        onConfirm={() => blocker.proceed?.()}
      />
    </div>
  );
}
