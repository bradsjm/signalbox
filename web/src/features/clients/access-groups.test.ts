/**
 * Contract: `groupTools` maps each exposed tool name of a profile to its server for the client
 * Access tab (TDS 6.4.6): an upstream tool by its exposed name (with its alias, if any), a preset by
 * the server slug, the separator, and the preset name with the annotations of its base tool, a
 * Signalbox tool to the Signalbox group, and any other name to Other tools.
 * Defect: an aliased tool or a preset under Other tools, or a preset without its base tool's
 * Destructive annotation, hides from the admin which server a client can change.
 * No stronger test exists: the Go preview tests check the names, not how the UI groups them.
 */
import { describe, expect, it } from "vitest";
import type { Server, ToolInfo, ToolPreset } from "@/api/gen/signalbox";
import { groupTools } from "./access-groups";

/** Builds a server with the given ID, slug, and display name; the model reads only these. */
const server = (id: string, slug: string, displayName: string): Server =>
  ({ id, slug, displayName }) as unknown as Server;

/** Builds a tool with its exposed name; the model reads only the names and annotations. */
const tool = (name: string, exposedName: string, alias = "", destructive = false): ToolInfo =>
  ({ name, alias, exposedName, destructive }) as unknown as ToolInfo;

/** Builds a preset of a base tool. */
const preset = (name: string, toolName: string): ToolPreset =>
  ({ name, toolName }) as unknown as ToolPreset;

describe("groupTools", () => {
  /** One server with a plain tool, an aliased tool, and a preset of a destructive tool. */
  const gh = server("s1", "gh", "GitHub");
  const tools = [
    tool("list_issues", "gh__list_issues"),
    tool("search_code", "gh__code_search", "code_search"),
    tool("delete_repo", "gh__delete_repo", "", true),
  ];
  const presets = [preset("delete_tmp_repo", "delete_repo"), preset("orphan", "missing_tool")];

  it("groups plain tools, aliases, and presets under their server, with the preset base tool", () => {
    const result = groupTools(
      ["gh__code_search", "gh__list_issues", "gh__delete_tmp_repo"],
      [gh],
      [tools],
      [presets],
      "__",
    );
    expect(result.unknown).toEqual([]);
    expect(result.groups).toHaveLength(1);
    expect(
      result.groups[0]?.tools.map((entry) => ({
        label: entry.label,
        tool: entry.tool.name,
        presetOf: entry.presetOf,
        destructive: entry.tool.destructive,
      })),
    ).toEqual([
      { label: "code_search", tool: "search_code", presetOf: undefined, destructive: false },
      { label: "list_issues", tool: "list_issues", presetOf: undefined, destructive: false },
      { label: "delete_tmp_repo", tool: "delete_repo", presetOf: "delete_repo", destructive: true },
    ]);
  });

  it("puts Signalbox tools in their group and unmatched names, including a preset without its base tool, under Other tools", () => {
    const result = groupTools(
      ["signalbox__status", "gh__orphan", "gone__tool", "gh__search_code"],
      [gh],
      [tools],
      [presets],
      "__",
    );
    expect(result.signalbox).toEqual(["status"]);
    // The upstream name of an aliased tool is not exposed, so it does not match.
    expect(result.unknown).toEqual(["gh__orphan", "gone__tool", "gh__search_code"]);
    expect(result.groups).toEqual([]);
  });
});
