/**
 * Contract: the profile rule helpers convert between the rule list that the API stores and the
 * tree that the editor shows (TDS 5.5.2): a server in the `all` scope is one server rule, a server
 * in the `selected` scope is tool rules, the all-servers box is one all rule, and rules of unknown
 * servers pass through. Only the `all` scope may write a server rule: selecting every tool by hand
 * stays tool rules, so a tool that the server adds later is never exposed without the user choosing
 * `all`. Defect caught: a wrong conversion saves a profile that exposes more or fewer tools than
 * the editor shows (a security-relevant mismatch), or drops rules on save.
 * It also protects two cases where the tree must not hide or drop access: "Select all read-only"
 * never removes a server rule of a server without tools, and an orphan tool rule (a name that the
 * server no longer lists) keeps the server in the `selected` scope until the user unchecks it. Defect: a save then
 * silently removes access, or keeps an access that the tree shows as off.
 * The "Select all" box of a tool list (`setToolsChecked`) changes only the visible tools that it
 * names: unchecking them under a server rule keeps the other tools as tool rules, and checking
 * them never writes a server rule. Defect: a filtered "Select all" also removes or adds hidden
 * tools, or turns a hand selection into access to tools that the server adds later.
 * A save must detect changes to editable fields, including an assignment with no timestamp
 * change. The profile e2e tests cover one editor, not a second writer changing its access.
 * No stronger test exists: the Go tests cover rule evaluation, not the editor conversion.
 */
import { describe, expect, it } from "vitest";
import type { Profile, Rule } from "@/api/gen/signalbox";
import {
  checkedTools,
  orphanTools,
  type ProfileTree,
  profilesIncluding,
  reconcileTree,
  rulesToTree,
  sameProfileValues,
  serverScope,
  setServerScope,
  setToolsChecked,
  treeToRules,
} from "./profile-rules";

/** Servers of every case: `gh` has three tools, `pg` has two, `empty` has none. */
const servers = [
  { id: "gh", tools: ["search", "create", "delete"] },
  { id: "pg", tools: ["query", "execute"] },
  { id: "empty", tools: [] },
];

describe("rulesToTree and treeToRules", () => {
  it("turns each rule kind into the matching tree part", () => {
    /** Rules with a server rule, tool rules, and a rule of a deleted server. */
    const rules: Rule[] = [
      { kind: "server", serverId: "gh" },
      { kind: "tool", serverId: "pg", toolName: "query" },
      { kind: "tool", serverId: "gone", toolName: "x" },
    ];
    expect(rulesToTree(rules, servers)).toEqual({
      all: false,
      servers: { gh: { full: true, tools: [] }, pg: { full: false, tools: ["query"] } },
      unknown: [{ kind: "tool", serverId: "gone", toolName: "x" }],
    });
    expect(rulesToTree([{ kind: "all" }], servers)).toEqual({
      all: true,
      servers: {},
      unknown: [],
    });
    expect(rulesToTree(null, servers)).toEqual({ all: false, servers: {}, unknown: [] });
  });

  it("lets a server rule replace tool rules of the same server in either order", () => {
    expect(
      rulesToTree(
        [
          { kind: "tool", serverId: "gh", toolName: "search" },
          { kind: "server", serverId: "gh" },
          { kind: "tool", serverId: "gh", toolName: "create" },
        ],
        servers,
      ).servers,
    ).toEqual({ gh: { full: true, tools: [] } });
  });

  it("writes one server rule for a full server, tool rules for a partial one, and keeps unknown rules", () => {
    /** Tree with one full server, one partial server, and one unknown rule. */
    const tree: ProfileTree = {
      all: false,
      servers: { gh: { full: true, tools: [] }, pg: { full: false, tools: ["query", "execute"] } },
      unknown: [{ kind: "server", serverId: "gone" }],
    };
    expect(treeToRules(tree)).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "tool", serverId: "pg", toolName: "query" },
      { kind: "tool", serverId: "pg", toolName: "execute" },
      { kind: "server", serverId: "gone" },
    ]);
  });

  it("edits a grant received before the server list without keeping hidden access", () => {
    const initial = rulesToTree([{ kind: "server", serverId: "gh" }], []);
    const discovered = reconcileTree(initial, servers);
    expect(serverScope(discovered, "gh")).toBe("all");
    const server = { id: "gh", tools: ["read", "write"] };
    const limited = setToolsChecked(discovered, server, ["write"], false);
    expect(treeToRules(limited)).toEqual([{ kind: "tool", serverId: "gh", toolName: "read" }]);
    expect(treeToRules(setServerScope(discovered, server, "off"))).toEqual([]);
  });

  it("drops selections of servers that are no longer in the server list", () => {
    /** Tree with selections of a listed server and of a server deleted while the editor was open. */
    const tree: ProfileTree = {
      all: false,
      servers: { gh: { full: true, tools: [] }, deleted: { full: false, tools: ["x"] } },
      unknown: [],
    };
    expect(treeToRules(reconcileTree(tree, servers))).toEqual([{ kind: "server", serverId: "gh" }]);
  });

  it("writes only the all rule when the all-servers box is set", () => {
    expect(
      treeToRules({ all: true, servers: { gh: { full: true, tools: [] } }, unknown: [] }),
    ).toEqual([{ kind: "all" }]);
  });

  it("keeps rules stable over a round trip, with a no-tool server rule", () => {
    /** Rules in normalized order. */
    const rules: Rule[] = [
      { kind: "server", serverId: "empty" },
      { kind: "tool", serverId: "gh", toolName: "create" },
      { kind: "tool", serverId: "gh", toolName: "delete" },
      { kind: "tool", serverId: "pg", toolName: "query" },
      { kind: "server", serverId: "gone" },
    ];
    expect(treeToRules(rulesToTree(rules, servers))).toEqual(rules);
  });
});

describe("tree operations", () => {
  /** Tree with `gh` as a server rule and `pg` with one tool. */
  const base: ProfileTree = {
    all: false,
    servers: { gh: { full: true, tools: [] }, pg: { full: false, tools: ["query"] } },
    unknown: [],
  };
  /** Server `gh` with three tools. */
  const gh = servers[0] as (typeof servers)[number];
  /** Server `pg` with two tools. */
  const pg = servers[1] as (typeof servers)[number];

  it("reports the scope of each server, and all for every server under the all-servers box", () => {
    expect(serverScope(base, "gh")).toBe("all");
    expect(serverScope(base, "pg")).toBe("selected");
    expect(serverScope(base, "empty")).toBe("off");
    expect(serverScope({ ...base, all: true }, "empty")).toBe("all");
    expect(checkedTools(base, pg)).toEqual(["query"]);
  });

  it("turns a server rule into tool rules when one tool is unchecked", () => {
    expect(treeToRules(setToolsChecked(base, gh, ["create"], false))).toEqual([
      { kind: "tool", serverId: "gh", toolName: "search" },
      { kind: "tool", serverId: "gh", toolName: "delete" },
      { kind: "tool", serverId: "pg", toolName: "query" },
    ]);
  });

  it("keeps every hand-checked tool as a tool rule and never writes a server rule", () => {
    expect(treeToRules(setToolsChecked(base, pg, ["execute"], true))).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "tool", serverId: "pg", toolName: "query" },
      { kind: "tool", serverId: "pg", toolName: "execute" },
    ]);
    expect(treeToRules(setToolsChecked(base, pg, ["query", "execute"], true))).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "tool", serverId: "pg", toolName: "query" },
      { kind: "tool", serverId: "pg", toolName: "execute" },
    ]);
  });

  it("keeps the selected scope with no rule when the last tool is unchecked", () => {
    /** Tree after unchecking the only selected tool of `pg`. */
    const after = setToolsChecked(base, pg, ["query"], false);
    expect(serverScope(after, "pg")).toBe("selected");
    expect(treeToRules(after)).toEqual([{ kind: "server", serverId: "gh" }]);
  });

  it("ignores a check of a tool that a server rule already includes", () => {
    expect(setToolsChecked(base, gh, ["search"], true)).toBe(base);
  });

  it("sets each scope, and selected keeps the access of a server rule as tool rules", () => {
    expect(
      treeToRules(setServerScope(base, servers[2] as (typeof servers)[number], "all")),
    ).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "tool", serverId: "pg", toolName: "query" },
      { kind: "server", serverId: "empty" },
    ]);
    expect(treeToRules(setServerScope(base, gh, "off"))).toEqual([
      { kind: "tool", serverId: "pg", toolName: "query" },
    ]);
    expect(treeToRules(setServerScope(base, gh, "selected"))).toEqual([
      { kind: "tool", serverId: "gh", toolName: "search" },
      { kind: "tool", serverId: "gh", toolName: "create" },
      { kind: "tool", serverId: "gh", toolName: "delete" },
      { kind: "tool", serverId: "pg", toolName: "query" },
    ]);
    expect(setServerScope(base, pg, "selected")).toBe(base);
    /** Tree after choosing selected for a server that had no rule. */
    const fromOff = setServerScope(base, servers[2] as (typeof servers)[number], "selected");
    expect(serverScope(fromOff, "empty")).toBe("selected");
    expect(treeToRules(fromOff)).toEqual(treeToRules(base));
  });

  it("select all changes only the named tools and never writes a server rule", () => {
    expect(treeToRules(setToolsChecked(base, gh, ["search", "delete"], false))).toEqual([
      { kind: "tool", serverId: "gh", toolName: "create" },
      { kind: "tool", serverId: "pg", toolName: "query" },
    ]);
    expect(treeToRules(setToolsChecked(base, pg, ["query", "execute"], true))).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "tool", serverId: "pg", toolName: "query" },
      { kind: "tool", serverId: "pg", toolName: "execute" },
    ]);
  });

  it("adds no rule for an empty list of tools", () => {
    expect(
      treeToRules(setToolsChecked(base, servers[2] as (typeof servers)[number], [], true)),
    ).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "tool", serverId: "pg", toolName: "query" },
    ]);
  });
});

describe("select all read-only on servers that need no change", () => {
  it("keeps the server rule of a server without tools and of a full server", () => {
    /** Tree with a server rule on `empty` (no tools) and on `gh`. */
    const tree: ProfileTree = {
      all: false,
      servers: { empty: { full: true, tools: [] }, gh: { full: true, tools: [] } },
      unknown: [],
    };
    /** Tree after adding no read-only tool to `empty`, and one tool that `gh` already includes. */
    const after = setToolsChecked(
      setToolsChecked(tree, servers[2] as (typeof servers)[number], [], true),
      servers[0] as (typeof servers)[number],
      ["search"],
      true,
    );
    expect(treeToRules(after)).toEqual([
      { kind: "server", serverId: "empty" },
      { kind: "server", serverId: "gh" },
    ]);
  });
});

describe("orphan tool rules", () => {
  /** Tree whose `gh` selection has the tool rule `gone`, which the server does not list. */
  const tree: ProfileTree = {
    all: false,
    servers: { gh: { full: false, tools: ["gone"] } },
    unknown: [],
  };

  it("keeps the server in the selected scope and lists the orphan name", () => {
    expect(serverScope(tree, "gh")).toBe("selected");
    expect(checkedTools(tree, servers[0] as (typeof servers)[number])).toEqual([]);
    expect(orphanTools(tree, servers[0] as (typeof servers)[number])).toEqual(["gone"]);
  });

  it("keeps the orphan rule when a listed tool is checked and drops it when it is unchecked", () => {
    expect(
      treeToRules(setToolsChecked(tree, servers[0] as (typeof servers)[number], ["search"], true)),
    ).toEqual([
      { kind: "tool", serverId: "gh", toolName: "gone" },
      { kind: "tool", serverId: "gh", toolName: "search" },
    ]);
    expect(
      treeToRules(setToolsChecked(tree, servers[0] as (typeof servers)[number], ["gone"], false)),
    ).toEqual([]);
  });

  it("hides orphans under a server rule and under the all-servers box", () => {
    expect(
      orphanTools(
        { ...tree, servers: { gh: { full: true, tools: ["gone"] } } },
        servers[0] as (typeof servers)[number],
      ),
    ).toEqual([]);
    expect(orphanTools({ ...tree, all: true }, servers[0] as (typeof servers)[number])).toEqual([]);
  });
});

describe("stored profile access", () => {
  /** Builds a profile with the given rules. */
  const profile = (name: string, rules: Rule[] | null): Profile => ({
    builtIn: false,
    createdAt: "2026-01-01T00:00:00Z",
    description: "",
    id: name,
    name,
    rules,
    signalboxTools: "off",
    updatedAt: "2026-01-01T00:00:00Z",
  });

  it("distinguishes access changes from rule reordering even at the same timestamp", () => {
    const tool: Rule = { kind: "tool", serverId: "gh", toolName: "read" };
    const server: Rule = { kind: "server", serverId: "pg" };
    const before = profile("A", [tool]);
    const assigned = profile("A", [tool, server]);
    expect(sameProfileValues(before, { ...before, name: "B" })).toBe(false);
    expect(sameProfileValues(before, { ...before, description: "D" })).toBe(false);
    expect(sameProfileValues(before, assigned)).toBe(false);
    expect(sameProfileValues(assigned, before)).toBe(false);
    expect(sameProfileValues(assigned, profile("A", [server, tool]))).toBe(true);
    expect(sameProfileValues(before, profile("A", [{ ...tool, toolName: "write" }]))).toBe(false);
    expect(sameProfileValues(before, { ...before, signalboxTools: "manage" })).toBe(false);
  });

  it("lists profiles with an all rule, a server rule, or a matching tool rule", () => {
    expect(
      profilesIncluding(
        [
          profile("A", [{ kind: "all" }]),
          profile("B", [{ kind: "server", serverId: "gh" }]),
          profile("C", [{ kind: "tool", serverId: "gh", toolName: "search" }]),
          profile("D", [{ kind: "tool", serverId: "gh", toolName: "create" }]),
          profile("E", [{ kind: "server", serverId: "pg" }]),
          profile("F", null),
        ],
        "gh",
        "search",
      ),
    ).toEqual(["A", "B", "C"]);
  });
});
