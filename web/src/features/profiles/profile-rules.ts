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

/** Check state of a server row. */
export type CheckState = "checked" | "mixed" | "unchecked";

/** Returns the rules as a tree. A server rule replaces the tool rules of the same server. */
export function rulesToTree(rules: Rule[] | null, servers: TreeServer[]): ProfileTree {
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
 * Returns a tree without the selections of servers that are not in `servers`, for example a
 * server deleted while the editor is open. The API rejects a rule of an unknown server.
 */
export function pruneTree(tree: ProfileTree, servers: { id: string }[]): ProfileTree {
  /** IDs of the servers that exist now. */
  const known = new Set(servers.map((server) => server.id));
  return {
    ...tree,
    servers: Object.fromEntries(Object.entries(tree.servers).filter(([id]) => known.has(id))),
  };
}

/**
 * Returns the rules of a tree. The all-servers box gives one `all` rule. Otherwise a fully checked
 * server gives one `server` rule, a partly checked server gives `tool` rules, and the rules of
 * unknown servers follow unchanged.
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

/**
 * Returns the check state of a server row: checked, mixed (some tools or an orphan tool rule), or
 * unchecked. An orphan tool rule keeps the server mixed, because the saved rules still include it.
 */
export function serverState(tree: ProfileTree, server: TreeServer): CheckState {
  if (tree.all || tree.servers[server.id]?.full) {
    return "checked";
  }
  /** Number of included tools that the server lists. */
  const count = checkedTools(tree, server).length;
  if (orphanTools(tree, server).length > 0) {
    return "mixed";
  }
  if (count === 0) {
    return "unchecked";
  }
  return count === server.tools.length ? "checked" : "mixed";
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
 * Returns a tree whose selection of `server` holds exactly the tools in `names`. No names remove
 * the server. Every tool of a server with tools becomes one server rule, because a fully checked
 * server includes the tools that it adds later.
 */
function withTools(tree: ProfileTree, server: TreeServer, names: string[]): ProfileTree {
  if (names.length === 0) {
    return withSelection(tree, server.id);
  }
  if (server.tools.length > 0 && server.tools.every((name) => names.includes(name))) {
    return withSelection(tree, server.id, { full: true, tools: [] });
  }
  return withSelection(tree, server.id, { full: false, tools: names });
}

/** Returns a tree with a whole server checked as a server rule, or removed. */
export function setServerChecked(
  tree: ProfileTree,
  serverId: string,
  checked: boolean,
): ProfileTree {
  return withSelection(tree, serverId, checked ? { full: true, tools: [] } : undefined);
}

/** Returns a tree with one tool checked or unchecked. */
export function setToolChecked(
  tree: ProfileTree,
  server: TreeServer,
  toolName: string,
  checked: boolean,
): ProfileTree {
  /** Tools included before the change; unknown names that a tool rule keeps stay in the list. */
  const current = tree.servers[server.id]?.full
    ? server.tools
    : (tree.servers[server.id]?.tools ?? []);
  /** Tools included after the change. */
  const next = checked
    ? current.includes(toolName)
      ? current
      : [...current, toolName]
    : current.filter((name) => name !== toolName);
  return withTools(tree, server, next);
}

/**
 * Returns a tree with the tools in `names` added to the selection of `server`. It only adds
 * access: when no name is new, the tree comes back unchanged, so a server rule of a server
 * without tools survives.
 */
export function checkTools(tree: ProfileTree, server: TreeServer, names: string[]): ProfileTree {
  /** Tools included before the change. */
  const current = tree.servers[server.id]?.full
    ? server.tools
    : (tree.servers[server.id]?.tools ?? []);
  /** Names that the selection does not include yet. */
  const added = names.filter((name) => !current.includes(name));
  if (added.length === 0) {
    return tree;
  }
  return withTools(tree, server, [...current, ...added]);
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
