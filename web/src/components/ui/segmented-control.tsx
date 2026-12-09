import { Toggle } from "@base-ui/react/toggle";
import { ToggleGroup } from "@base-ui/react/toggle-group";
import { m } from "motion/react";
import { useId } from "react";
import { cn } from "@/lib/utils";

/** One option inside a SegmentedControl. */
export type SegmentedOption<T extends string> = {
  /** Option value. */
  value: T;
  /** Visible option label. */
  label: string;
  /** Optional count badge shown beside the label. */
  count?: number;
};

/** Props of `SegmentedControl`. */
type SegmentedControlProps<T extends string> = {
  /** Optional DOM id so field labels can associate with the group. */
  id?: string;
  /** Options in display order. */
  options: SegmentedOption<T>[];
  /** Currently selected value. */
  value: T;
  /** Called when the user selects another option. */
  onValueChange: (value: T) => void;
  /** Accessible name of the control group. */
  "aria-label": string;
  /** Optional described-by element IDs for hints and field errors. */
  "aria-describedby"?: string;
  /** Optional invalid flag forwarded from field validation. */
  "aria-invalid"?: boolean;
  /** Optional extra classes on the outer track. */
  className?: string;
  /** Compact size for dense toolbars. */
  size?: "sm" | "default";
};

/**
 * Apple-style tactile segmented control built on Base UI `ToggleGroup` with a spring-eased
 * shared-element thumb indicator from `motion`.
 */
export function SegmentedControl<T extends string>({
  id,
  options,
  value,
  onValueChange,
  "aria-label": ariaLabel,
  "aria-describedby": ariaDescribedBy,
  "aria-invalid": ariaInvalid,
  className,
  size = "default",
}: SegmentedControlProps<T>) {
  /** Unique layout group ID so sibling segmented controls animate independently. */
  const layoutId = useId();

  return (
    <ToggleGroup
      id={id}
      aria-label={ariaLabel}
      aria-describedby={ariaDescribedBy}
      aria-invalid={ariaInvalid}
      value={[value]}
      onValueChange={(next) => {
        /** First selected value; segmented controls always keep one option active. */
        const chosen = next[0] as T | undefined;
        if (chosen !== undefined && chosen !== value) {
          onValueChange(chosen);
        }
      }}
      className={cn(
        "inline-flex flex-wrap items-center gap-0.5 rounded-sm border border-border bg-muted/80 p-0.5",
        className,
      )}
    >
      {options.map((option) => {
        /** True while this segment is selected. */
        const selected = option.value === value;
        return (
          <Toggle
            key={option.value}
            value={option.value}
            className={cn(
              "relative inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-xs font-medium whitespace-nowrap transition-colors outline-none select-none focus-visible:ring-3 focus-visible:ring-ring/45 active:scale-[0.98]",
              size === "sm" ? "min-h-6.5 px-2.5 py-0.5 text-xs" : "min-h-7.5 px-3 py-1 text-xs",
              selected ? "text-foreground" : "text-muted-foreground hover:text-foreground",
            )}
          >
            {selected ? (
              <m.span
                layoutId={layoutId}
                transition={{ type: "spring", stiffness: 460, damping: 34, mass: 0.8 }}
                aria-hidden="true"
                className="absolute inset-0 rounded-xs border border-border bg-card shadow-[inset_0_1px_0_var(--specular),0_1px_2px_rgb(0_0_0/0.08)]"
              />
            ) : null}
            <span className="relative z-1 inline-flex items-center gap-1.5">
              <span>{option.label}</span>
              {option.count !== undefined ? (
                <span className="font-mono text-[0.6875rem] text-muted-foreground tabular-nums">
                  {option.count}
                </span>
              ) : null}
            </span>
          </Toggle>
        );
      })}
    </ToggleGroup>
  );
}
