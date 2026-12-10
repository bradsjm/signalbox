import type * as React from "react";
import { cn } from "@/lib/utils";

/** Single-line text field: Panel, a Hairline Strong border, 32px high, and the Selection Blue focus ring. */
function Input({ className, type, ...props }: React.ComponentProps<"input">) {
  return (
    <input
      type={type}
      data-slot="input"
      className={cn(
        "min-h-8 w-full min-w-0 rounded-sm border border-input bg-card px-2.5 py-1 text-sm text-foreground shadow-1 transition-[color,border-color,box-shadow] duration-150 outline-none hover:border-input-hover read-only:bg-muted read-only:text-ink-2 file:inline-flex file:min-h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium file:text-foreground placeholder:text-muted-foreground focus-visible:border-selection focus-visible:ring-3 focus-visible:ring-ring disabled:pointer-events-none disabled:cursor-not-allowed disabled:text-ink-4 disabled:shadow-none aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20",
        className,
      )}
      {...props}
    />
  );
}

export { Input };
