import type * as React from "react";
import { cn } from "@/lib/utils";

/** Single-line text input with calibrated control borders and focus ring. */
function Input({ className, type, ...props }: React.ComponentProps<"input">) {
  return (
    <input
      type={type}
      data-slot="input"
      className={cn(
        "min-h-8.5 w-full min-w-0 rounded-sm border border-input bg-card px-2.5 py-1.5 text-sm text-foreground shadow-[inset_0_1px_1px_rgb(0_0_0/0.04)] transition-[color,border-color,box-shadow] outline-none file:inline-flex file:min-h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium file:text-foreground placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/40 disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20",
        className,
      )}
      {...props}
    />
  );
}

export { Input };
