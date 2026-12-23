import {
  CircleCheck,
  CirclePause,
  CircleX,
  KeyRound,
  Loader,
  LogIn,
  type LucideIcon,
  TriangleAlert,
} from "lucide-react";
import type { ReactNode } from "react";
import { type StateIcon, type StateTone, stateDisplay } from "@/lib/state-display";
import { cn } from "@/lib/utils";

/** Lucide component for each icon name of the state table. */
const ICONS: Record<StateIcon, LucideIcon> = {
  "circle-check": CircleCheck,
  loader: Loader,
  "key-round": KeyRound,
  "log-in": LogIn,
  "circle-x": CircleX,
  "circle-pause": CirclePause,
  "triangle-alert": TriangleAlert,
};

/**
 * Look of each state tone (DESIGN.md status semantics). Pass, progress, and idle are stamps without
 * a fill; caution and fail are state pills, because only a state that needs the admin gets a fill.
 */
const LOOKS = {
  success: "text-success",
  info: "text-ink-2 [&>svg]:text-selection",
  neutral: "text-muted-foreground",
  warning: "min-h-5.5 rounded-full bg-warning-soft ps-1.5 pe-2 text-warning [&>svg]:size-3.5",
  danger:
    "min-h-5.5 rounded-full bg-destructive-soft ps-1.5 pe-2 text-destructive [&>svg]:size-3.5",
} as const satisfies Record<StateTone, string>;

/** Props of `Stamp`. */
type StampProps = {
  /** Classes of the tone: the text color, and the soft fill of a state pill. */
  className?: string;
  /** Glyph and text label. */
  children: ReactNode;
};

/**
 * Stamp: a 16px glyph and a Label strong text, 6px apart; the class adds the color or the pill fill.
 * `align-middle` centers it on the text of a table cell instead of sitting on the baseline.
 */
export function Stamp({ className, children }: StampProps) {
  return (
    <span
      className={cn(
        "inline-flex w-fit shrink-0 items-center gap-1.5 align-middle text-xs font-medium whitespace-nowrap [&>svg]:size-4 [&>svg]:shrink-0",
        className,
      )}
    >
      {children}
    </span>
  );
}

/** Props of `StatePill`. */
type StatePillProps = {
  /** Supervisor state name, for example `Ready`. */
  state: string;
  /** Health flag; `false` in `Ready` adds the Unhealthy badge. */
  healthy: boolean;
};

/** Stamp or state pill with the icon and text label of a server state, plus the Unhealthy pill for an unhealthy `Ready`. */
export function StatePill({ state, healthy }: StatePillProps) {
  /** Label, icon, tone, and optional badge of the state. */
  const display = stateDisplay(state, healthy);
  /** Icon component of the pill. */
  const Icon = ICONS[display.icon];
  /** Icon component of the badge, when the state has one. */
  const BadgeIcon = display.badge ? ICONS[display.badge.icon] : undefined;
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5 align-middle">
      <Stamp className={LOOKS[display.tone]}>
        <Icon className={cn(display.spin && "motion-safe:animate-spin")} aria-hidden="true" />
        {display.label}
      </Stamp>
      {display.badge && BadgeIcon ? (
        <Stamp className={LOOKS[display.badge.tone]}>
          <BadgeIcon aria-hidden="true" />
          {display.badge.label}
        </Stamp>
      ) : null}
    </span>
  );
}
