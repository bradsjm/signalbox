import type * as React from "react";
import { cn } from "@/lib/utils";

/** Props of `Chip`. */
type ChipProps = React.ComponentProps<"span"> & {
  /** `caution` marks advice that needs care, such as the destructive annotation or a missing token. */
  tone?: "neutral" | "caution";
};

/**
 * Chip: a 20px label with 6px corners and Caption text, for annotations, profile names, and short
 * facts in rows. The neutral chip is Pressed Fill with Ink 2; the caution chip is Caution Amber.
 */
function Chip({ className, tone = "neutral", ...props }: ChipProps) {
  return (
    <span
      data-slot="chip"
      data-tone={tone}
      className={cn(
        "inline-flex min-h-5 w-fit shrink-0 items-center gap-1 rounded-xs px-[7px] text-2xs font-medium whitespace-nowrap [&>svg]:pointer-events-none [&>svg]:size-3.5",
        tone === "caution" ? "bg-warning-soft text-warning" : "bg-pressed text-ink-2",
        className,
      )}
      {...props}
    />
  );
}

/**
 * Pill: a 22px fully round neutral label with Caption text in Ink 3, for counts beside a page
 * title, the protocol era, and neutral labels such as "Optimal".
 */
function Pill({ className, ...props }: React.ComponentProps<"span">) {
  return (
    <span
      data-slot="pill"
      className={cn(
        "inline-flex min-h-5.5 w-fit shrink-0 items-center gap-1 rounded-full bg-pressed px-2 text-2xs font-medium whitespace-nowrap text-muted-foreground tabular-nums [&>svg]:pointer-events-none [&>svg]:size-3.5",
        className,
      )}
      {...props}
    />
  );
}

export { Chip, Pill };
