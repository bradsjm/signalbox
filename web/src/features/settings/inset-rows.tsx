import { TriangleAlert } from "lucide-react";
import type { PropsWithChildren, ReactNode } from "react";

/**
 * Caution line of the Advice Is Amber Rule: a 14px warning triangle and the text in the warning
 * tone. It is a span, so it also fits in the hint paragraph of a field.
 */
export function CautionLine({ children }: PropsWithChildren) {
  return (
    <span className="flex items-start gap-1.5 text-xs text-warning">
      <TriangleAlert className="mt-px size-3.5 shrink-0" aria-hidden="true" />
      <span>{children}</span>
    </span>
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
