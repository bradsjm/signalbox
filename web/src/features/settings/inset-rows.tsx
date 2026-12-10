import type { ReactNode } from "react";
import type { FieldControlProps } from "@/components/field-shell";
import { Label } from "@/components/ui/label";

/** Props of `InsetField`. */
type InsetFieldProps = {
  /** Element id of the control; the hint and error ids derive from it. */
  id: string;
  /** Visible label text. */
  label: string;
  /** Persistent help text under the label. */
  hint?: string | undefined;
  /** Error text, empty or undefined when the field is valid. */
  error?: string | undefined;
  /** Renders the compact control with the linking attributes, for example a switch or a stepper. */
  children: (props: FieldControlProps) => ReactNode;
};

/**
 * Settings row for a compact control: the label and its hint on the left, the control on the
 * right, as in the grouped rows of macOS System Settings. The control wraps under the label on a
 * narrow screen. Use `FieldShell` in an `InsetBlock` for a wide input, such as a URL or a list.
 */
export function InsetField({ id, label, hint, error, children }: InsetFieldProps) {
  return (
    <div className="sb-inset-row flex min-h-11 flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
        <Label htmlFor={id}>{label}</Label>
        <p id={`${id}-hint`} className="text-xs text-muted-foreground empty:hidden">
          {hint}
        </p>
        <p id={`${id}-error`} aria-live="polite" className="text-xs text-destructive empty:hidden">
          {error}
        </p>
      </div>
      <div className="shrink-0">
        {children({
          id,
          "aria-describedby": `${id}-hint ${id}-error`,
          "aria-invalid": Boolean(error),
        })}
      </div>
    </div>
  );
}

/** Props of `InsetBlock`. */
type InsetBlockProps = {
  /** Row content, for example a `FieldShell` with a wide input. */
  children: ReactNode;
};

/** Settings row whose content spans the row, for a wide input with its label above it. */
export function InsetBlock({ children }: InsetBlockProps) {
  // A field label in an inset row uses Body at 500 weight, like the labels of the compact rows.
  return <div className="sb-inset-row px-4 py-3 [&_[data-slot=label]]:text-sm">{children}</div>;
}

/** Props of `InsetFacts`. */
type InsetFactsProps = {
  /** Label and value of each row, in display order. */
  rows: [string, ReactNode][];
};

/** Read-only facts as grouped rows: the label on the left, the value on the right. */
export function InsetFacts({ rows }: InsetFactsProps) {
  return (
    <dl className="sb-inset-group m-0">
      {rows.map(([label, value]) => (
        <div
          key={label}
          className="sb-inset-row flex min-h-11 items-center justify-between gap-4 px-4 py-3 text-sm"
        >
          <dt className="shrink-0 text-muted-foreground">{label}</dt>
          <dd className="min-w-0 text-right break-words">{value}</dd>
        </div>
      ))}
    </dl>
  );
}
