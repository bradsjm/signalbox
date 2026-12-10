import type * as React from "react";
import { cn } from "@/lib/utils";

/** Native accessible label element for form fields and controls. */
function Label({ className, ...props }: React.ComponentProps<"label">) {
  return (
    // biome-ignore lint/a11y/noLabelWithoutControl: htmlFor or nested control is supplied by callers
    <label
      data-slot="label"
      className={cn(
        "flex items-center gap-2 text-sm font-medium text-foreground select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:text-ink-4 peer-disabled:cursor-not-allowed peer-disabled:text-ink-4",
        className,
      )}
      {...props}
    />
  );
}

export { Label };
