import type { ReactNode } from "react";

/** Compact-control settings row; it moved to `field-shell.tsx`, and slice X removes this re-export. */
export { InsetField } from "@/components/field-shell";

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
