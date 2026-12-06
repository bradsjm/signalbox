import { useVirtualizer } from "@tanstack/react-virtual";
import { type ReactNode, type Ref, useRef } from "react";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { cn } from "@/lib/utils";

/** Row count above which the table renders only the rows in view. */
export const VIRTUAL_ROW_LIMIT = 200;

/** Fixed height in pixels of a row; the virtualizer relies on it. */
const ROW_HEIGHT = 37;

/** Column of a feed table. */
export type FeedColumn<T> = {
  /** Stable ID of the column. */
  id: string;
  /** Header text. */
  header: string;
  /** Renders the cell of a row. */
  cell: (row: T) => ReactNode;
  /** Extra classes of the cells of the column, for example a width limit. */
  className?: string;
};

/** Props of `FeedTable`. */
type FeedTableProps<T> = {
  /** Accessible name of the table and its scroll region. */
  caption: string;
  /** Columns in display order. */
  columns: FeedColumn<T>[];
  /** Rows in display order, newest first. */
  rows: T[];
  /** Returns the stable ID of a row. */
  getId: (row: T) => string;
  /** IDs of the rows that show the new-row highlight. */
  freshIds?: ReadonlySet<string>;
  /** Called when the pointer activates a row outside its links and buttons. */
  onRowClick?: (row: T) => void;
  /** Content shown in place of the rows when there are none. */
  empty: ReactNode;
  /** Receives the scroll region element, so the owner can scroll it to the top. */
  scrollerRef?: Ref<HTMLElement>;
  /** Called on every scroll with true when the region is at the top. */
  onScrollTop?: (atTop: boolean) => void;
};

/**
 * Table of rows in a scroll region. The rows have a fixed height; above `VIRTUAL_ROW_LIMIT` rows
 * only the rows in view and a few around them render, with spacer rows for the rest. The region
 * is focusable because it scrolls.
 */
export function FeedTable<T>({
  caption,
  columns,
  rows,
  getId,
  freshIds,
  onRowClick,
  empty,
  scrollerRef,
  onScrollTop,
}: FeedTableProps<T>) {
  /** Scroll region element, which the virtualizer measures. */
  const scroller = useRef<HTMLElement | null>(null);
  /** True when the table renders only the visible rows. */
  const virtual = rows.length > VIRTUAL_ROW_LIMIT;
  /** Virtual window over the rows; it is idle with a count of zero while the table is small. */
  const virtualizer = useVirtualizer({
    count: virtual ? rows.length : 0,
    getScrollElement: () => scroller.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 10,
  });
  /** Virtual items in view, or an empty list while the table is small. */
  const items = virtual ? virtualizer.getVirtualItems() : [];
  /** Rows to render. */
  const shown = virtual ? items.map((item) => rows[item.index] as T) : rows;
  /** Height in pixels of the spacer above the rendered rows. */
  const before = items[0]?.start ?? 0;
  /** Height in pixels of the spacer below the rendered rows. */
  const after = virtual ? virtualizer.getTotalSize() - (items.at(-1)?.end ?? 0) : 0;
  return (
    <section
      aria-label={caption}
      // The region scrolls, so it takes the keyboard focus.
      // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable
      tabIndex={0}
      className="max-h-[60svh] overflow-auto rounded-lg border"
      ref={(element) => {
        scroller.current = element;
        if (typeof scrollerRef === "function") {
          scrollerRef(element);
        } else if (scrollerRef) {
          scrollerRef.current = element;
        }
      }}
      onScroll={(event) => onScrollTop?.(event.currentTarget.scrollTop < 1)}
    >
      <Table>
        <caption className="sr-only">{caption}</caption>
        <TableHeader>
          <TableRow>
            {columns.map((column) => (
              <TableHead key={column.id} scope="col">
                {column.header}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow>
              <TableCell
                colSpan={columns.length}
                className="h-24 text-center text-muted-foreground"
              >
                {empty}
              </TableCell>
            </TableRow>
          ) : null}
          {before > 0 ? (
            <TableRow aria-hidden="true" className="border-0" style={{ height: before }} />
          ) : null}
          {shown.map((row) => {
            /** ID of the row. */
            const id = getId(row);
            return (
              <TableRow
                key={id}
                data-testid={`feed-row-${id}`}
                className={cn(
                  "h-[37px]",
                  onRowClick && "cursor-pointer",
                  freshIds?.has(id) && "row-new",
                )}
                onClick={(event) => {
                  if (
                    onRowClick &&
                    !(event.target as HTMLElement).closest("a,button,input,[role=switch]")
                  ) {
                    onRowClick(row);
                  }
                }}
              >
                {columns.map((column) => (
                  <TableCell key={column.id} className={column.className}>
                    {column.cell(row)}
                  </TableCell>
                ))}
              </TableRow>
            );
          })}
          {after > 0 ? (
            <TableRow aria-hidden="true" className="border-0" style={{ height: after }} />
          ) : null}
        </TableBody>
      </Table>
    </section>
  );
}
