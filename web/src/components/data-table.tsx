import {
  type ColumnDef,
  createSortedRowModel,
  metaHelper,
  type RowData,
  rowSortingFeature,
  sortFn_alphanumeric,
  sortFn_basic,
  sortFn_text,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { ChevronDown, ChevronRight, ChevronsUpDown, ChevronUp } from "lucide-react";
import { Fragment, type ReactNode, useId, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { cn } from "@/lib/utils";

/** Layout hints of one column, set in `meta` of a column definition. */
export type DataColumnMeta = {
  /** `end` right-aligns the header and cells, for numbers. */
  align?: "end";
  /**
   * Hides the column while the table is narrower than a full-width table at this viewport
   * breakpoint, so a narrow table (a phone, or a grid beside an inspector) keeps the key columns.
   */
  hideBelow?: "sm" | "md" | "lg" | "xl";
};

/**
 * Classes that hide a column below each table width; literal strings so Tailwind generates them.
 * Each width is the width of a full-width table at the viewport breakpoint of the same name.
 */
const HIDE_BELOW: Record<NonNullable<DataColumnMeta["hideBelow"]>, string> = {
  sm: "hidden @min-[36rem]:table-cell",
  md: "hidden @min-[41rem]:table-cell",
  lg: "hidden @min-[56rem]:table-cell",
  xl: "hidden @min-[62rem]:table-cell",
};

/**
 * Returns the alignment and visibility classes of a column from its meta. The table wrapper must
 * be an `@container`, because the visibility classes query its width.
 */
export function columnClass(meta: DataColumnMeta | undefined): string | undefined {
  if (!meta) {
    return undefined;
  }
  return cn(meta.align === "end" && "text-right", meta.hideBelow && HIDE_BELOW[meta.hideBelow]);
}

/** Table features of every data table: client-side sorting with the text, alphanumeric, and basic comparators. */
const features = tableFeatures({
  rowSortingFeature,
  columnMeta: metaHelper<DataColumnMeta>(),
  sortedRowModel: createSortedRowModel(),
  sortFns: { alphanumeric: sortFn_alphanumeric, text: sortFn_text, basic: sortFn_basic },
});

/** Column definition of a data table row type. */
export type DataColumn<TData extends RowData> = ColumnDef<typeof features, TData>;

/** Props of `DataTable`. */
type DataTableProps<TData extends RowData> = {
  /** Accessible name of the table; it renders as a visually hidden caption. */
  caption: string;
  /** Column definitions; a column with `enableSorting: false` has a plain header. */
  columns: DataColumn<TData>[];
  /** Row data; keep the array identity stable between renders. */
  data: TData[];
  /** Returns the stable ID of a row. */
  getRowId: (row: TData) => string;
  /** Called when the pointer activates a row outside its links and buttons; keyboard users use the row links. */
  onRowClick?: (row: TData) => void;
  /** ID of the row that a side inspector shows; that row gets `aria-current` and the selected tint. */
  selectedId?: string;
  /** Content shown in place of the rows when `data` is empty. */
  empty: ReactNode;
  /** Renders the detail of an expanded row; when set, each row gets an expand button. */
  renderExpanded?: (row: TData) => ReactNode;
  /** Accessible label of the expand button of a row. */
  expandLabel?: (row: TData) => string;
  /** Test ID of the expand button of a row, for end-to-end tests. */
  expandTestId?: (row: TData) => string;
};

/** Props of `SortIcon`. */
type SortIconProps = {
  /** Current sort direction of the column, or false when unsorted. */
  direction: false | "asc" | "desc";
};

/** Sort direction icon of a header; decorative, the state is on the `aria-sort` attribute of the header. */
function SortIcon({ direction }: SortIconProps) {
  if (direction === "asc") {
    return <ChevronUp className="size-3.5" aria-hidden="true" />;
  }
  if (direction === "desc") {
    return <ChevronDown className="size-3.5" aria-hidden="true" />;
  }
  return <ChevronsUpDown className="size-3.5 text-ink-4" aria-hidden="true" />;
}

/**
 * Sortable grid on TanStack Table. Each sortable header holds a button, and only the sorted
 * column carries `aria-sort`. Rows keep their React identity while sorting, so focus and
 * expanded state stay with the row.
 */
export function DataTable<TData extends RowData>({
  caption,
  columns,
  data,
  getRowId,
  onRowClick,
  selectedId,
  empty,
  renderExpanded,
  expandLabel,
  expandTestId,
}: DataTableProps<TData>) {
  /** Table instance with the sorted row model. */
  const table = useTable<typeof features, TData>({ features, columns, data, getRowId });
  /** IDs of the expanded rows. */
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  /** Base ID for the expanded panels. */
  const baseId = useId();
  /** Rows after sorting. */
  const rows = table.getRowModel().rows;
  /** Number of rendered columns, for the spanning cells. */
  const columnCount = columns.length + (renderExpanded ? 1 : 0);
  return (
    // `min-w-0` lets the surface shrink in a grid or flex parent, so a wide table scrolls inside it.
    // The surface is the container whose width hides the secondary columns.
    <div className="@container sb-surface min-w-0 overflow-clip">
      <Table
        // The wrapper scrolls sideways on narrow screens, so it is a named, focusable region.
        containerProps={{
          role: "region",
          "aria-label": caption,
          tabIndex: 0,
          className:
            "outline-none focus-visible:ring-3 focus-visible:ring-ring focus-visible:ring-inset",
        }}
      >
        <caption className="sr-only">{caption}</caption>
        <TableHeader>
          {table.getHeaderGroups().map((group) => (
            <TableRow key={group.id}>
              {renderExpanded ? (
                <TableHead scope="col" className="w-8">
                  <span className="sr-only">Expand</span>
                </TableHead>
              ) : null}
              {group.headers.map((header) => {
                /** Sort direction of the header column, or false when unsorted. */
                const direction = header.column.getIsSorted();
                /** True when the column can sort. */
                const sortable = header.column.getCanSort();
                /** Layout hints of the header column. */
                const meta = header.column.columnDef.meta;
                return (
                  <TableHead
                    key={header.id}
                    scope="col"
                    className={columnClass(meta)}
                    aria-sort={
                      direction === "asc"
                        ? "ascending"
                        : direction === "desc"
                          ? "descending"
                          : undefined
                    }
                  >
                    {header.isPlaceholder ? null : sortable ? (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        aria-description="Sortable"
                        className={cn(
                          "h-7 min-h-7 gap-1 px-2",
                          meta?.align === "end" ? "-mr-2" : "-ml-2",
                        )}
                        onClick={header.column.getToggleSortingHandler()}
                      >
                        <table.FlexRender header={header} />
                        <SortIcon direction={direction} />
                      </Button>
                    ) : (
                      <table.FlexRender header={header} />
                    )}
                  </TableHead>
                );
              })}
            </TableRow>
          ))}
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow>
              <TableCell colSpan={columnCount} className="h-24 text-center text-muted-foreground">
                {empty}
              </TableCell>
            </TableRow>
          ) : null}
          {rows.map((row) => {
            /** True when the row detail is open. */
            const open = expanded.has(row.id);
            /** ID of the detail panel of the row. */
            const panelId = `${baseId}-${row.id}`;
            return (
              <Fragment key={row.id}>
                <TableRow
                  aria-current={selectedId === row.id ? "true" : undefined}
                  className={onRowClick ? "cursor-pointer" : undefined}
                  onClick={(event) => {
                    if (
                      onRowClick &&
                      event.currentTarget.contains(event.target as Node) &&
                      !(event.target as HTMLElement).closest(
                        "a,button,input,[role=switch],[role=menuitem],[role=menu]",
                      )
                    ) {
                      onRowClick(row.original);
                    }
                  }}
                >
                  {renderExpanded ? (
                    <TableCell>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={expandLabel?.(row.original) ?? "Expand row"}
                        data-testid={expandTestId?.(row.original)}
                        aria-expanded={open}
                        aria-controls={open ? panelId : undefined}
                        onClick={() =>
                          setExpanded((current) => {
                            /** Copy of the expanded set with this row toggled. */
                            const next = new Set(current);
                            if (!next.delete(row.id)) {
                              next.add(row.id);
                            }
                            return next;
                          })
                        }
                      >
                        {open ? <ChevronDown /> : <ChevronRight />}
                      </Button>
                    </TableCell>
                  ) : null}
                  {row.getAllCells().map((cell) => (
                    <TableCell key={cell.id} className={columnClass(cell.column.columnDef.meta)}>
                      <table.FlexRender cell={cell} />
                    </TableCell>
                  ))}
                </TableRow>
                {renderExpanded && open ? (
                  <TableRow>
                    <TableCell id={panelId} colSpan={columnCount} className="bg-muted p-4">
                      {renderExpanded(row.original)}
                    </TableCell>
                  </TableRow>
                ) : null}
              </Fragment>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}
