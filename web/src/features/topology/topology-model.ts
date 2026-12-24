import type { Edge, Node } from "@xyflow/react";
import type { Client, EdgeLive, Profile, Server, ToolEdgeLive } from "@/api/gen/signalbox";
import { rulesToTree } from "@/features/profiles/profile-rules";
import { SIGNALBOX_SERVER_ID, SIGNALBOX_SERVER_NAME } from "@/lib/server-names";
import { edgeKey, type LiveState } from "@/live/live-state";

/** Time window of the call counters on the graph. */
export type TopologyWindow = "1m" | "5m" | "1h";

/** Horizontal position of each node column of the graph. */
export const COLUMN_X = { client: 0, server: 640, tool: 960 } as const;

/** Vertical distance between two rows. */
export const ROW_HEIGHT = 72;

/** Height of one client, server, or tool node; the rest of a row is the gap. */
export const NODE_HEIGHT = 56;

/** Width of the client, server, and tool nodes. */
export const NODE_WIDTH = 240;

/** Width of the gateway node. */
export const GATEWAY_WIDTH = 136;

/** Height of the gateway node. */
export const GATEWAY_HEIGHT = 36;

/**
 * Top-left corner of the gateway node: centered over the gap between the client and server
 * columns, above the first row, so the client-to-server edges pass below it and never cross it.
 */
export const GATEWAY_POSITION = {
  x: (COLUMN_X.client + NODE_WIDTH + COLUMN_X.server - GATEWAY_WIDTH) / 2,
  y: -(GATEWAY_HEIGHT + 20),
} as const;

/** Length of each window in minutes, to turn a call count into a rate. */
const WINDOW_MINUTES: Record<TopologyWindow, number> = { "1m": 1, "5m": 5, "1h": 60 };

/** Everything that `buildTopology` needs. */
export type TopologyInput = {
  /** Clients to show; the caller leaves out the clients that the UI hides. */
  clients: Client[];
  /** Servers to show. */
  servers: Server[];
  /** Profiles, for the routes that each client may use. */
  profiles: Profile[];
  /** Live state with the counters of each edge. */
  live: LiveState;
  /** Window of the call counters. */
  window: TopologyWindow;
  /** Show only this client when set. */
  clientId?: string | undefined;
  /** Show only this server when set. */
  serverId?: string | undefined;
  /** Drop the edges that have no call in the window and no call in flight. */
  activeOnly: boolean;
  /** ID of the server whose tools the graph adds as a fourth column. */
  toolsOf?: string | undefined;
};

/** Data of a client node. */
export type ClientNodeData = {
  /** Client ID. */
  clientId: string;
  /** Client name. */
  name: string;
  /** Agent name from the live state, empty when unknown. */
  agentName: string;
  /** Agent version from the live state, empty when unknown. */
  agentVersion: string;
  /** Presence value: `active`, `idle`, or `offline`. */
  presence: string;
  /** Protocol era from the live state, empty when unknown. */
  era: string;
};

/** Data of a server node. */
export type ServerNodeData = {
  /** Server ID. */
  serverId: string;
  /** Display name. */
  name: string;
  /** Stored icon name. */
  icon: string;
  /** Image advertised by the MCP server. */
  iconSrc?: string;
  /** Source kind of the server, for example `remote`. */
  kind: string;
  /** Supervisor state name. */
  state: string;
  /** Health flag. */
  healthy: boolean;
  /** Number of tools that the server lists; 0 for the built-in Signalbox tools, whose count depends on the profile. */
  tools: number;
  /** True for the built-in Signalbox tools, which have no server page. */
  builtIn: boolean;
};

/** Data of a tool node. */
export type ToolNodeData = {
  /** Server ID of the tool. */
  serverId: string;
  /** Tool name. */
  tool: string;
};

/** Data of the gateway node; it holds no values. */
export type GatewayNodeData = Record<string, never>;

/** Data of an edge: the counters of its window and the facts that the label and the pulses show. */
export type RouteEdgeData = {
  /** Client ID, empty on a server-to-tool edge. */
  clientId: string;
  /** Client name, empty on a server-to-tool edge. */
  clientName: string;
  /** Server ID. */
  serverId: string;
  /** Server display name. */
  serverName: string;
  /** Tool name on a server-to-tool edge, empty otherwise. */
  tool: string;
  /** Finished calls in the window. */
  calls: number;
  /** Finished calls with an error in the window. */
  errors: number;
  /** Finished calls in the last 60 seconds. */
  calls60s: number;
  /** Finished calls with an error in the last 60 seconds. */
  errors60s: number;
  /** 95th percentile duration of the edge in milliseconds. */
  p95Ms: number;
  /** Name of the tool of the latest call, empty when none. */
  lastTool: string;
  /** RFC 3339 time of the latest call, empty when none. */
  lastCallAt: string;
  /** Calls in flight now. */
  inFlight: number;
  /** Arrival times in milliseconds of the calls that finished lately, for the pulses. */
  pulses: number[];
  /** Window of the counters. */
  window: TopologyWindow;
  /** Place of the label on the line, from 0 (source) to 1 (target); `buildTopology` picks it so that no two labels of client-to-server edges overlap. */
  labelAt: number;
};

/** Node of the graph; the type picks the component that draws it. */
export type TopologyNode = Node<
  ClientNodeData | ServerNodeData | ToolNodeData | GatewayNodeData,
  "client" | "server" | "tool" | "gateway"
>;

/** Edge of the graph. */
export type TopologyEdge = Edge<RouteEdgeData, "route">;

/** Nodes and edges of the graph. */
export type Topology = {
  /** Gateway, client, server, and tool nodes. */
  nodes: TopologyNode[];
  /** Client-to-server edges and server-to-tool edges. */
  edges: TopologyEdge[];
};

/** Item that the user selected on the graph or in the table. */
export type TopologySelection =
  | { kind: "client"; clientId: string }
  | { kind: "server"; serverId: string }
  | { kind: "edge"; clientId: string; serverId: string };

/** No-call pulse list that all edges without pulses share. */
const NO_PULSES: number[] = [];

/** Server node data of the built-in Signalbox tools; the gateway serves them, so they are always ready. */
const SIGNALBOX_NODE: ServerNodeData = {
  serverId: SIGNALBOX_SERVER_ID,
  name: SIGNALBOX_SERVER_NAME,
  icon: "",
  kind: "builtin",
  state: "Ready",
  healthy: true,
  tools: 0,
  builtIn: true,
};

/** Returns the stroke width of an edge: 1 plus the base-2 logarithm of the calls per minute, at most 7. */
export function strokeWidth(callsPerMinute: number): number {
  return 1 + Math.min(6, Math.log2(1 + callsPerMinute));
}

/** Returns the calls and errors of an edge or tool edge in a window. */
export function counters(
  live: EdgeLive | ToolEdgeLive,
  window: TopologyWindow,
): { calls: number; errors: number } {
  if (window === "1m") {
    return { calls: live.calls60s, errors: live.errors60s };
  }
  if (window === "5m") {
    return { calls: live.calls5m, errors: live.errors5m };
  }
  return { calls: live.calls60m, errors: live.errors60m };
}

/**
 * Returns the style of an edge from its counters: a 1px Hairline Strong line while idle, Ink 3 and
 * wider with more calls, and Stop Red with errors in the last minute.
 */
function edgeStyle(
  calls: number,
  errors60s: number,
  window: TopologyWindow,
): TopologyEdge["style"] {
  return {
    strokeWidth: strokeWidth(calls / WINDOW_MINUTES[window]),
    stroke:
      errors60s > 0 ? "var(--signal-red)" : calls > 0 ? "var(--muted-foreground)" : "var(--input)",
  };
}

/** Returns the server IDs that the profile of a client allows. */
function allowedServers(client: Client, profiles: Profile[], servers: Server[]): Set<string> {
  /** Profile of the client; a missing profile allows nothing. */
  const profile = profiles.find((candidate) => candidate.id === client.profileId);
  /** Only the listed servers below can contribute an edge. */
  const tree = rulesToTree(profile?.rules ?? null);
  return new Set(
    servers
      .filter((server) => {
        /** Selection of the server, if any. */
        const selection = tree.servers[server.id];
        return (
          tree.all || (selection !== undefined && (selection.full || selection.tools.length > 0))
        );
      })
      .map((server) => server.id),
  );
}

/** Returns the layout `y` of row `index`. */
function rowY(index: number): number {
  return index * ROW_HEIGHT;
}

/**
 * Builds the nodes and edges of the topology graph. One edge joins each client to each server
 * that its profile allows, plus each live edge with calls in the window. Live entries for a
 * client or server that is not in the lists are ignored. The built-in Signalbox tools take the
 * first server row while a shown client's profile has a Signalbox tools level other than `off`
 * or a shown client called them in the window; that profile level allows the route.
 */
export function buildTopology(input: TopologyInput): Topology {
  /** Clients that pass the filter, sorted by name. */
  const clients = input.clients
    .filter((client) => !input.clientId || client.id === input.clientId)
    .sort((a, b) => a.name.localeCompare(b.name));
  /** IDs of the shown clients. */
  const clientIds = new Set(clients.map((client) => client.id));
  /** Listed servers that pass the filter, sorted by display name. */
  const listed = input.servers
    .filter((server) => !input.serverId || server.id === input.serverId)
    .sort((a, b) => a.displayName.localeCompare(b.displayName));
  /** IDs of the shown clients whose profile allows the Signalbox tools. */
  const signalboxUsers = new Set(
    clients
      .filter(
        (client) =>
          (input.profiles.find((profile) => profile.id === client.profileId)?.signalboxTools ??
            "off") !== "off",
      )
      .map((client) => client.id),
  );
  /** True when the Signalbox tools pass the server filter and a shown client may use or used them. */
  const signalboxShown =
    (!input.serverId || input.serverId === SIGNALBOX_SERVER_ID) &&
    (signalboxUsers.size > 0 ||
      Object.values(input.live.edges).some(
        (live) =>
          live.serverId === SIGNALBOX_SERVER_ID &&
          clientIds.has(live.clientId) &&
          counters(live, input.window).calls > 0,
      ));
  /** Server column: the built-in Signalbox tools first when shown, then the listed servers. */
  const servers: ServerNodeData[] = [
    ...(signalboxShown ? [SIGNALBOX_NODE] : []),
    ...listed.map((server) => ({
      serverId: server.id,
      name: server.displayName,
      icon: server.icon,
      iconSrc: server.capabilities.iconSrc,
      kind: server.spec.kind,
      state: input.live.servers[server.id]?.state ?? server.status.state,
      healthy: input.live.servers[server.id]?.healthy ?? server.status.healthy,
      tools: server.capabilities.tools,
      builtIn: false,
    })),
  ];
  /** Client nodes. */
  const clientNodes: TopologyNode[] = clients.map((client, index) => {
    /** Live facts of the client. */
    const live = input.live.clients[client.id];
    return {
      id: `client:${client.id}`,
      type: "client",
      position: { x: COLUMN_X.client, y: rowY(index) },
      width: NODE_WIDTH,
      height: NODE_HEIGHT,
      draggable: false,
      focusable: false,
      ariaRole: "group",
      ariaLabel: `Client ${client.name}`,
      data: {
        clientId: client.id,
        name: client.name,
        agentName: live?.agentName ?? "",
        agentVersion: live?.agentVersion ?? "",
        presence: live?.presence ?? "offline",
        era: live?.era ?? "",
      },
    };
  });
  /** Server nodes. */
  const serverNodes: TopologyNode[] = servers.map((server, index) => ({
    id: `server:${server.serverId}`,
    type: "server",
    position: { x: COLUMN_X.server, y: rowY(index) },
    width: NODE_WIDTH,
    height: NODE_HEIGHT,
    draggable: false,
    focusable: false,
    ariaRole: "group",
    ariaLabel: `Server ${server.name}`,
    data: server,
  }));

  /** Edges by `clientId|serverId`, so a route that is both allowed and live appears once. */
  const routes = new Map<string, TopologyEdge>();
  /** Adds the edge of one pair with the live counters of the pair, if any. */
  const addRoute = (clientId: string, serverId: string): void => {
    /** Live edge of the pair, if any. */
    const live = input.live.edges[edgeKey(clientId, serverId)];
    /** Counters of the window. */
    const { calls, errors } = live ? counters(live, input.window) : { calls: 0, errors: 0 };
    /** Calls in flight. */
    const inFlight = live?.inFlight ?? 0;
    if (input.activeOnly && calls === 0 && inFlight === 0) {
      return;
    }
    routes.set(edgeKey(clientId, serverId), {
      id: `route:${edgeKey(clientId, serverId)}`,
      type: "route",
      source: `client:${clientId}`,
      target: `server:${serverId}`,
      animated: inFlight > 0,
      style: edgeStyle(calls, live?.errors60s ?? 0, input.window),
      data: {
        clientId,
        clientName: clients.find((client) => client.id === clientId)?.name ?? clientId,
        serverId,
        serverName: servers.find((server) => server.serverId === serverId)?.name ?? serverId,
        tool: "",
        calls,
        errors,
        calls60s: live?.calls60s ?? 0,
        errors60s: live?.errors60s ?? 0,
        p95Ms: live?.p95Ms ?? 0,
        lastTool: live?.lastTool ?? "",
        lastCallAt: live && Date.parse(live.lastCallAt) > 0 ? live.lastCallAt : "",
        inFlight,
        pulses: input.live.pulses[edgeKey(clientId, serverId)] ?? NO_PULSES,
        window: input.window,
        labelAt: 0.5,
      },
    });
  };
  /** IDs of the shown servers. */
  const serverIds = new Set(servers.map((server) => server.serverId));
  for (const client of clients) {
    for (const serverId of allowedServers(client, input.profiles, listed)) {
      addRoute(client.id, serverId);
    }
    if (signalboxShown && signalboxUsers.has(client.id)) {
      addRoute(client.id, SIGNALBOX_SERVER_ID);
    }
  }
  for (const live of Object.values(input.live.edges)) {
    if (
      clientIds.has(live.clientId) &&
      serverIds.has(live.serverId) &&
      counters(live, input.window).calls > 0
    ) {
      addRoute(live.clientId, live.serverId);
    }
  }
  placeLabels(
    [...routes.values()],
    (id) => clients.findIndex((client) => client.id === id),
    (id) => servers.findIndex((server) => server.serverId === id),
  );

  /** Tool nodes and their edges for the server in `toolsOf`. */
  const tools = buildTools(input, servers, clientIds);
  /** Gateway node: a label above the gap that the client-to-server edges span. */
  const gateway: TopologyNode = {
    id: "gateway",
    type: "gateway",
    position: { ...GATEWAY_POSITION },
    width: GATEWAY_WIDTH,
    height: GATEWAY_HEIGHT,
    draggable: false,
    selectable: false,
    focusable: false,
    data: {},
  };
  return {
    nodes: [gateway, ...clientNodes, ...serverNodes, ...tools.nodes],
    edges: [...routes.values(), ...tools.edges],
  };
}

/**
 * Returns the IDs of a client or server node, its routes, and the nodes at their other ends. The
 * tool edges and tool nodes of a server in the set belong to it too.
 */
export function relatedIds(edges: TopologyEdge[], nodeId: string): Set<string> {
  /** IDs found so far. */
  const related = new Set([nodeId]);
  // The client-to-server edges come first in the graph, so the servers are in the set before the
  // tool edges are read.
  for (const edge of edges) {
    if (
      edge.source === nodeId ||
      edge.target === nodeId ||
      (edge.data?.tool && related.has(edge.source))
    ) {
      related.add(edge.id).add(edge.source).add(edge.target);
    }
  }
  return related;
}

/** Smallest distance between the centers of two edge labels in each axis, so that they do not overlap: a label of up to five digits plus " calls" and the 24 px label height, with a margin. */
const LABEL_GAP = { x: 88, y: 28 } as const;

/** Places on the line that a label can take, from 0.15 to 0.85 in steps of 0.05, the middle first. */
const LABEL_SPOTS = Array.from({ length: 15 }, (_, index) => 0.15 + 0.05 * index).sort(
  (a, b) => Math.abs(a - 0.5) - Math.abs(b - 0.5),
);

/**
 * Sets the label place of each client-to-server edge that shows a label (an edge with calls). Each
 * label takes the place nearest the middle of its line that overlaps no label placed before it.
 * When every place overlaps, it takes the place with the fewest overlaps.
 */
function placeLabels(
  routes: TopologyEdge[],
  clientRow: (id: string) => number,
  serverRow: (id: string) => number,
): void {
  /** Centers of the labels placed so far. */
  const placed: { x: number; y: number }[] = [];
  for (const route of routes) {
    /** Data of the edge, where the place goes. */
    const data = route.data;
    if (!data || data.calls === 0) {
      continue;
    }
    /** Vertical center of the source and the target node. */
    const fromY = rowY(clientRow(data.clientId)) + NODE_HEIGHT / 2;
    const toY = rowY(serverRow(data.serverId)) + NODE_HEIGHT / 2;
    /** Best place so far and its overlap count. */
    let best = { at: 0.5, overlaps: Number.POSITIVE_INFINITY, x: 0, y: 0 };
    for (const at of LABEL_SPOTS) {
      /** Label center at this place; the line runs from the client's right side to the server's left side. */
      const x = NODE_WIDTH + (COLUMN_X.server - NODE_WIDTH) * at;
      const y = fromY + (toY - fromY) * at;
      /** Labels that a label at this place would overlap. */
      const overlaps = placed.filter(
        (other) => Math.abs(other.x - x) < LABEL_GAP.x && Math.abs(other.y - y) < LABEL_GAP.y,
      ).length;
      if (overlaps < best.overlaps) {
        best = { at, overlaps, x, y };
      }
      if (overlaps === 0) {
        break;
      }
    }
    data.labelAt = best.at;
    placed.push({ x: best.x, y: best.y });
  }
}

/**
 * Builds the tool column of the server in `toolsOf`: one node per tool with a tool edge of a shown
 * client, and one edge from the server to each tool with the counters summed over those clients.
 * The p95 of a sum is the largest p95, because percentiles do not add.
 */
function buildTools(
  input: TopologyInput,
  servers: ServerNodeData[],
  clientIds: Set<string>,
): { nodes: TopologyNode[]; edges: TopologyEdge[] } {
  /** Server of the tool column. */
  const serverId = input.toolsOf;
  if (!serverId || !servers.some((server) => server.serverId === serverId)) {
    return { nodes: [], edges: [] };
  }
  /** Summed counters by tool name. */
  const byTool = new Map<string, RouteEdgeData>();
  for (const live of Object.values(input.live.toolEdges)) {
    if (live.serverId !== serverId || !clientIds.has(live.clientId)) {
      continue;
    }
    /** Counters of this client and tool. */
    const { calls, errors } = counters(live, input.window);
    /** Sum so far for the tool. */
    const sum = byTool.get(live.tool) ?? {
      clientId: "",
      clientName: "",
      serverId,
      serverName: servers.find((server) => server.serverId === serverId)?.name ?? serverId,
      tool: live.tool,
      calls: 0,
      errors: 0,
      calls60s: 0,
      errors60s: 0,
      p95Ms: 0,
      lastTool: live.tool,
      lastCallAt: "",
      inFlight: 0,
      pulses: NO_PULSES,
      window: input.window,
      labelAt: 0.5,
    };
    sum.calls += calls;
    sum.errors += errors;
    sum.calls60s += live.calls60s;
    sum.errors60s += live.errors60s;
    sum.p95Ms = Math.max(sum.p95Ms, live.p95Ms);
    if (Date.parse(live.lastCallAt) > Date.parse(sum.lastCallAt || "1970-01-01T00:00:00Z")) {
      sum.lastCallAt = live.lastCallAt;
    }
    byTool.set(live.tool, sum);
  }
  /** Tools to draw, sorted by name. */
  const entries = [...byTool.entries()]
    .filter(([, sum]) => !input.activeOnly || sum.calls > 0)
    .sort(([a], [b]) => a.localeCompare(b));
  return {
    nodes: entries.map(([tool], index) => ({
      id: `tool:${serverId}|${tool}`,
      type: "tool",
      position: { x: COLUMN_X.tool, y: rowY(index) },
      width: NODE_WIDTH,
      height: NODE_HEIGHT,
      draggable: false,
      selectable: false,
      focusable: false,
      data: { serverId, tool },
    })),
    edges: entries.map(([tool, sum]) => ({
      id: `toolroute:${serverId}|${tool}`,
      type: "route",
      source: `server:${serverId}`,
      target: `tool:${serverId}|${tool}`,
      style: edgeStyle(sum.calls, sum.errors60s, input.window),
      data: sum,
    })),
  };
}
