/**
 * Contract: the profile rule helpers convert between the rule list that the API stores and the
 * tree that the editor shows (TDS 5.5.2): a fully checked server is one server rule, a partly
 * checked server is tool rules, the all-servers box is one all rule, and rules of unknown servers
 * pass through. Defect caught: a wrong conversion saves a profile that exposes more or fewer
 * tools than the tree shows (a security-relevant mismatch), or drops rules on save.
 * It also protects two cases where the tree must not hide or drop access: "Select all read-only"
 * never removes a server rule of a server without tools, and an orphan tool rule (a name that the
 * server no longer lists) keeps the server mixed until the user unchecks it. Defect: a save then
 * silently removes access, or keeps an access that the tree shows as off.
 * No stronger test exists: the Go tests cover rule evaluation, not the editor conversion.
 */
import { describe, expect, it } from "vitest";
import type { Profile, Rule } from "@/api/gen/signalbox";
import {
  checkedTools,
  checkTools,
  orphanTools,
  type ProfileTree,
  profilesIncluding,
  pruneTree,
  rulesToTree,
  serverState,
  setServerChecked,
  setToolChecked,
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

  it("drops selections of servers that are no longer in the server list", () => {
    /** Tree with selections of a listed server and of a server deleted while the editor was open. */
    const tree: ProfileTree = {
      all: false,
      servers: { gh: { full: true, tools: [] }, deleted: { full: false, tools: ["x"] } },
      unknown: [],
    };
    expect(treeToRules(pruneTree(tree, servers))).toEqual([{ kind: "server", serverId: "gh" }]);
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

  it("reports the check state of each server", () => {
    expect(serverState(base, servers[0] as (typeof servers)[number])).toBe("checked");
    expect(serverState(base, servers[1] as (typeof servers)[number])).toBe("mixed");
    expect(serverState(base, servers[2] as (typeof servers)[number])).toBe("unchecked");
    expect(checkedTools(base, servers[1] as (typeof servers)[number])).toEqual(["query"]);
  });

  it("turns a full server into tool rules when one tool is unchecked", () => {
    expect(
      treeToRules(setToolChecked(base, servers[0] as (typeof servers)[number], "create", false)),
    ).toEqual([
      { kind: "tool", serverId: "gh", toolName: "search" },
      { kind: "tool", serverId: "gh", toolName: "delete" },
      { kind: "tool", serverId: "pg", toolName: "query" },
    ]);
  });

  it("turns the last checked tool into a server rule and the last unchecked into no rule", () => {
    expect(
      treeToRules(setToolChecked(base, servers[1] as (typeof servers)[number], "execute", true)),
    ).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "server", serverId: "pg" },
    ]);
    expect(
      treeToRules(setToolChecked(base, servers[1] as (typeof servers)[number], "query", false)),
    ).toEqual([{ kind: "server", serverId: "gh" }]);
  });

  it("checks and unchecks a whole server, including one without tools", () => {
    expect(treeToRules(setServerChecked(base, "empty", true))).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "tool", serverId: "pg", toolName: "query" },
      { kind: "server", serverId: "empty" },
    ]);
    expect(treeToRules(setServerChecked(base, "gh", false))).toEqual([
      { kind: "tool", serverId: "pg", toolName: "query" },
    ]);
  });

  it("adds tools without dropping checked ones", () => {
    expect(
      treeToRules(checkTools(base, servers[1] as (typeof servers)[number], ["query", "execute"])),
    ).toEqual([
      { kind: "server", serverId: "gh" },
      { kind: "server", serverId: "pg" },
    ]);
    expect(treeToRules(checkTools(base, servers[2] as (typeof servers)[number], []))).toEqual([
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
    const after = checkTools(
      checkTools(tree, servers[2] as (typeof servers)[number], []),
      servers[0] as (typeof servers)[number],
      ["search"],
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

  it("shows the server as mixed and lists the orphan name", () => {
    expect(serverState(tree, servers[0] as (typeof servers)[number])).toBe("mixed");
    expect(checkedTools(tree, servers[0] as (typeof servers)[number])).toEqual([]);
    expect(orphanTools(tree, servers[0] as (typeof servers)[number])).toEqual(["gone"]);
  });

  it("keeps the orphan rule when a listed tool is checked and drops it when it is unchecked", () => {
    expect(
      treeToRules(setToolChecked(tree, servers[0] as (typeof servers)[number], "search", true)),
    ).toEqual([
      { kind: "tool", serverId: "gh", toolName: "gone" },
      { kind: "tool", serverId: "gh", toolName: "search" },
    ]);
    expect(
      treeToRules(setToolChecked(tree, servers[0] as (typeof servers)[number], "gone", false)),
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

describe("profilesIncluding", () => {
  /** Builds a profile with the given rules. */
  const profile = (name: string, rules: Rule[] | null): Profile => ({
    builtIn: false,
    createdAt: "2026-01-01T00:00:00Z",
    description: "",
    id: name,
    name,
    rules,
    updatedAt: "2026-01-01T00:00:00Z",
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
