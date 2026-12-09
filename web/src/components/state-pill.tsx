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

/** Semantic pill tones mixed in oklab for WCAG 2.2 AA contrast in light and dark modes. */
const TONES: Record<StateTone, string> = {
  success:
    "bg-[color-mix(in_oklab,var(--success)_13%,transparent)] text-success border-[color-mix(in_oklab,var(--success)_24%,transparent)]",
  info: "bg-[color-mix(in_oklab,var(--primary)_13%,transparent)] text-link border-[color-mix(in_oklab,var(--primary)_24%,transparent)]",
  warning:
    "bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] text-warning border-[color-mix(in_oklab,var(--warning)_26%,transparent)]",
  danger:
    "bg-[color-mix(in_oklab,var(--destructive)_13%,transparent)] text-destructive border-[color-mix(in_oklab,var(--destructive)_24%,transparent)]",
  neutral: "bg-muted text-muted-foreground border-border",
};

/** Props of `StatePill`. */
type StatePillProps = {
  /** Supervisor state name, for example `Ready`. */
  state: string;
  /** Health flag; `false` in `Ready` adds the Unhealthy badge. */
  healthy: boolean;
};

/** Pill with the icon and text label of a server state, plus the amber badge for an unhealthy `Ready`. */
export function StatePill({ state, healthy }: StatePillProps) {
  /** Label, icon, tone, and optional badge of the state. */
  const display = stateDisplay(state, healthy);
  /** Icon component of the pill. */
  const Icon = ICONS[display.icon];
  /** Icon component of the badge, when the state has one. */
  const BadgeIcon = display.badge ? ICONS[display.badge.icon] : undefined;
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <span
        className={cn(
          "inline-flex min-h-5.5 items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium whitespace-nowrap",
          TONES[display.tone],
        )}
      >
        <Icon
          className={cn("size-3 shrink-0", display.spin && "motion-safe:animate-spin")}
          aria-hidden="true"
        />
        {display.label}
      </span>
      {display.badge && BadgeIcon ? (
        <span
          className={cn(
            "inline-flex min-h-5.5 items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium whitespace-nowrap",
            TONES[display.badge.tone],
          )}
        >
          <BadgeIcon className="size-3 shrink-0" aria-hidden="true" />
          {display.badge.label}
        </span>
      ) : null}
    </span>
  );
}
