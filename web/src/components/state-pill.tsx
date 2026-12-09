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
import { Badge } from "@/components/ui/badge";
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

/** Badge variant for each state tone, so state pills share the badge status colours. */
const VARIANTS = {
  success: "success",
  info: "info",
  warning: "warning",
  danger: "destructive",
  neutral: "neutral",
} as const satisfies Record<StateTone, string>;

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
      <Badge variant={VARIANTS[display.tone]}>
        <Icon className={cn(display.spin && "motion-safe:animate-spin")} aria-hidden="true" />
        {display.label}
      </Badge>
      {display.badge && BadgeIcon ? (
        <Badge variant={VARIANTS[display.badge.tone]}>
          <BadgeIcon aria-hidden="true" />
          {display.badge.label}
        </Badge>
      ) : null}
    </span>
  );
}
