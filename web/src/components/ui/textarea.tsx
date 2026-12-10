import type * as React from "react";
import { cn } from "@/lib/utils";

/** Multi-line text input matching Input elevation and focus geometry. */
function Textarea({ className, ...props }: React.ComponentProps<"textarea">) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        "flex field-sizing-content min-h-16 w-full rounded-sm border border-input bg-card px-2.5 py-2 text-sm text-foreground shadow-1 transition-[color,border-color,box-shadow] duration-150 outline-none hover:border-input-hover read-only:bg-muted read-only:text-ink-2 placeholder:text-muted-foreground focus-visible:border-selection focus-visible:ring-3 focus-visible:ring-ring disabled:cursor-not-allowed disabled:text-ink-4 disabled:shadow-none aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20",
        className,
      )}
      {...props}
    />
  );
}

export { Textarea };
