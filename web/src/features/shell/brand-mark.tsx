import { cn } from "@/lib/utils";

/** Props of `BrandMark`. */
type BrandMarkProps = {
  /** Extra classes, for example a larger size on the sign-in card. */
  className?: string;
};

/** Decorative Signalbox mark: the 28px Primary tile with a white diamond; the product name is beside it. */
export function BrandMark({ className }: BrandMarkProps) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "inline-flex size-7 shrink-0 items-center justify-center rounded-sm bg-primary text-primary-foreground",
        className,
      )}
    >
      <span className="size-[42%] rotate-45 rounded-[2px] bg-current" />
    </span>
  );
}
