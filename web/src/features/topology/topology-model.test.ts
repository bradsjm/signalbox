/**
 * Contract: `buildTopology` turns clients, servers, profiles, and live counters into the nodes and
 * edges of the Topology graph (TDS 6.4.2): one edge per route that a profile allows plus every
 * live edge with calls, window counters, `activeOnly`, tool nodes, and stroke width by call rate.
 * The built-in Signalbox tools (server ID `signalbox`, TDS 5.11) are a server node in the first row
 * while a shown client's profile has a level other than `off` or a shown client called them.
 * Defect: a wrong route from a profile rule, a counter of the wrong window, a dropped or invented
 * edge, a live ID that is not in the lists reaching the graph, or a wrong stroke width shows the
 * user a topology that does not match the gateway. Two edge labels on one spot hide each other, so
 * the user cannot read or click the lower one. Signalbox tool calls dropped as an unknown server,
 * or a Signalbox node for a gateway where no client can use them, misreport who uses them.
 * `relatedIds` names the part of the graph that stays visible while the user points at a node.
 * Defect: the routes of another client stay in view, or a related server fades, so the isolation
 * shows a false answer to "what can this client use".
 * No stronger test exists: the model is pure logic; no Go or browser test checks these rules.
 */
import { describe, expect, it } from "vitest";
import type { Client, EdgeLive, Profile, Rule, Server, ToolEdgeLive } from "@/api/gen/signalbox";
import { emptyLive, type LiveState } from "@/live/live-state";
import {
  buildTopology,
  relatedIds,
  type TopologyInput,
  type TopologyWindow,
} from "./topology-model";

/** Builds a client with the given ID, name, and profile. */
const client = (id: string, name: string, profileId: string): Client => ({
  createdAt: "2026-01-01T00:00:00Z",
  description: "",
  id,
  name,
  profileId,
  exposure: "direct",
  pinnedTools: [],
  tokenPrefix: "",
});

/** Builds a server with the given ID and display name; the double sets only the fields that the model reads, so the cast skips the rest. */
const server = (id: string, displayName: string): Server =>
  ({
    id,
    displayName,
    icon: "",
    spec: { kind: "remote", env: null },
    status: { state: "Ready", healthy: true },
    capabilities: { tools: 3 },
  }) as unknown as Server;

/** Builds a profile with the given rules. */
const profile = (id: string, rules: Rule[]): Profile => ({
  id,
  name: id,
  builtIn: false,
  description: "",
  createdAt: "",
  updatedAt: "",
  rules,
  signalboxTools: "off",
});

/** Builds a live edge; the counters default to zero. */
const edge = (clientId: string, serverId: string, over: Partial<EdgeLive> = {}): EdgeLive => ({
  clientId,
  serverId,
  calls60s: 0,
  calls5m: 0,
  calls60m: 0,
  errors60s: 0,
  errors5m: 0,
  errors60m: 0,
  inFlight: 0,
  lastCallAt: "",
  lastTool: "",
  p95Ms: 0,
  ...over,
});

/** Builds a live tool edge; the counters default to zero. */
const toolEdge = (
  clientId: string,
  serverId: string,
  tool: string,
  over: Partial<ToolEdgeLive> = {},
): ToolEdgeLive => ({
  clientId,
  serverId,
  tool,
  calls60s: 0,
  calls5m: 0,
  calls60m: 0,
  errors60s: 0,
  errors5m: 0,
  errors60m: 0,
  lastCallAt: "",
  lastTool: tool,
  p95Ms: 0,
  ...over,
});

/** Builds a live state from edges and tool edges. */
function liveOf(edges: EdgeLive[], toolEdges: ToolEdgeLive[] = []): LiveState {
  return {
    ...emptyLive(),
    edges: Object.fromEntries(edges.map((e) => [`${e.clientId}|${e.serverId}`, e])),
    toolEdges: Object.fromEntries(
      toolEdges.map((e) => [`${e.clientId}|${e.serverId}|${e.tool}`, e]),
    ),
  };
}

/** Clients: `c-all` sees everything, `c-srv` one server, `c-tool` one tool, `c-none` nothing. */
const CLIENTS = [
  client("c-all", "Zeta", "p-all"),
  client("c-srv", "Alpha", "p-srv"),
  client("c-tool", "Mid", "p-tool"),
  client("c-none", "Nope", "p-none"),
];

/** Servers named so that the name order differs from the ID order. */
const SERVERS = [server("s1", "Beta"), server("s2", "Alpha")];

/** Profiles of the clients. */
const PROFILES = [
  profile("p-all", [{ kind: "all" }]),
  profile("p-srv", [{ kind: "server", serverId: "s1" }]),
  profile("p-tool", [{ kind: "tool", serverId: "s2", toolName: "echo" }]),
  profile("p-none", []),
];

/** Builds an input over the shared lists with the given overrides. */
function input(over: Partial<TopologyInput> = {}): TopologyInput {
  return {
    clients: CLIENTS,
    servers: SERVERS,
    profiles: PROFILES,
    live: emptyLive(),
    window: "5m",
    activeOnly: false,
    ...over,
  };
}

/** Returns the sorted `source>target` pairs of the edges. */
function pairs(topology: ReturnType<typeof buildTopology>): string[] {
  return topology.edges.map((e) => `${e.source}>${e.target}`).sort();
}

describe("buildTopology", () => {
  it("draws one edge per route that the rules all, server, and tool allow", () => {
    expect(pairs(buildTopology(input()))).toEqual([
      "client:c-all>server:s1",
      "client:c-all>server:s2",
      "client:c-srv>server:s1",
      "client:c-tool>server:s2",
    ]);
  });

  it("lays out columns by name with the gateway above the gap between clients and servers", () => {
    const { nodes } = buildTopology(input());
    const at = (id: string) => nodes.find((n) => n.id === id)?.position;
    expect(at("client:c-srv")).toEqual({ x: 0, y: 0 });
    expect(at("client:c-tool")).toEqual({ x: 0, y: 72 });
    expect(at("client:c-none")).toEqual({ x: 0, y: 144 });
    expect(at("client:c-all")).toEqual({ x: 0, y: 216 });
    expect(at("server:s2")).toEqual({ x: 640, y: 0 });
    expect(at("server:s1")).toEqual({ x: 640, y: 72 });
    // The gateway sits above the first row, centered over the 240..640 gap, so no edge crosses it.
    const gateway = nodes.find((n) => n.id === "gateway");
    expect(gateway?.position).toEqual({ x: 372, y: -56 });
    expect(gateway?.width).toBe(136);
    expect(gateway?.height).toBe(36);
  });

  it("reports the counters of the selected window and the live facts of the edge", () => {
    const live = liveOf([
      edge("c-all", "s1", {
        calls60s: 1,
        calls5m: 5,
        calls60m: 60,
        errors60s: 0,
        errors5m: 2,
        errors60m: 7,
        p95Ms: 120,
        lastTool: "echo",
        lastCallAt: "2026-01-01T00:00:00Z",
        inFlight: 2,
      }),
    ]);
    const expected: Record<TopologyWindow, [number, number]> = {
      "1m": [1, 0],
      "5m": [5, 2],
      "1h": [60, 7],
    };
    for (const window of ["1m", "5m", "1h"] as const) {
      const found = buildTopology(input({ live, window })).edges.find(
        (e) => e.id === "route:c-all|s1",
      );
      expect([found?.data?.calls, found?.data?.errors]).toEqual(expected[window]);
      expect(found?.data?.p95Ms).toBe(120);
      expect(found?.data?.lastTool).toBe("echo");
      expect(found?.data?.inFlight).toBe(2);
      expect(found?.animated).toBe(true);
    }
  });

  it("reports no last call time for the Go zero time of an edge whose first call is in flight", () => {
    const live = liveOf([edge("c-all", "s1", { lastCallAt: "0001-01-01T00:00:00Z", inFlight: 1 })]);
    const found = buildTopology(input({ live })).edges.find((e) => e.id === "route:c-all|s1");
    expect(found?.data?.lastCallAt).toBe("");
  });

  it("colors an edge red only for errors in the last minute", () => {
    const live = liveOf([
      edge("c-all", "s1", { calls5m: 3, errors5m: 3, errors60s: 0 }),
      edge("c-all", "s2", { calls5m: 3, calls60s: 1, errors5m: 3, errors60s: 1 }),
    ]);
    const edges = buildTopology(input({ live })).edges;
    // Active without errors in the last minute is Ink 3; with errors it is the Stop Red base.
    expect(edges.find((e) => e.id === "route:c-all|s1")?.style?.stroke).toBe(
      "var(--muted-foreground)",
    );
    expect(edges.find((e) => e.id === "route:c-all|s2")?.style?.stroke).toBe("var(--signal-red)");
  });

  it("draws a live edge with calls although the profile no longer allows it, and skips one without calls in the window", () => {
    const live = liveOf([
      edge("c-none", "s1", { calls5m: 4 }),
      edge("c-none", "s2", { calls60m: 9 }),
    ]);
    expect(pairs(buildTopology(input({ live, window: "5m" })))).toContain(
      "client:c-none>server:s1",
    );
    expect(pairs(buildTopology(input({ live, window: "5m" })))).not.toContain(
      "client:c-none>server:s2",
    );
    expect(pairs(buildTopology(input({ live, window: "1h" })))).toContain(
      "client:c-none>server:s2",
    );
  });

  it("drops edges without calls and without calls in flight when activeOnly is set", () => {
    const live = liveOf([
      edge("c-all", "s1", { calls5m: 2 }),
      edge("c-srv", "s1", { inFlight: 1 }),
    ]);
    expect(pairs(buildTopology(input({ live, activeOnly: true })))).toEqual([
      "client:c-all>server:s1",
      "client:c-srv>server:s1",
    ]);
  });

  it("ignores live IDs that are not in the client or server lists", () => {
    const live = liveOf(
      [edge("ghost", "s1", { calls5m: 5 }), edge("c-all", "ghost", { calls5m: 5 })],
      [toolEdge("ghost", "s1", "echo", { calls5m: 5 })],
    );
    const topology = buildTopology(input({ live, toolsOf: "s1" }));
    expect(pairs(topology).filter((p) => p.includes("ghost"))).toEqual([]);
    expect(topology.nodes.filter((n) => n.type === "tool")).toEqual([]);
  });

  it("adds the tool column of the selected server with counts summed over clients", () => {
    const live = liveOf(
      [],
      [
        toolEdge("c-all", "s1", "zeta", { calls5m: 2, p95Ms: 30 }),
        toolEdge("c-srv", "s1", "zeta", { calls5m: 3, p95Ms: 50 }),
        toolEdge("c-all", "s1", "alpha", { calls5m: 1 }),
        toolEdge("c-all", "s2", "other", { calls5m: 9 }),
      ],
    );
    const topology = buildTopology(input({ live, toolsOf: "s1" }));
    const tools = topology.nodes.filter((n) => n.type === "tool");
    expect(tools.map((n) => [n.id, n.position])).toEqual([
      ["tool:s1|alpha", { x: 960, y: 0 }],
      ["tool:s1|zeta", { x: 960, y: 72 }],
    ]);
    const toolEdges = topology.edges.filter(
      (e) => e.source === "server:s1" && e.id.startsWith("toolroute"),
    );
    expect(toolEdges.map((e) => [e.target, e.data?.calls, e.data?.p95Ms])).toEqual([
      ["tool:s1|alpha", 1, 0],
      ["tool:s1|zeta", 5, 50],
    ]);
  });

  it("sets the stroke width from the calls per minute: 1 at 0, 2 at 1, 7 at 100", () => {
    const widthFor = (calls60s: number) =>
      buildTopology(
        input({ live: liveOf([edge("c-all", "s1", { calls60s })]), window: "1m" }),
      ).edges.find((e) => e.id === "route:c-all|s1")?.style?.strokeWidth;
    expect(widthFor(0)).toBe(1);
    expect(widthFor(1)).toBe(2);
    expect(widthFor(100)).toBe(7);
    // 5 calls in 5 minutes is 1 call per minute.
    const live = liveOf([edge("c-all", "s1", { calls5m: 5 })]);
    expect(
      buildTopology(input({ live, window: "5m" })).edges.find((e) => e.id === "route:c-all|s1")
        ?.style?.strokeWidth,
    ).toBe(2);
  });

  it("routes each client whose profile has a Signalbox tools level to a node in the first server row", () => {
    const profiles = PROFILES.map((p) =>
      p.id === "p-srv" ? { ...p, signalboxTools: "read" as const } : p,
    );
    const topology = buildTopology(input({ profiles }));
    expect(pairs(topology)).toEqual([
      "client:c-all>server:s1",
      "client:c-all>server:s2",
      "client:c-srv>server:s1",
      "client:c-srv>server:signalbox",
      "client:c-tool>server:s2",
    ]);
    const at = (id: string) => topology.nodes.find((n) => n.id === id)?.position;
    expect(at("server:signalbox")).toEqual({ x: 640, y: 0 });
    expect(at("server:s2")).toEqual({ x: 640, y: 72 });
    expect(at("server:s1")).toEqual({ x: 640, y: 144 });
    expect(topology.nodes.find((n) => n.id === "server:signalbox")?.data).toMatchObject({
      builtIn: true,
    });
    // The server filter keeps the node alone, and a filter for another server hides it.
    const servers = (over: Partial<TopologyInput>) =>
      buildTopology(input({ profiles, ...over }))
        .nodes.filter((n) => n.type === "server")
        .map((n) => n.id);
    expect(servers({ serverId: "signalbox" })).toEqual(["server:signalbox"]);
    expect(servers({ serverId: "s1" })).toEqual(["server:s1"]);
    // The client filter on a client without a level hides it too.
    expect(servers({ clientId: "c-all" })).toEqual(["server:s2", "server:s1"]);
  });

  it("shows Signalbox tool calls of a client without a level only while they are in the window", () => {
    const live = liveOf(
      [edge("c-none", "signalbox", { calls60m: 2 })],
      [toolEdge("c-none", "signalbox", "signalbox__status", { calls60m: 2 })],
    );
    const hour = buildTopology(input({ live, window: "1h", toolsOf: "signalbox" }));
    expect(pairs(hour)).toEqual([
      "client:c-all>server:s1",
      "client:c-all>server:s2",
      "client:c-none>server:signalbox",
      "client:c-srv>server:s1",
      "client:c-tool>server:s2",
      "server:signalbox>tool:signalbox|signalbox__status",
    ]);
    const fiveMinutes = buildTopology(input({ live, window: "5m" }));
    expect(fiveMinutes.nodes.some((n) => n.id === "server:signalbox")).toBe(false);
  });

  it("places the call labels of a dense graph so that no two labels overlap", () => {
    const clients = Array.from({ length: 4 }, (_, i) => client(`c${i}`, `Client ${i}`, "p-all"));
    const servers = Array.from({ length: 4 }, (_, i) => server(`s${i}`, `Server ${i}`));
    const live = liveOf(
      clients.flatMap((c) => servers.map((srv) => edge(c.id, srv.id, { calls5m: 3 }))),
    );
    const { nodes, edges } = buildTopology(input({ clients, servers, live }));
    const y = (id: string) => (nodes.find((n) => n.id === id)?.position.y ?? 0) + 28;
    // centers holds the label center of each route, on the line from x 240 to x 640.
    const centers = edges.map((e) => {
      const at = e.data?.labelAt ?? 0.5;
      return { x: 240 + 400 * at, y: y(e.source) + (y(e.target) - y(e.source)) * at };
    });
    expect(centers).toHaveLength(16);
    for (const [i, a] of centers.entries()) {
      for (const b of centers.slice(i + 1)) {
        expect(Math.abs(a.x - b.x) >= 88 || Math.abs(a.y - b.y) >= 28).toBe(true);
      }
    }
  });
});

describe("relatedIds", () => {
  /** Edges of the shared lists with the tool column of `s1`. */
  const { edges } = buildTopology(
    input({
      toolsOf: "s1",
      live: liveOf(
        [edge("c-all", "s1", { calls5m: 1 })],
        [toolEdge("c-all", "s1", "echo", { calls5m: 1 })],
      ),
    }),
  );

  it("returns the routes of a client with their servers and the tools of those servers", () => {
    expect([...relatedIds(edges, "client:c-srv")].sort()).toEqual([
      "client:c-srv",
      "route:c-srv|s1",
      "server:s1",
      "tool:s1|echo",
      "toolroute:s1|echo",
    ]);
  });

  it("returns the clients of a server, but not the other servers of those clients", () => {
    expect([...relatedIds(edges, "server:s2")].sort()).toEqual([
      "client:c-all",
      "client:c-tool",
      "route:c-all|s2",
      "route:c-tool|s2",
      "server:s2",
    ]);
  });

  it("returns only the node of a client without routes", () => {
    expect([...relatedIds(edges, "client:c-none")]).toEqual(["client:c-none"]);
  });
});
