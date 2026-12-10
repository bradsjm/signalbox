import { Autocomplete } from "@base-ui/react/autocomplete";
import { type ComponentProps, useState } from "react";
import { cn } from "@/lib/utils";

/** One suggestion of a `SuggestInput`. */
export type Suggestion = {
  /** Text that a pick puts into the input. */
  value: string;
  /** Visible text of the item. */
  label: string;
  /** Second line of the item, for example a description; empty for none. */
  detail: string;
};

/** Props of `SuggestInput`. */
type SuggestInputProps = Omit<
  ComponentProps<"input">,
  "value" | "onChange" | "defaultValue" | "children"
> & {
  /** Text of the input. */
  value: string;
  /** Receives the typed text or the value of a picked suggestion. */
  onValueChange: (value: string) => void;
  /** Suggestions for the current text; the list stays closed while it is empty. */
  items: Suggestion[];
  /** Receives true when the input gets the focus and false when it loses it. */
  onActiveChange: (active: boolean) => void;
  /** True to open the list when the input is clicked, also with empty text. */
  openOnInputClick?: boolean;
};

/**
 * Free-text input with a suggestion list (Base UI Autocomplete). The typed text always stays:
 * no item is highlighted until the arrow keys or the pointer move to it, so Enter keeps its form
 * action, and only a highlighted item replaces the text. Escape closes an open list, and on a
 * closed list it keeps the text. The caller filters the items.
 */
export function SuggestInput({
  value,
  onValueChange,
  items,
  onActiveChange,
  openOnInputClick,
  className,
  onFocus,
  onBlur,
  ...input
}: SuggestInputProps) {
  /** True while the list wants to be open; it shows only while it has items. */
  const [open, setOpen] = useState(false);
  return (
    <Autocomplete.Root
      items={items}
      // An open list hides the rest of the dialog and takes the next outside click, so a list
      // without items stays closed: Next and the other fields work at the first click.
      open={open && items.length > 0}
      onOpenChange={setOpen}
      value={value}
      onValueChange={(next, details) => {
        // Escape on a closed list would clear the text; the text stays, and Escape reaches the
        // dialog, which asks before it discards the input.
        if (details.reason === "escape-key") {
          details.cancel();
          details.allowPropagation();
          return;
        }
        onValueChange(next);
      }}
      itemToStringValue={(item: Suggestion) => item.value}
      filter={null}
      openOnInputClick={openOnInputClick}
    >
      <Autocomplete.Input
        {...input}
        onFocus={(event) => {
          onActiveChange(true);
          onFocus?.(event);
        }}
        onBlur={(event) => {
          // A lookup that answers after the focus left must not open the list.
          setOpen(false);
          onActiveChange(false);
          onBlur?.(event);
        }}
        className={cn(
          "min-h-8 w-full min-w-0 rounded-sm border border-input bg-card px-2.5 py-1 text-sm text-foreground shadow-1 transition-[color,border-color,box-shadow] duration-150 outline-none hover:border-input-hover placeholder:text-muted-foreground focus-visible:border-selection focus-visible:ring-3 focus-visible:ring-ring disabled:pointer-events-none disabled:cursor-not-allowed disabled:text-ink-4 disabled:shadow-none aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20",
          className,
        )}
      />
      <Autocomplete.Portal>
        <Autocomplete.Positioner sideOffset={6} align="start" className="z-50">
          <Autocomplete.Popup className="sb-pop-motion flex max-h-[min(22rem,var(--available-height))] w-[var(--anchor-width)] max-w-[var(--available-width)] flex-col overflow-hidden rounded-md border border-border bg-popover text-popover-foreground shadow-pop outline-none">
            <Autocomplete.List className="sb-scroll grid gap-0.5 overflow-y-auto p-1 empty:hidden">
              {(item: Suggestion) => (
                <Autocomplete.Item
                  key={item.value}
                  value={item}
                  className="flex min-h-8 w-full cursor-default items-center rounded-xs px-2.5 py-1.5 text-sm outline-hidden select-none data-highlighted:bg-accent data-highlighted:text-accent-foreground"
                >
                  <span className="grid min-w-0">
                    <span className="truncate font-mono">{item.label}</span>
                    {item.detail ? (
                      <span className="truncate text-xs text-muted-foreground">{item.detail}</span>
                    ) : null}
                  </span>
                </Autocomplete.Item>
              )}
            </Autocomplete.List>
          </Autocomplete.Popup>
        </Autocomplete.Positioner>
      </Autocomplete.Portal>
    </Autocomplete.Root>
  );
}
