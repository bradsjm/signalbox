import { cn } from "@/lib/utils";

/** Props of `BrandMark`. */
type BrandMarkProps = {
  /** Extra classes, for example a larger size on the sign-in card. */
  className?: string;
};

/** Decorative Signalbox mark: a gateway-violet tile with a diamond; the product name is beside it. */
export function BrandMark({ className }: BrandMarkProps) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "inline-flex size-6 shrink-0 items-center justify-center rounded-xs border border-[color-mix(in_oklab,var(--gateway)_32%,transparent)] bg-[color-mix(in_oklab,var(--gateway)_16%,var(--card))] text-gateway",
        className,
      )}
    >
      <span className="size-[42%] rotate-45 rounded-[2px] bg-current" />
    </span>
  );
}
