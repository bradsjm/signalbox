// Contract: the command palette ranks a typed query by `scoreEntry`: the exact title, then a title
// prefix, then a word start or an acronym of the title (camel-case parts count as words), then text
// inside the title, then the subtitle, then only the group or a keyword. A query of several words
// matches when every word matches, and the weakest word sets the score.
// Defect it catches: a page that ranks below the objects of its group ("servers" lists eight
// servers before the Servers page), an acronym that does not match ("gh" misses GitHub), or a
// multi-word query that matches when one word matches nothing.
// Why no stronger test covers it: no other test covers the palette; the component only sorts by
// this score, so the score decides which entry Enter runs.
import { describe, expect, it } from "vitest";
import { scoreEntry } from "./command-palette";

/** Server entry as the palette builds it. */
const github = {
  title: "GitHub",
  subtitle: "github · Ready",
  group: "Servers" as const,
  keywords: "server tools",
};

describe("scoreEntry", () => {
  it.each([
    ["exact title", { ...github, title: "Servers", group: "Navigate" as const }, "servers", 6],
    ["title prefix", github, "git", 5],
    ["word start of a camel-case part", github, "hub", 4],
    ["acronym of the camel-case parts", github, "gh", 4],
    ["acronym inside a longer title", { ...github, title: "Restart GitHub" }, "gh", 4],
    ["text inside the title", github, "ithu", 3],
    ["subtitle only", { ...github, subtitle: "playwright · Ready" }, "ready", 2],
    ["group only", github, "servers", 1],
    ["keyword only", github, "tools", 1],
    ["no match", github, "slack", 0],
    ["every word matches", { ...github, title: "Restart GitHub" }, "git restart", 4],
    ["one word matches nothing", { ...github, title: "Restart GitHub" }, "restart slack", 0],
    ["whole query as a title prefix", { ...github, title: "Restart GitHub" }, "restart git", 5],
    ["outer spaces and case are ignored", github, "  GITHUB ", 6],
  ])("%s", (_name, entry, query, expected) => {
    expect(scoreEntry(entry, query)).toBe(expected);
  });

  it("puts the Servers page above every server for the query servers", () => {
    const page = { title: "Servers", group: "Navigate" as const, keywords: "upstreams containers" };
    const server = { ...github, title: "Servers Hub", subtitle: "servers-hub · Ready" };
    expect(scoreEntry(page, "servers")).toBeGreaterThan(scoreEntry(server, "servers"));
    expect(scoreEntry(page, "servers")).toBeGreaterThan(scoreEntry(github, "servers"));
  });
});
