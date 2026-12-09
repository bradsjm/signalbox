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
        className={cn("w-full caption-bottom text-[0.8125rem] tabular-nums", className)}
        {...props}
      />
    </div>
  );
}

/** Table header group with subtle chrome background. */
function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
  return (
    <thead
      data-slot="table-header"
      className={cn("bg-muted/45 [&_tr]:border-b [&_tr]:border-border", className)}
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

/** Table footer summary row group. */
function TableFooter({ className, ...props }: React.ComponentProps<"tfoot">) {
  return (
    <tfoot
      data-slot="table-footer"
      className={cn(
        "border-t border-border bg-muted/40 font-medium [&>tr]:last:border-b-0",
        className,
      )}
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
        "border-b border-border transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_3.5%,transparent)] has-aria-expanded:bg-muted/40 aria-[current=true]:bg-[color-mix(in_oklab,var(--primary)_10%,transparent)] aria-[current=true]:hover:bg-[color-mix(in_oklab,var(--primary)_12%,transparent)]",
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
        "min-h-9 px-3 py-2 text-left align-middle text-xs font-medium whitespace-nowrap text-muted-foreground [&:has([role=checkbox])]:pr-0",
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
      className={cn("px-3 py-2.5 align-middle whitespace-nowrap [&:has([role=checkbox])]:pr-0", className)}
      {...props}
    />
  );
}

/** Table caption slot. */
function TableCaption({ className, ...props }: React.ComponentProps<"caption">) {
  return (
    <caption
      data-slot="table-caption"
      className={cn("mt-4 text-xs text-muted-foreground", className)}
      {...props}
    />
  );
}

export { Table, TableBody, TableCaption, TableCell, TableFooter, TableHead, TableHeader, TableRow };
