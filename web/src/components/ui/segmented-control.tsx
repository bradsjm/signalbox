import { Radio } from "@base-ui/react/radio";
import { RadioGroup } from "@base-ui/react/radio-group";
import { type CSSProperties, useId } from "react";
import { cn } from "@/lib/utils";

/** One option inside a SegmentedControl. */
export type SegmentedOption<T extends string> = {
  /** Option value. */
  value: T;
  /** Visible option label. */
  label: string;
  /** Optional count shown beside the label. */
  count?: number;
};

/** Props of `SegmentedControl`. */
type SegmentedControlProps<T extends string> = {
  /** Optional DOM id of the group, for example the id that a field label points to. */
  id?: string;
  /** Options in display order. */
  options: SegmentedOption<T>[];
  /** Currently selected value. */
  value: T;
  /** Called when the user selects another option. */
  onValueChange: (value: T) => void;
  /** Accessible name of the control group, when no visible label names it. */
  "aria-label"?: string;
  /** Id of the visible label that names the control group. */
  "aria-labelledby"?: string;
  /** Optional described-by element IDs for hints and field errors. */
  "aria-describedby"?: string;
  /** Optional invalid flag forwarded from field validation. */
  "aria-invalid"?: boolean;
  /** Optional extra classes on the outer track. */
  className?: string;
  /** Compact size for dense toolbars. */
  size?: "sm" | "default";
  /** True when the user cannot change the choice; the control keeps showing it. */
  disabled?: boolean;
};

/**
 * Apple-style segmented control for a one-of-N choice. It is a Base UI `RadioGroup`, so screen
 * readers announce "radio, 1 of 3, selected" and arrow keys move the selection. The sliding thumb
 * is CSS anchor positioning (`.sb-segmented` in `styles.css`), so it needs no animation library
 * and it stays still when the user prefers reduced motion.
 */
export function SegmentedControl<T extends string>({
  id,
  options,
  value,
  onValueChange,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  "aria-describedby": ariaDescribedBy,
  "aria-invalid": ariaInvalid,
  className,
  size = "default",
  disabled = false,
}: SegmentedControlProps<T>) {
  /** React id that makes the anchor name of this control unique on the page. */
  const reactId = useId();
  /** Anchor name shared by the selected radio and the thumb of this control only. */
  const anchorStyle = {
    "--seg-anchor": `--seg-${reactId.replace(/[^a-zA-Z0-9_-]/g, "")}`,
  } as CSSProperties;

  return (
    <RadioGroup
      id={id}
      aria-label={ariaLabel}
      aria-labelledby={ariaLabelledBy}
      aria-describedby={ariaDescribedBy}
      aria-invalid={ariaInvalid}
      value={value}
      disabled={disabled}
      onValueChange={(next) => {
        if (next !== value) {
          onValueChange(next as T);
        }
      }}
      style={anchorStyle}
      className={cn(
        "sb-segmented inline-flex w-fit max-w-full flex-wrap items-center gap-0.5 justify-self-start rounded-sm bg-pressed p-0.5",
        ariaInvalid && "ring-1 ring-destructive",
        disabled && "[&>*]:text-ink-4",
        className,
      )}
    >
      {options.map((option) => (
        <Radio.Root
          key={option.value}
          value={option.value}
          className={cn(
            "inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-xs font-medium whitespace-nowrap text-ink-2 transition-colors outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring data-checked:text-foreground data-disabled:cursor-default",
            size === "sm" ? "min-h-6 px-2.5 py-0.5 text-xs" : "min-h-7 px-3 py-1 text-sm",
          )}
        >
          {option.label}
          {option.count !== undefined ? (
            <span className="text-2xs text-muted-foreground tabular-nums">
              {option.count}
            </span>
          ) : null}
        </Radio.Root>
      ))}
    </RadioGroup>
  );
}
