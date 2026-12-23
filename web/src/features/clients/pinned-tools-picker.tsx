import { X } from "lucide-react";
import type { FieldControlProps } from "@/components/field-shell";
import { Chip } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Combobox } from "@/components/ui/combobox";
import { compactCount } from "@/lib/format";
import { type ExposureEstimate, isExposed } from "./exposure";

/** Props of `PinnedToolsPicker`. */
type PinnedToolsPickerProps = {
  /** Attributes that link the picker to its label, hint, and error. */
  control: FieldControlProps;
  /** Selected exposed tool names, sorted. */
  value: string[];
  /** Receives the new sorted selection. */
  onChange: (value: string[]) => void;
  /** Estimate of the selected profile with its tools; undefined when the API reports none. */
  estimate: ExposureEstimate | undefined;
};

/**
 * Picker for the always-direct tools of a client: a searchable list adds a tool of the profile,
 * and each selected tool is a row with a remove button. A selected tool that the profile does not
 * expose stays in the list with an "Unavailable" chip, so the admin can keep or remove it.
 */
export function PinnedToolsPicker({ control, value, onChange, estimate }: PinnedToolsPickerProps) {
  /** Tools of the profile that are not selected, with the cost of each definition. */
  const items = Object.entries(estimate?.toolBytes ?? {})
    .filter(([name]) => !value.includes(name))
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, bytes]) => ({
      value: name,
      label: name,
      hint: `≈ ${compactCount(Math.ceil(bytes / 4))} tokens`,
    }));
  return (
    <div className="grid min-w-0 gap-2">
      <Combobox
        {...control}
        className="w-full"
        items={items}
        value=""
        // Sort the selection so removing and adding a tool preserves the order.
        onValueChange={(name) => name && onChange([...value, name].sort())}
        placeholder="Add a tool"
        searchLabel="Search tools"
        emptyText={
          items.length > 0
            ? "No tools match."
            : estimate
              ? "No more tools in the profile."
              : "No tool data for this profile."
        }
      />
      {/* The count is a live region, because an added or removed row does not move the focus to it. */}
      <p
        aria-live="polite"
        className="text-xs text-muted-foreground tabular-nums empty:hidden"
        data-testid="pinned-tools-count"
      >
        {value.length > 0 ? `${value.length} selected` : null}
      </p>
      {value.length > 0 ? (
        // The list scrolls inside, so a long selection does not push the preview out of reach.
        <ul
          aria-label="Pinned tools"
          className="m-0 max-h-44 list-none overflow-y-auto rounded-sm border border-border p-0"
        >
          {value.map((name) => (
            <li
              key={name}
              className="flex min-h-9 items-center gap-2 border-b border-border py-1 pr-1 pl-2.5 last:border-b-0"
            >
              <span className="min-w-0 flex-1 font-mono text-xs break-all">{name}</span>
              {estimate && !isExposed(estimate, name) ? <Chip>Unavailable</Chip> : null}
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={`Remove ${name}`}
                onClick={(event) => {
                  /** Row that goes away with its button. */
                  const row = event.currentTarget.closest("li");
                  /** Next control for the focus: a neighbor row, or the picker after the last one. */
                  const next =
                    (row?.nextElementSibling ?? row?.previousElementSibling)?.querySelector(
                      "button",
                    ) ?? document.getElementById(control.id);
                  next?.focus();
                  onChange(value.filter((selected) => selected !== name));
                }}
              >
                <X aria-hidden="true" />
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
