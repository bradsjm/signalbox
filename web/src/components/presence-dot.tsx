import { cn } from "@/lib/utils";

/** Dot color and label of each presence value; any other value counts as offline. */
const PRESENCE = {
  active: { label: "Active", dot: "bg-success" },
  idle: { label: "Idle", dot: "bg-warning" },
  offline: { label: "Offline", dot: "bg-muted-foreground" },
} as const;

/** Props of `PresenceDot`. */
type PresenceDotProps = {
  /** Presence value of a client: `active`, `idle`, or `offline`. */
  presence: string | undefined;
};

/** Colored dot with a text label for the presence of a client; the label carries the meaning. */
export function PresenceDot({ presence }: PresenceDotProps) {
  /** Display row of the presence. */
  const display = PRESENCE[presence as keyof typeof PRESENCE] ?? PRESENCE.offline;
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden="true" className={cn("size-2 rounded-full", display.dot)} />
      {display.label}
    </span>
  );
}
