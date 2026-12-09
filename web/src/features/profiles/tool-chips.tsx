import type { ToolInfo } from "@/api/gen/signalbox";
import { Badge } from "@/components/ui/badge";
import { annotationChips } from "@/features/server-detail/annotation-chips";

/** Props of `ToolChips`. */
type ToolChipsProps = {
  /** Tool whose annotations the chips show. */
  tool: ToolInfo;
};

/**
 * Annotation chips of one tool. The Destructive chip has the warning tone, so a destructive tool
 * stands out in a long list; the other annotations are quiet outline chips.
 */
export function ToolChips({ tool }: ToolChipsProps) {
  return annotationChips(tool).map((chip) => (
    <Badge key={chip} variant={chip === "Destructive" ? "warning" : "outline"}>
      {chip}
    </Badge>
  ));
}

/** Returns the number of destructive tools in a list. */
export function destructiveCount(tools: ToolInfo[]): number {
  return tools.filter((tool) => tool.destructive).length;
}

/** Props of `DestructiveCount`. */
type DestructiveCountProps = {
  /** Number of destructive tools; nothing renders at zero. */
  count: number;
};

/** Warning-toned count of the destructive tools of a server, for example "2 destructive". */
export function DestructiveCount({ count }: DestructiveCountProps) {
  if (count === 0) {
    return null;
  }
  return <span className="text-xs font-medium text-warning">{count} destructive</span>;
}
