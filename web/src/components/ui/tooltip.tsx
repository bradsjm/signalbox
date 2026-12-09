import { Tooltip as TooltipPrimitive } from "@base-ui/react/tooltip";
import type * as React from "react";
import { cn } from "@/lib/utils";

/**
 * Shared delay provider for tooltips built on Base UI Tooltip. The 500 ms delay keeps tooltips
 * from flashing while the pointer crosses dense rows; once one is open, neighbours open at once.
 */
function TooltipProvider({
  delay = 500,
  ...props
}: React.ComponentProps<typeof TooltipPrimitive.Provider>) {
  return <TooltipPrimitive.Provider delay={delay} {...props} />;
}

/** Tooltip root pairing a trigger and floating content. */
function Tooltip({ ...props }: React.ComponentProps<typeof TooltipPrimitive.Root>) {
  return <TooltipPrimitive.Root {...props} />;
}

/** Element that reveals the tooltip on hover or keyboard focus. */
function TooltipTrigger({ ...props }: React.ComponentProps<typeof TooltipPrimitive.Trigger>) {
  return <TooltipPrimitive.Trigger data-slot="tooltip-trigger" {...props} />;
}

/** High-contrast floating tooltip popup. */
function TooltipContent({
  className,
  sideOffset = 6,
  side = "top",
  children,
  ...props
}: React.ComponentProps<typeof TooltipPrimitive.Popup> &
  Pick<React.ComponentProps<typeof TooltipPrimitive.Positioner>, "sideOffset" | "side">) {
  return (
    <TooltipPrimitive.Portal>
      <TooltipPrimitive.Positioner sideOffset={sideOffset} side={side} className="z-50">
        <TooltipPrimitive.Popup
          data-slot="tooltip-content"
          className={cn(
            "sb-pop-motion z-50 inline-flex w-fit max-w-xs items-center gap-1.5 rounded-sm border border-border bg-popover px-2.5 py-1.5 text-xs text-popover-foreground shadow-[0_8px_20px_rgb(0_0_0/0.18)]",
            className,
          )}
          {...props}
        >
          {children}
        </TooltipPrimitive.Popup>
      </TooltipPrimitive.Positioner>
    </TooltipPrimitive.Portal>
  );
}

export { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger };
