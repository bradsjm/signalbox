import type { ToolInfo } from "@/api/gen/signalbox";
import { Chip } from "@/components/ui/badge";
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
    <Chip key={chip} tone={chip === "Destructive" ? "caution" : "neutral"}>
      {chip}
    </Chip>
  ));
}

/** Props of `DestructiveCount`. */
type DestructiveCountProps = {
  /** Tools to count; nothing renders without a destructive tool. */
  tools: ToolInfo[];
};

/** Warning-toned count of the destructive tools of a server, for example "2 destructive". */
export function DestructiveCount({ tools }: DestructiveCountProps) {
  /** Number of destructive tools. */
  const count = tools.filter((tool) => tool.destructive).length;
  if (count === 0) {
    return null;
  }
  return <span className="text-xs font-medium text-warning">{count} destructive</span>;
}
