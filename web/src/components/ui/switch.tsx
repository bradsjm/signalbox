import { Switch as SwitchPrimitive } from "@base-ui/react/switch";
import type * as React from "react";
import { cn } from "@/lib/utils";

/**
 * Switch: a 32px by 18px track with a white thumb. Off is Pressed Fill with an Ink 3 border, which
 * keeps the 3:1 contrast of a control edge (WCAG 1.4.11). On is Selection Blue.
 */
function Switch({
  className,
  size = "default",
  ...props
}: React.ComponentProps<typeof SwitchPrimitive.Root> & {
  size?: "sm" | "default";
}) {
  return (
    <SwitchPrimitive.Root
      data-slot="switch"
      data-size={size}
      className={cn(
        "peer group/switch relative inline-flex shrink-0 cursor-pointer items-center rounded-full border p-px align-middle transition-colors duration-150 outline-none after:absolute after:-inset-x-3 after:-inset-y-2 focus-visible:ring-3 focus-visible:ring-ring aria-invalid:ring-3 aria-invalid:ring-destructive/25 data-[size=default]:h-4.5 data-[size=default]:w-8 data-[size=sm]:h-4 data-[size=sm]:w-7 data-checked:border-selection data-checked:bg-selection data-unchecked:border-muted-foreground data-unchecked:bg-pressed data-disabled:cursor-not-allowed data-disabled:opacity-50",
        className,
      )}
      {...props}
    >
      <SwitchPrimitive.Thumb
        data-slot="switch-thumb"
        className="pointer-events-none block rounded-full bg-white shadow-1 motion-safe:transition-[translate] motion-safe:duration-150 motion-safe:ease-out group-data-[size=default]/switch:size-3.5 group-data-[size=sm]/switch:size-3 group-data-[size=default]/switch:data-checked:translate-x-3.5 group-data-[size=sm]/switch:data-checked:translate-x-3 data-unchecked:translate-x-0"
      />
    </SwitchPrimitive.Root>
  );
}

export { Switch };
