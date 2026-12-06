import { Badge } from "@/components/ui/badge";

/** Props of `EraBadge`. */
type EraBadgeProps = {
  /** Protocol era of a client: `modern` or `legacy`; any other value shows a hyphen. */
  era: string | undefined;
};

/** Badge with the protocol era of a client, or a hyphen when the era is not known. */
export function EraBadge({ era }: EraBadgeProps) {
  if (era !== "modern" && era !== "legacy") {
    return <span className="text-muted-foreground">-</span>;
  }
  return <Badge variant="secondary">{era}</Badge>;
}
