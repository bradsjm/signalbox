import type * as React from "react";
import { cn } from "@/lib/utils";

/**
 * Responsive table wrapper with calm hairline borders and tabular numbers. The wrapper is the
 * sideways scroll region; `containerProps` lets a caller make it a named, focusable region.
 */
function Table({
  className,
  containerProps,
  ...props
}: React.ComponentProps<"table"> & {
  /** Attributes of the scrolling wrapper, for example `tabIndex` and `aria-label`. */
  containerProps?: React.ComponentProps<"div">;
}) {
  return (
    <div
      data-slot="table-container"
      {...containerProps}
      className={cn("relative w-full overflow-x-auto overscroll-x-contain", containerProps?.className)}
    >
      <table
        data-slot="table"
        className={cn("w-full caption-bottom text-sm tabular-nums", className)}
        {...props}
      />
    </div>
  );
}

/** Table header group: Panel with a hairline under the header row. */
function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
  return (
    <thead
      data-slot="table-header"
      className={cn("bg-card [&_tr]:border-b [&_tr]:border-border", className)}
      {...props}
    />
  );
}

/** Table body rows. */
function TableBody({ className, ...props }: React.ComponentProps<"tbody">) {
  return (
    <tbody
      data-slot="table-body"
      className={cn("[&_tr:last-child]:border-0", className)}
      {...props}
    />
  );
}

/** Single table row with calm hover highlight; `aria-current="true"` marks the row shown in a side inspector. */
function TableRow({ className, ...props }: React.ComponentProps<"tr">) {
  return (
    <tr
      data-slot="table-row"
      className={cn(
        "border-b border-border transition-colors hover:bg-muted has-aria-expanded:bg-muted aria-[current=true]:bg-selection-soft aria-[current=true]:hover:bg-selection-soft",
        className,
      )}
      {...props}
    />
  );
}

/** Table column header cell. */
function TableHead({ className, ...props }: React.ComponentProps<"th">) {
  return (
    <th
      data-slot="table-head"
      className={cn(
        "h-8 px-3 py-1 text-left align-middle text-xs font-medium whitespace-nowrap text-muted-foreground [&:has([role=checkbox])]:pr-0",
        className,
      )}
      {...props}
    />
  );
}

/** Table body cell. */
function TableCell({ className, ...props }: React.ComponentProps<"td">) {
  return (
    <td
      data-slot="table-cell"
      className={cn("px-3 py-2 align-middle whitespace-nowrap [&:has([role=checkbox])]:pr-0", className)}
      {...props}
    />
  );
}

export {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
};
