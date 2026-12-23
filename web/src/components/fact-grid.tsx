import type { ReactNode } from "react";

/** Props of `FactGrid`. */
type FactGridProps = {
  /** Label and value of each fact, in display order. */
  rows: [string, ReactNode][];
};

/**
 * Read-only facts of a detail page in a card: the label at the left of its value, in two columns
 * from a 40rem card width, so the facts take little height.
 */
export function FactGrid({ rows }: FactGridProps) {
  return (
    <div className="@container sb-surface p-4">
      <dl className="m-0 grid gap-x-8 gap-y-3 @min-[40rem]:grid-cols-2">
        {rows.map(([label, value]) => (
          <div key={label} className="grid grid-cols-[8.5rem_minmax(0,1fr)] items-baseline gap-3">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="m-0 min-w-0 wrap-anywhere">{value}</dd>
          </div>
        ))}
      </dl>
    </div>
  );
}
