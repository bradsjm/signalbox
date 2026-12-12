import type { Profile, Rule } from "@/api/gen/signalbox";

/** Selection of one server in the profile tree. */
export type ServerSelection = {
  /** True for a server rule: every tool, including tools added later. */
  full: boolean;
  /** Names of the tools with a tool rule; unused while `full` is true. */
  tools: string[];
};

/** Editable form of a profile's rules. */
export type ProfileTree = {
  /** True for the all-servers rule; the per-server selections are kept but ignored while it is set. */
  all: boolean;
  /** Selection by server ID, in rule order. */
  servers: Record<string, ServerSelection>;
  /** Rules of servers that the tree does not know; they pass through unchanged. */
  unknown: Rule[];
};

/** Server and the names of its tools, as the tree operations need them. */
export type TreeServer = {
  /** Server ID. */
  id: string;
  /** Names of the tools that the server exposes upstream. */
  tools: string[];
};

/**
 * Access scope of one server in a profile: no rule (`off`), explicit tool rules (`selected`), or a
 * server rule that also includes the tools the server adds later (`all`).
 */
export type ServerScope = "off" | "selected" | "all";

/** Compares all fields that saving a draft replaces, regardless of rule order. */
export function sameProfileValues(before: Profile, current: Profile): boolean {
  /** Sorted rule identities keep tool names distinct even when they contain punctuation. */
  const identities = (profile: Profile) =>
    (profile.rules ?? [])
      .map(({ kind, serverId, toolName }) => JSON.stringify([kind, serverId, toolName]))
      .sort();
  return (
    before.name === current.name &&
    before.description === current.description &&
    before.signalboxTools === current.signalboxTools &&
    JSON.stringify(identities(before)) === JSON.stringify(identities(current))
  );
}

/** Returns the rules as a tree. A server rule replaces the tool rules of the same server. */
export function rulesToTree(rules: Rule[] | null, servers: { id: string }[]): ProfileTree {
  /** Tree under construction. */
  const tree: ProfileTree = { all: false, servers: {}, unknown: [] };
  /** IDs of the servers that the tree knows. */
  const known = new Set(servers.map((server) => server.id));
  /** One rule of the profile. */
  for (const rule of rules ?? []) {
    if (rule.kind === "all") {
      tree.all = true;
      continue;
    }
    /** Server that the rule names. */
    const id = rule.serverId ?? "";
    if (!known.has(id)) {
      tree.unknown.push(rule);
      continue;
    }
    if (rule.kind === "server") {
      tree.servers[id] = { full: true, tools: [] };
      continue;
    }
    /** Selection of the server so far. */
    const selection = tree.servers[id] ?? { full: false, tools: [] };
    tree.servers[id] = selection;
    if (!selection.full && rule.toolName && !selection.tools.includes(rule.toolName)) {
      selection.tools.push(rule.toolName);
    }
  }
  return tree;
}

/**
 * Moves grants into the editor as servers appear, so an edit replaces the original grant.
 * Drops selections of servers deleted while the editor was open.
 */
export function reconcileTree(tree: ProfileTree, servers: { id: string }[]): ProfileTree {
  /** IDs of the servers that exist now. */
  const known = new Set(servers.map((server) => server.id));
  /** Grants that arrived before their server list. */
  const discovered = rulesToTree(tree.unknown, servers);
  return {
    all: tree.all,
    servers: {
      ...discovered.servers,
      ...Object.fromEntries(Object.entries(tree.servers).filter(([id]) => known.has(id))),
    },
    unknown: discovered.unknown,
  };
}

/**
 * Returns the rules of a tree. The all-servers box gives one `all` rule. Otherwise a server in the
 * `all` scope gives one `server` rule, a server in the `selected` scope gives one `tool` rule per
 * selected tool (none for an empty selection), and the rules of unknown servers follow unchanged.
 */
export function treeToRules(tree: ProfileTree): Rule[] {
  if (tree.all) {
    return [{ kind: "all" }];
  }
  /** Rules under construction. */
  const rules: Rule[] = [];
  /** Server ID and selection of one tree entry. */
  for (const [serverId, selection] of Object.entries(tree.servers)) {
    if (selection.full) {
      rules.push({ kind: "server", serverId });
      continue;
    }
    /** One checked tool. */
    for (const toolName of selection.tools) {
      rules.push({ kind: "tool", serverId, toolName });
    }
  }
  return [...rules, ...tree.unknown];
}

/** Returns the names of the tools of a server that the tree includes. */
export function checkedTools(tree: ProfileTree, server: TreeServer): string[] {
  /** Selection of the server, if any. */
  const selection = tree.servers[server.id];
  if (tree.all || selection?.full) {
    return server.tools;
  }
  return server.tools.filter((name) => selection?.tools.includes(name));
}

/**
 * Returns the names in tool rules of a server that the server no longer lists (orphan tool rules).
 * The all-servers box and a server rule hide them, because they already include everything.
 */
export function orphanTools(tree: ProfileTree, server: TreeServer): string[] {
  /** Selection of the server, if any. */
  const selection = tree.servers[server.id];
  if (tree.all || !selection || selection.full) {
    return [];
  }
  return selection.tools.filter((name) => !server.tools.includes(name));
}

/** Returns the access scope of a server; the all-servers box puts every server in `all`. */
export function serverScope(tree: ProfileTree, serverId: string): ServerScope {
  if (tree.all || tree.servers[serverId]?.full) {
    return "all";
  }
  return tree.servers[serverId] ? "selected" : "off";
}

/** Returns a tree with the selection of one server replaced; an empty selection removes the server. */
function withSelection(
  tree: ProfileTree,
  serverId: string,
  selection?: ServerSelection,
): ProfileTree {
  /** Selections without the server. */
  const { [serverId]: _removed, ...rest } = tree.servers;
  return {
    ...tree,
    servers: selection ? { ...tree.servers, [serverId]: selection } : rest,
  };
}

/**
 * Returns a tree with the access scope of `server` set. `all` writes a server rule. `selected` keeps
 * an existing tool selection, turns a server rule into one tool rule per current tool, so access
 * stays the same until the user changes a tool, and starts empty from `off`. `off` removes the
 * server.
 */
export function setServerScope(
  tree: ProfileTree,
  server: TreeServer,
  scope: ServerScope,
): ProfileTree {
  if (scope === "off") {
    return withSelection(tree, server.id);
  }
  if (scope === "all") {
    return withSelection(tree, server.id, { full: true, tools: [] });
  }
  /** Selection before the change. */
  const current = tree.servers[server.id];
  if (current && !current.full) {
    return tree;
  }
  return withSelection(tree, server.id, {
    full: false,
    tools: current?.full ? [...server.tools] : [],
  });
}

/**
 * Returns the tool names that a server's selection includes, as the start of a tool edit: every
 * listed tool under a server rule, else the tool rules, including orphan names that the server no
 * longer lists. Unlike `checkedTools`, it keeps orphan names, so an edit does not drop their rules.
 */
function selectedNames(tree: ProfileTree, server: TreeServer): string[] {
  /** Selection of the server, if any. */
  const selection = tree.servers[server.id];
  return selection?.full ? server.tools : (selection?.tools ?? []);
}

/**
 * Returns a tree with the tools in `names` checked or unchecked; the other tools of the server keep
 * their state. The result is always explicit tool rules: a server rule turns into tool rules when
 * one of its tools is unchecked, and checking every tool never turns back into a server rule,
 * because only the `all` scope may include tools that the server adds later. A check that adds no
 * tool returns the tree unchanged, so a server rule survives. An uncheck of the last tool keeps
 * the `selected` scope with no tool, so the tool list does not close under the user.
 */
export function setToolsChecked(
  tree: ProfileTree,
  server: TreeServer,
  names: string[],
  checked: boolean,
): ProfileTree {
  /** Tools included before the change. */
  const current = selectedNames(tree, server);
  /** Names that a check adds. */
  const added = names.filter((name) => !current.includes(name));
  if (checked && added.length === 0) {
    return tree;
  }
  return withSelection(tree, server.id, {
    full: false,
    tools: checked ? [...current, ...added] : current.filter((name) => !names.includes(name)),
  });
}

/** Returns true when a rule list includes one tool of one server. */
function rulesInclude(rules: Rule[], serverId: string, toolName: string): boolean {
  return rules.some(
    (rule) =>
      rule.kind === "all" ||
      (rule.kind === "server" && rule.serverId === serverId) ||
      (rule.kind === "tool" && rule.serverId === serverId && rule.toolName === toolName),
  );
}

/** Returns the names of the profiles whose rules include one tool of one server. */
export function profilesIncluding(
  profiles: Profile[],
  serverId: string,
  toolName: string,
): string[] {
  return profiles
    .filter((profile) => rulesInclude(profile.rules ?? [], serverId, toolName))
    .map((profile) => profile.name);
}
