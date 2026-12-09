import { NumberField as NumberFieldPrimitive } from "@base-ui/react/number-field";
import { Minus, Plus } from "lucide-react";
import type * as React from "react";
import { cn } from "@/lib/utils";

/** Props of `NumberStepper`. */
type NumberStepperProps = Omit<
  React.ComponentProps<typeof NumberFieldPrimitive.Root>,
  "children"
> & {
  /** Input element ID matching an external label's `htmlFor`. */
  id?: string;
  /** Optional unit suffix shown inside the field, e.g. `MiB` or `ms`. */
  unit?: string;
  /** Accessible name when no external `<label>` points to `id`. */
  "aria-label"?: string;
  /** Optional error state. */
  "aria-invalid"?: boolean;
  /** Optional described-by element IDs. */
  "aria-describedby"?: string;
  /** Extra classes for the group wrapper. */
  className?: string;
};

/**
 * Tactile numeric stepper built on Base UI `NumberField` with decrement/increment buttons,
 * tabular numerals, and optional unit display.
 */
export function NumberStepper({
  id,
  unit,
  "aria-label": ariaLabel,
  "aria-invalid": ariaInvalid,
  "aria-describedby": ariaDescribedBy,
  className,
  ...props
}: NumberStepperProps) {
  return (
    <NumberFieldPrimitive.Root id={id} {...props} className={cn("inline-flex", className)}>
      <NumberFieldPrimitive.Group className="inline-flex min-h-8.5 items-center overflow-hidden rounded-sm border border-input bg-card shadow-[inset_0_1px_0_var(--specular),0_1px_2px_rgb(0_0_0/0.04)] focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/40 has-aria-invalid:border-destructive has-aria-invalid:ring-3 has-aria-invalid:ring-destructive/20">
        <NumberFieldPrimitive.Decrement
          aria-label="Decrease value"
          className="inline-flex size-8.5 shrink-0 cursor-pointer items-center justify-center border-r border-border text-muted-foreground transition-colors hover:bg-muted/70 hover:text-foreground disabled:pointer-events-none disabled:opacity-40"
        >
          <Minus className="size-3.5" aria-hidden="true" />
        </NumberFieldPrimitive.Decrement>
        <div className="flex items-center gap-1 px-2">
          <NumberFieldPrimitive.Input
            aria-label={ariaLabel}
            aria-invalid={ariaInvalid}
            aria-describedby={ariaDescribedBy}
            className="w-16 bg-transparent text-center font-mono text-sm text-foreground tabular-nums outline-none"
          />
          {unit ? <span className="text-xs text-muted-foreground select-none">{unit}</span> : null}
        </div>
        <NumberFieldPrimitive.Increment
          aria-label="Increase value"
          className="inline-flex size-8.5 shrink-0 cursor-pointer items-center justify-center border-l border-border text-muted-foreground transition-colors hover:bg-muted/70 hover:text-foreground disabled:pointer-events-none disabled:opacity-40"
        >
          <Plus className="size-3.5" aria-hidden="true" />
        </NumberFieldPrimitive.Increment>
      </NumberFieldPrimitive.Group>
    </NumberFieldPrimitive.Root>
  );
}
