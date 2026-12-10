import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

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
  return (
    <div
      className={cn(
        "sticky bottom-0 z-10 flex min-h-14 flex-wrap items-center justify-end gap-2 border-t border-border bg-background/85 py-3 backdrop-blur-md",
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
    </div>
  );
}
