import { mergeProps } from "@base-ui/react/merge-props";
import { useRender } from "@base-ui/react/use-render";
import { cva, type VariantProps } from "class-variance-authority";
import type * as React from "react";
import { cn } from "@/lib/utils";

/** Pill badge variants with minimum block sizing for WCAG text-spacing safety. */
const badgeVariants = cva(
  "group/badge inline-flex min-h-5.5 w-fit shrink-0 items-center justify-center gap-1 overflow-hidden rounded-full border border-transparent px-2 py-0.5 text-xs font-medium whitespace-nowrap transition-colors focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/45 [&>svg]:pointer-events-none [&>svg]:size-3!",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground",
        secondary: "bg-secondary text-secondary-foreground border-border",
        destructive:
          "bg-[color-mix(in_oklab,var(--destructive)_12%,transparent)] text-destructive border-[color-mix(in_oklab,var(--destructive)_24%,transparent)]",
        warning:
          "bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] text-warning border-[color-mix(in_oklab,var(--warning)_26%,transparent)]",
        success:
          "bg-[color-mix(in_oklab,var(--success)_13%,transparent)] text-success border-[color-mix(in_oklab,var(--success)_24%,transparent)]",
        info: "bg-[color-mix(in_oklab,var(--primary)_13%,transparent)] text-link border-[color-mix(in_oklab,var(--primary)_24%,transparent)]",
        neutral: "bg-muted text-muted-foreground border-border",
        gateway:
          "bg-[color-mix(in_oklab,var(--gateway)_14%,transparent)] text-gateway border-[color-mix(in_oklab,var(--gateway)_26%,transparent)]",
        outline: "border-border text-foreground",
        ghost: "text-muted-foreground hover:bg-muted",
        link: "text-link underline-offset-4 hover:underline",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  },
);

/** Compact pill badge supporting optional Base UI `render` composition. */
function Badge({
  className,
  variant = "default",
  render,
  ...props
}: useRender.ComponentProps<"span"> & VariantProps<typeof badgeVariants>) {
  return useRender({
    defaultTagName: "span",
    render,
    props: mergeProps<"span">(
      {
        "data-slot": "badge",
        "data-variant": variant,
        className: cn(badgeVariants({ variant }), className),
      } as React.ComponentProps<"span">,
      props,
    ),
  });
}

export { Badge, badgeVariants };
