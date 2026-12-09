import { mergeProps } from "@base-ui/react/merge-props";
import { useRender } from "@base-ui/react/use-render";
import { cva, type VariantProps } from "class-variance-authority";
import type * as React from "react";
import { cn } from "@/lib/utils";

/** Visual variants and tactile press feedback for interactive buttons. */
const buttonVariants = cva(
  "group/button inline-flex shrink-0 items-center justify-center rounded-sm border border-transparent bg-clip-padding text-sm font-medium whitespace-nowrap transition-[color,background-color,border-color,box-shadow,scale] duration-150 outline-none select-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/45 motion-safe:active:not-disabled:not-aria-[haspopup]:scale-[0.98] disabled:pointer-events-none disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  {
    variants: {
      variant: {
        default:
          "bg-primary text-primary-foreground shadow-xs hover:bg-[color-mix(in_oklab,var(--primary)_90%,white)]",
        outline:
          "border-input bg-card text-foreground shadow-[inset_0_1px_0_var(--specular),0_1px_2px_rgb(0_0_0/0.05)] hover:bg-[color-mix(in_oklab,var(--card),var(--foreground)_5%)] aria-expanded:bg-muted",
        secondary:
          "bg-secondary text-secondary-foreground hover:bg-[color-mix(in_oklab,var(--secondary),var(--foreground)_6%)] aria-expanded:bg-secondary",
        ghost:
          "text-muted-foreground hover:bg-[color-mix(in_oklab,var(--foreground)_6%,transparent)] hover:text-foreground aria-expanded:bg-muted aria-expanded:text-foreground",
        destructive:
          "bg-[color-mix(in_oklab,var(--destructive)_12%,transparent)] text-destructive border-[color-mix(in_oklab,var(--destructive)_28%,transparent)] hover:bg-[color-mix(in_oklab,var(--destructive)_18%,transparent)] focus-visible:border-destructive/50 focus-visible:ring-destructive/25",
        link: "text-link underline-offset-4 hover:underline",
      },
      size: {
        default: "min-h-8.5 gap-1.5 px-3 py-1.5",
        xs: "min-h-6 gap-1 rounded-xs px-2 py-0.5 text-xs [&_svg:not([class*='size-'])]:size-3",
        sm: "min-h-7.5 gap-1.5 rounded-sm px-2.5 py-1 text-xs",
        lg: "min-h-10 gap-2 px-4 py-2",
        icon: "size-8.5",
        "icon-xs": "size-6 rounded-xs [&_svg:not([class*='size-'])]:size-3",
        "icon-sm": "size-7.5 rounded-sm",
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

export { Button, buttonVariants };
