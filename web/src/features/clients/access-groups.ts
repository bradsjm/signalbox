import type { Server, ToolInfo, ToolPreset } from "@/api/gen/signalbox";
import { SIGNALBOX_SERVER_ID } from "@/lib/server-names";

/** One exposed tool of a server: an upstream tool by its name or alias, or a preset. */
export type ExposedTool = {
  /** Name that the row shows: the alias, the preset name, or the upstream name. */
  label: string;
  /** Upstream tool, or the base tool of a preset, for the annotations. */
  tool: ToolInfo;
  /** Upstream name of the base tool when the entry is a preset. */
  presetOf?: string;
};

/** Tools of one server that a profile exposes. */
export type ServerGroup = {
  /** Server of the tools. */
  server: Server;
  /** Exposed tools of the server, in the order of the preview. */
  tools: ExposedTool[];
};

/**
 * Groups exposed tool names by server. A tool maps back to its server by the exposed name that the
 * API reports with the alias, if any; a preset maps by the server slug, the tool name separator,
 * and the preset name, and shows the annotations of its base tool. A name
 * with the prefix of the built-in Signalbox tools that no listed tool produces lands in
 * `signalbox` without its prefix; any other name lands in `unknown`.
 */
export function groupTools(
  names: string[],
  servers: Server[],
  toolsByServer: ToolInfo[][],
  presetsByServer: ToolPreset[][],
  separator: string,
): { groups: ServerGroup[]; signalbox: string[]; unknown: string[] } {
  /** Server and entry of every exposed name that a listed tool or preset produces. */
  const byName = new Map<string, { server: Server; entry: ExposedTool }>();
  servers.forEach((server, index) => {
    /** Tools of the server by upstream name, for the base tools of its presets. */
    const tools = new Map((toolsByServer[index] ?? []).map((tool) => [tool.name, tool]));
    /** One tool of the server; the API sets its exposed name with the alias, if any. */
    for (const tool of tools.values()) {
      byName.set(tool.exposedName, { server, entry: { label: tool.alias || tool.name, tool } });
    }
    /** One preset of the server, with the annotations of its base tool. */
    for (const preset of presetsByServer[index] ?? []) {
      /** Base tool of the preset. */
      const base = tools.get(preset.toolName);
      if (base) {
        byName.set(`${server.slug}${separator}${preset.name}`, {
          server,
          entry: { label: preset.name, tool: base, presetOf: preset.toolName },
        });
      }
    }
  });
  /** Groups by server ID, in the order of their first tool. */
  const groups = new Map<string, ServerGroup>();
  /** Names of the built-in Signalbox tools, without their prefix. */
  const signalbox: string[] = [];
  /** Names without a listed tool. */
  const unknown: string[] = [];
  /** Prefix of the exposed names of the built-in Signalbox tools. */
  const signalboxPrefix = `${SIGNALBOX_SERVER_ID}${separator}`;
  /** One exposed name. */
  for (const name of names) {
    /** Server and tool of the name, if a listed tool produces it. */
    const match = byName.get(name);
    if (!match) {
      if (name.startsWith(signalboxPrefix)) {
        signalbox.push(name.slice(signalboxPrefix.length));
      } else {
        unknown.push(name);
      }
      continue;
    }
    /** Group of the server so far. */
    const group = groups.get(match.server.id) ?? { server: match.server, tools: [] };
    group.tools.push(match.entry);
    groups.set(match.server.id, group);
  }
  return {
    groups: [...groups.values()].sort((a, b) =>
      a.server.displayName.localeCompare(b.server.displayName),
    ),
    signalbox,
    unknown,
  };
}
