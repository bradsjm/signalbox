import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { formatRelative } from "@/lib/format";

/** Props of `RelativeTime`. */
type RelativeTimeProps = {
  /** RFC 3339 time to show, or undefined for a time that never happened. */
  iso?: string | undefined;
  /** Text for an undefined time. */
  never?: string;
};

/** Relative time such as "5 minutes ago" with the absolute local time in a tooltip. */
export function RelativeTime({ iso, never = "Never" }: RelativeTimeProps) {
  if (!iso) {
    return <span className="text-muted-foreground">{never}</span>;
  }
  return (
    <Tooltip>
      <TooltipTrigger render={<time dateTime={iso} className="tabular-nums" />}>
        {formatRelative(iso)}
      </TooltipTrigger>
      <TooltipContent>{new Date(iso).toLocaleString()}</TooltipContent>
    </Tooltip>
  );
}
