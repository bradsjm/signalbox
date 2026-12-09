import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { formatDateTime, formatRelative } from "@/lib/format";

/** Props of `RelativeTime`. */
type RelativeTimeProps = {
  /** RFC 3339 time to show, or undefined for a time that never happened. */
  iso?: string | undefined;
  /** Text for an undefined time. */
  never?: string;
};

/** Relative time such as "5 minutes ago" with the absolute local time in a keyboard-reachable tooltip. */
export function RelativeTime({ iso, never = "Never" }: RelativeTimeProps) {
  if (!iso) {
    return <span className="text-muted-foreground">{never}</span>;
  }
  return (
    <Tooltip>
      <TooltipTrigger
        // The tooltip holds the absolute time, so keyboard users must be able to focus the trigger.
        render={
          <time
            dateTime={iso}
            // biome-ignore lint/a11y/noNoninteractiveTabindex: focus reveals the absolute-time tooltip
            tabIndex={0}
            className="rounded-xs tabular-nums outline-none focus-visible:ring-3 focus-visible:ring-ring/45"
          />
        }
      >
        {formatRelative(iso)}
      </TooltipTrigger>
      <TooltipContent>{formatDateTime(iso)}</TooltipContent>
    </Tooltip>
  );
}
