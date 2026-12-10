import { cn } from "@/lib/utils";

/** Props of `BrandMark`. */
type BrandMarkProps = {
  /** Extra classes, for example a larger size on the sign-in card. */
  className?: string;
};

/**
 * Decorative Signalbox mark: the 28px Primary tile with the white Junction mark, three tracks that join at
 * one node and leave as one line (many upstream servers, one `/mcp` endpoint); the product name is beside it.
 * The SVG uses a 28-unit view box, so the mark scales with the tile size that `className` sets.
 */
export function BrandMark({ className }: BrandMarkProps) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "inline-flex size-7 shrink-0 items-center justify-center rounded-sm bg-primary text-primary-foreground",
        className,
      )}
    >
      <svg viewBox="0 0 28 28" className="size-full" aria-hidden="true">
        <path
          d="M6 8.5c5 0 5.5 5.5 10.5 5.5M6 19.5c5 0 5.5-5.5 10.5-5.5M6 14h16"
          fill="none"
          stroke="currentColor"
          strokeWidth="2.4"
          strokeLinecap="round"
        />
        <circle cx="16.5" cy="14" r="2.7" fill="currentColor" />
      </svg>
    </span>
  );
}
