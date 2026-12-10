import { Combobox as ComboboxPrimitive } from "@base-ui/react/combobox";
import { CheckIcon, ChevronDownIcon, Plus } from "lucide-react";
import { type ComponentProps, useState } from "react";
import { selectTriggerClass } from "@/components/ui/select";
import { cn } from "@/lib/utils";

/** One option of a `Combobox`. */
export type ComboboxOption = {
  /** Option value; the empty string means no value. */
  value: string;
  /** Visible option label; the search field filters by it. */
  label: string;
  /** Second line in Ink 3, for example where the option is used. */
  hint?: string;
};

/** Value of the option that creates a new entry; no real option uses it. */
const CREATE = "\u0000create";

/** Props of `Combobox`; the trigger takes the id, the ARIA attributes, and the classes. */
type ComboboxProps = Pick<
  ComponentProps<"button">,
  | "id"
  | "aria-label"
  | "aria-labelledby"
  | "aria-describedby"
  | "aria-invalid"
  | "aria-required"
  | "className"
> & {
  /** Options in display order. */
  items: ComboboxOption[];
  /** Selected value; the empty string selects the option with that value, or shows the placeholder. */
  value: string;
  /** Receives the value of the chosen option. */
  onValueChange: (value: string) => void;
  /** Text of the trigger while no option is selected. */
  placeholder: string;
  /** Accessible name and placeholder of the search field in the popup. */
  searchLabel: string;
  /** Text of the list when no option matches the search. */
  emptyText: string;
  /** Creates a new entry from the search text; it adds the create option at the end of the list. */
  onCreate?: (query: string) => void;
  /** Label of the create option for the search text. */
  createLabel?: (query: string) => string;
  /** Compact size for dense toolbars. */
  size?: "sm" | "default";
};

/**
 * Pick list with type-to-filter for more than 8 options: a trigger with the select look opens a
 * popup with a search field over the options. Use `Select` for a short list.
 */
export function Combobox({
  items,
  value,
  onValueChange,
  placeholder,
  searchLabel,
  emptyText,
  onCreate,
  createLabel = (query) => (query ? `Create "${query}"` : "Create"),
  size = "default",
  className,
  ...trigger
}: ComboboxProps) {
  /** Text of the search field. */
  const [query, setQuery] = useState("");
  /** Locale-aware text match of Base UI. */
  const { contains } = ComboboxPrimitive.useFilter();
  /** Options of the list, with the create option at the end when the caller can create. */
  const options = onCreate ? [...items, { value: CREATE, label: createLabel(query.trim()) }] : items;
  return (
    <ComboboxPrimitive.Root
      items={options}
      value={items.find((item) => item.value === value) ?? null}
      isItemEqualToValue={(item, selected) => item.value === selected.value}
      onValueChange={(item) =>
        item?.value === CREATE ? onCreate?.(query.trim()) : onValueChange(item?.value ?? "")
      }
      inputValue={query}
      onInputValueChange={setQuery}
      filter={(item, search) => item.value === CREATE || contains(item.label, search)}
    >
      <ComboboxPrimitive.Trigger
        {...trigger}
        data-size={size}
        className={cn(selectTriggerClass, className)}
      >
        <span className="truncate">
          <ComboboxPrimitive.Value placeholder={placeholder} />
        </span>
        <ComboboxPrimitive.Icon className="pointer-events-none text-muted-foreground">
          <ChevronDownIcon className="size-4" />
        </ComboboxPrimitive.Icon>
      </ComboboxPrimitive.Trigger>
      <ComboboxPrimitive.Portal>
        <ComboboxPrimitive.Positioner sideOffset={6} align="start" className="z-50">
          <ComboboxPrimitive.Popup
            aria-label={searchLabel}
            className="sb-pop-motion flex max-h-[min(22rem,var(--available-height))] w-[max(14rem,var(--anchor-width))] max-w-[var(--available-width)] flex-col overflow-hidden rounded-md border border-border bg-popover text-popover-foreground shadow-pop outline-none"
          >
            <ComboboxPrimitive.Input
              aria-label={searchLabel}
              placeholder={searchLabel}
              className="min-h-9 w-full shrink-0 border-b border-border bg-transparent px-3 text-sm text-foreground outline-none placeholder:text-muted-foreground"
            />
            <ComboboxPrimitive.Empty className="px-3 py-2 text-sm text-muted-foreground empty:hidden">
              {emptyText}
            </ComboboxPrimitive.Empty>
            <ComboboxPrimitive.List className="sb-scroll grid gap-0.5 overflow-y-auto p-1 empty:hidden">
              {(item: ComboboxOption) => (
                <ComboboxPrimitive.Item
                  key={item.value}
                  value={item}
                  className="relative flex min-h-8 w-full cursor-default items-center gap-2 rounded-xs py-1.5 pr-8 pl-2.5 text-sm outline-hidden select-none data-highlighted:bg-accent data-highlighted:text-accent-foreground [&_svg]:pointer-events-none [&_svg]:shrink-0"
                >
                  {item.value === CREATE ? <Plus className="size-4 text-muted-foreground" /> : null}
                  <span className="grid min-w-0">
                    <span className="truncate">{item.label}</span>
                    {item.hint ? (
                      <span className="truncate text-xs text-muted-foreground">{item.hint}</span>
                    ) : null}
                  </span>
                  <ComboboxPrimitive.ItemIndicator className="absolute right-2 flex size-4 items-center justify-center">
                    <CheckIcon className="size-3.5 text-link" />
                  </ComboboxPrimitive.ItemIndicator>
                </ComboboxPrimitive.Item>
              )}
            </ComboboxPrimitive.List>
          </ComboboxPrimitive.Popup>
        </ComboboxPrimitive.Positioner>
      </ComboboxPrimitive.Portal>
    </ComboboxPrimitive.Root>
  );
}
