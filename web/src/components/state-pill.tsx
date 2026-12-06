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

/** Tailwind classes of each tone: tinted background with the token color as text. */
const TONES: Record<StateTone, string> = {
  success: "bg-success/10 text-success",
  info: "bg-primary/10 text-primary",
  warning: "bg-warning/10 text-warning",
  danger: "bg-destructive/10 text-destructive",
  neutral: "bg-muted text-muted-foreground",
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
    <span className="inline-flex items-center gap-1.5">
      <span
        className={cn(
          "inline-flex h-5 items-center gap-1 rounded-4xl px-2 text-xs font-medium whitespace-nowrap",
          TONES[display.tone],
        )}
      >
        <Icon
          className={cn("size-3", display.spin && "motion-safe:animate-spin")}
          aria-hidden="true"
        />
        {display.label}
      </span>
      {display.badge && BadgeIcon ? (
        <span
          className={cn(
            "inline-flex h-5 items-center gap-1 rounded-4xl px-2 text-xs font-medium whitespace-nowrap",
            TONES[display.badge.tone],
          )}
        >
          <BadgeIcon className="size-3" aria-hidden="true" />
          {display.badge.label}
        </span>
      ) : null}
    </span>
  );
}
