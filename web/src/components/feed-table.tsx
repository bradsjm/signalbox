import { useVirtualizer } from "@tanstack/react-virtual";
import { type ReactNode, type Ref, useEffect, useMemo, useRef } from "react";
import { columnClass } from "@/components/data-table";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { formatDay } from "@/lib/format";
import { cn } from "@/lib/utils";

/** Row count above which the table renders only the rows in view. */
export const VIRTUAL_ROW_LIMIT = 200;

/** Fixed heights in pixels of a one-line row or day heading, and of a two-line row; the virtualizer relies on them. */
const ROW_HEIGHT = { single: 37, double: 53 } as const;

/** Line of the table body: a day heading, or a row. */
export type FeedLine<T> = { day: string } | { row: T };

/** Returns the lines of the rows, newest first, with a heading before the first row of each local day. */
export function feedLines<T>(rows: T[], getTime: (row: T) => string, now?: Date): FeedLine<T>[] {
  /** Heading of the day that the previous row belongs to. */
  let current = "";
  return rows.flatMap((row) => {
    /** Heading of the day of this row. */
    const day = formatDay(getTime(row), now);
    if (day === current) {
      return [{ row }];
    }
    current = day;
    return [{ day }, { row }];
  });
}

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
  /** `end` right-aligns the header and the cells, for numbers. */
  align?: "end";
  /** Hides the column below a table width, as `hideBelow` of a data table column does. */
  hideBelow?: "md" | "lg" | "xl";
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
  /** Returns the RFC 3339 time of a row, for the day headings. Keep its identity stable. */
  getTime: (row: T) => string;
  /** True when the cells hold two lines of text, which makes the rows higher. */
  twoLine?: boolean;
  /** IDs of the rows that show the new-row highlight. */
  freshIds?: ReadonlySet<string>;
  /** Called when the pointer activates a row outside its links and buttons. */
  onRowClick?: (row: T) => void;
  /** ID of the row that a details sheet shows; it gets `aria-current`, the selected tint, and scrolls into view. */
  selectedId?: string | undefined;
  /** Content shown in place of the rows when there are none. */
  empty: ReactNode;
  /** Receives the scroll region element, so the owner can scroll it to the top. */
  scrollerRef?: Ref<HTMLElement>;
  /** Called on every scroll with true when the region is at the top. */
  onScrollTop?: (atTop: boolean) => void;
};

/**
 * Table of rows in a scroll region, with a heading row before each local day, so a time of day is
 * never ambiguous. The rows have a fixed height; above `VIRTUAL_ROW_LIMIT` rows only the lines in
 * view and a few around them render, with spacer rows for the rest. The region is focusable
 * because it scrolls.
 */
export function FeedTable<T>({
  caption,
  columns,
  rows,
  getId,
  getTime,
  twoLine = false,
  freshIds,
  onRowClick,
  selectedId,
  empty,
  scrollerRef,
  onScrollTop,
}: FeedTableProps<T>) {
  /** Scroll region element, which the virtualizer measures. */
  const scroller = useRef<HTMLElement | null>(null);
  /** True when the table renders only the visible rows. */
  const virtual = rows.length > VIRTUAL_ROW_LIMIT;
  /** Rows and day headings in display order. */
  const lines = useMemo(() => feedLines(rows, getTime), [rows, getTime]);
  /** Height in pixels of one row. */
  const rowHeight = twoLine ? ROW_HEIGHT.double : ROW_HEIGHT.single;
  /** Virtual window over the lines; it is idle with a count of zero while the table is small. */
  const virtualizer = useVirtualizer({
    count: virtual ? lines.length : 0,
    getScrollElement: () => scroller.current,
    estimateSize: (index) => ("day" in (lines[index] ?? {}) ? ROW_HEIGHT.single : rowHeight),
    overscan: 10,
  });
  // The virtualizer keeps its sizes until the count changes, so another row height resets them.
  // biome-ignore lint/correctness/useExhaustiveDependencies: the row height is the trigger
  useEffect(() => virtualizer.measure(), [rowHeight, virtualizer]);
  /** Virtual items in view, or an empty list while the table is small. */
  const items = virtual ? virtualizer.getVirtualItems() : [];
  /** Lines to render. */
  const shown = virtual ? items.map((item) => lines[item.index] as FeedLine<T>) : lines;
  /** Height in pixels of the spacer above the rendered rows. */
  const before = items[0]?.start ?? 0;
  /** Height in pixels of the spacer below the rendered rows. */
  const after = virtual ? virtualizer.getTotalSize() - (items.at(-1)?.end ?? 0) : 0;
  /** Position of the line of the selected row, or -1; only its change scrolls the region. */
  const selectedIndex =
    selectedId === undefined
      ? -1
      : lines.findIndex((line) => "row" in line && getId(line.row) === selectedId);
  // Keeps the selected row in view while the details sheet steps through the rows.
  // biome-ignore lint/correctness/useExhaustiveDependencies: only a new selection scrolls, not new rows
  useEffect(() => {
    if (selectedIndex < 0) {
      return;
    }
    if (virtual) {
      virtualizer.scrollToIndex(selectedIndex, { align: "auto" });
      return;
    }
    scroller.current
      ?.querySelector(`[data-row-index="${selectedIndex}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [selectedId]);
  return (
    <section
      aria-label={caption}
      // The region scrolls, so it takes the keyboard focus.
      // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable
      tabIndex={0}
      // The region is the container whose width hides the secondary columns.
      className="@container sb-surface max-h-[60svh] overflow-auto"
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
      {/* The section scrolls both ways, so the table wrapper does not scroll on its own. */}
      <Table containerProps={{ className: "overflow-visible" }}>
        <caption className="sr-only">{caption}</caption>
        <TableHeader>
          <TableRow>
            {columns.map((column) => (
              <TableHead key={column.id} scope="col" className={columnClass(column)}>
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
          {shown.map((line, position) => {
            if ("day" in line) {
              return (
                <TableRow key={`day-${line.day}`} className="h-[37px] hover:bg-transparent">
                  <TableHead scope="colgroup" colSpan={columns.length} className="bg-muted">
                    {line.day}
                  </TableHead>
                </TableRow>
              );
            }
            /** Item of the row. */
            const { row } = line;
            /** ID of the row. */
            const id = getId(row);
            return (
              <TableRow
                key={id}
                data-testid={`feed-row-${id}`}
                data-row-index={virtual ? items[position]?.index : position}
                aria-current={selectedId === id ? "true" : undefined}
                className={cn(
                  twoLine ? "h-[53px]" : "h-[37px]",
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
                  <TableCell key={column.id} className={cn(columnClass(column), column.className)}>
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
