import { cn } from "@/lib/utils";

/** Tone of a banner: info (Selection Blue Soft), pass, caution, or fail. */
export type BannerTone = "info" | "pass" | "caution" | "fail";

/** Soft background of each banner tone; the text stays Ink 1 or Ink 2. */
const BANNER_FILL: Record<BannerTone, string> = {
  info: "bg-selection-soft",
  pass: "bg-success-soft",
  caution: "bg-warning-soft",
  fail: "bg-destructive-soft",
};

/** `-text` color of each tone, for the banner title and its 16px icon. */
export const BANNER_TITLE: Record<BannerTone, string> = {
  info: "text-link",
  pass: "text-success",
  caution: "text-warning",
  fail: "text-destructive",
};

/**
 * Returns the classes of a banner (DESIGN.md): 8px corners and Label text on the soft background of
 * the tone, with 10px by 12px padding and 8px at the end for small buttons.
 */
export function bannerClass(tone: BannerTone, className?: string): string {
  return cn(
    "rounded-sm py-2.5 ps-3 pe-2 text-xs text-foreground [&>svg]:size-4 [&>svg]:shrink-0",
    BANNER_FILL[tone],
    className,
  );
}
