import type { ToolInfo } from "@/api/gen/signalbox";

/** Annotation chips of one tool in display order. */
export function annotationChips(tool: ToolInfo): string[] {
  return [
    tool.readOnly ? "Read-only" : "",
    tool.destructive ? "Destructive" : "",
    tool.idempotent ? "Idempotent" : "",
    tool.openWorld ? "Open world" : "",
  ].filter((chip) => chip !== "");
}
