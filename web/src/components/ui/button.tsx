import { mergeProps } from "@base-ui/react/merge-props";
import { useRender } from "@base-ui/react/use-render";
import { cva, type VariantProps } from "class-variance-authority";
import type * as React from "react";
import { cn } from "@/lib/utils";

/**
 * Button looks of DESIGN.md: secondary (`outline`) is the default key, `default` is the one primary
 * action of a view region, `destructive` is the Danger look, and `destroy` confirms a delete or a
 * rotate. A disabled filled button (`disabled`, or `aria-disabled` to keep the focus) turns to the
 * neutral key with Ink 4 text, so blue and red mark only actions that the admin can take. A busy
 * button sets `aria-disabled` and `aria-busy`: it keeps its look and shows the progress cursor.
 */
const buttonVariants = cva(
  "group/button inline-flex shrink-0 items-center justify-center rounded-sm border border-transparent bg-clip-padding text-sm leading-none font-medium whitespace-nowrap transition-[color,background-color,border-color,box-shadow,scale] duration-150 ease-[cubic-bezier(0.2,0.8,0.2,1)] outline-none select-none focus-visible:ring-3 focus-visible:ring-ring motion-safe:active:not-disabled:not-aria-[haspopup]:scale-[0.98] disabled:pointer-events-none disabled:text-ink-4 aria-disabled:not-aria-busy:pointer-events-none aria-disabled:not-aria-busy:text-ink-4 aria-disabled:not-aria-busy:shadow-none aria-busy:cursor-progress aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  {
    variants: {
      variant: {
        default:
          "bg-primary text-primary-foreground hover:bg-primary-press aria-expanded:bg-primary-press disabled:border-input disabled:bg-card aria-disabled:not-aria-busy:border-input aria-disabled:not-aria-busy:bg-card",
        outline:
          "border-input bg-card text-foreground shadow-1 hover:bg-muted active:bg-pressed aria-expanded:bg-pressed disabled:shadow-none",
        ghost:
          "text-ink-2 hover:bg-muted hover:text-foreground aria-expanded:bg-muted aria-expanded:text-foreground",
        destructive:
          "border-input bg-card text-destructive shadow-1 hover:bg-destructive-soft disabled:shadow-none",
        destroy:
          "bg-destructive-fill text-primary-foreground hover:bg-destructive-press disabled:border-input disabled:bg-card aria-disabled:not-aria-busy:border-input aria-disabled:not-aria-busy:bg-card",
        link: "text-link underline-offset-4 hover:underline",
      },
      size: {
        default: "min-h-8 gap-1.5 px-3 py-1.5",
        xs: "min-h-6 gap-1 rounded-xs px-2 py-0.5 text-xs [&_svg:not([class*='size-'])]:size-3.5",
        sm: "min-h-7 gap-1.5 rounded-sm px-2.5 py-1 text-xs [&_svg:not([class*='size-'])]:size-3.5",
        lg: "min-h-10 gap-2 px-4 py-2",
        icon: "size-8",
        "icon-xs": "size-6 rounded-xs [&_svg:not([class*='size-'])]:size-3.5",
        "icon-sm": "size-7 rounded-sm",
        "icon-lg": "size-10",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  },
);

/** Props for the Signalbox Button component, supporting Base UI `render` polymorphism. */
type ButtonProps = useRender.ComponentProps<"button"> & VariantProps<typeof buttonVariants>;

/** Tactile button primitive supporting Base UI `render` composition. */
function Button({
  className,
  variant = "default",
  size = "default",
  render,
  type,
  ...props
}: ButtonProps) {
  /** Default props merged onto the rendered button or custom element. */
  const defaultProps = {
    "data-slot": "button",
    "data-variant": variant,
    "data-size": size,
    type: render ? undefined : (type ?? "button"),
    className: cn(buttonVariants({ variant, size }), className),
  };

  return useRender({
    defaultTagName: "button",
    render,
    props: mergeProps<"button">(defaultProps as React.ComponentProps<"button">, props),
  });
}

export {
  Button,
};
