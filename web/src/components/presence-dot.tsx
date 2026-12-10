import { cn } from "@/lib/utils";

/**
 * Dot look and label of each presence value; any other value counts as offline. Active is a Clear
 * Green dot, Idle an Ink 3 dot, and Offline a hollow Ink 3 ring.
 */
const PRESENCE = {
  active: { label: "Active", dot: "bg-signal-green" },
  idle: { label: "Idle", dot: "bg-muted-foreground" },
  offline: { label: "Offline", dot: "border-[1.5px] border-muted-foreground" },
} as const;

/** Props of `PresenceDot`. */
type PresenceDotProps = {
  /** Presence value of a client: `active`, `idle`, or `offline`. */
  presence: string | undefined;
};

/** 8px dot with a text label for the presence of a client; the label carries the meaning. */
export function PresenceDot({ presence }: PresenceDotProps) {
  /** Display row of the presence. */
  const display = PRESENCE[presence as keyof typeof PRESENCE] ?? PRESENCE.offline;
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden="true" className={cn("size-2 shrink-0 rounded-full", display.dot)} />
      {display.label}
    </span>
  );
}
