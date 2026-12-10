import { useBlocker } from "@tanstack/react-router";
import { type ReactNode, useCallback, useEffect, useState } from "react";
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
import { cn } from "@/lib/utils";

/**
 * Save bars whose form has unsaved changes, oldest first. Only the first one asks before a
 * navigation, so a page with two dirty forms shows one dialog.
 */
const dirtyBars: object[] = [];

/** Props of `FormActionBar`. */
type FormActionBarProps = {
  /** True while the form differs from the saved values. */
  dirty: boolean;
  /** True while a save request runs. */
  saving: boolean;
  /** Resets the form to the saved values. */
  onCancel: () => void;
  /** Text of the submit button; defaults to "Save". */
  submitLabel?: string;
  /** True when the submit button stays enabled without changes, for a form that creates an item. */
  allowPristineSubmit?: boolean;
  /** Extra buttons between Cancel and the submit button, for example "Save and restart". */
  extraActions?: ReactNode;
  /** Extra classes, for example a negative margin that lines the bar up with a padded parent. */
  className?: string;
};

/**
 * The one save bar of every edit form (Settings tabs, server settings, profile editor). It sticks
 * to the bottom of the viewport, so Save stays in reach on a long form, and it states when the
 * form has unsaved changes. On a narrow screen the buttons wrap, so the bar never widens the form.
 * Place it as the last child of the `<form>`, outside any inset group, so its top hairline is the
 * only rule above the buttons.
 *
 * While the form is dirty, the bar holds every in-app navigation until the admin answers the leave
 * dialog, and a reload or a tab close shows the browser's leave prompt. A navigation that must not
 * ask (after a successful save, create, or delete, or the login redirect of a lost session) passes
 * `ignoreBlocker: true`.
 */
export function FormActionBar({
  dirty,
  saving,
  onCancel,
  submitLabel = "Save",
  allowPristineSubmit = false,
  extraActions,
  className,
}: FormActionBarProps) {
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
      <span aria-live="polite" className="mr-auto text-xs text-muted-foreground">
        {dirty ? "Unsaved changes" : ""}
      </span>
      <Button type="button" variant="outline" disabled={!dirty || saving} onClick={onCancel}>
        Cancel
      </Button>
      {extraActions}
      <Button type="submit" disabled={saving || (!dirty && !allowPristineSubmit)}>
        {submitLabel}
      </Button>
      <AlertDialog
        open={blocker.status === "blocked"}
        onOpenChange={(open) => {
          if (!open) {
            blocker.reset?.();
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Leave without saving?</AlertDialogTitle>
            <AlertDialogDescription>Unsaved changes on this page are lost.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            {/* Not a dialog close button: the dialog closes when the blocker settles. */}
            <Button variant="destroy" onClick={() => blocker.proceed?.()}>
              Discard changes
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
