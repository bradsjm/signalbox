/**
 * Contract: `applySnapshot` and `applyDelta` keep the live state that the UI shows consistent with
 * the gateway stream: a stale delta is ignored, entries merge by key, the call and activity feeds
 * keep the newest 200 items newest first, pulses last 2 s, and a wire `null` list counts as empty.
 * Defect: applying a replayed delta would roll a client or edge back; a wrong merge key would drop
 * or duplicate an edge; an expired tool would linger until reconnect; a pulse that never expires would
 * keep an edge animated forever.
 * No stronger test covers this: no other test reads the live state.
 */
import { describe, expect, it } from "vitest";
import type { CallSummary, LiveDelta, LiveSnapshot } from "@/api/gen/signalbox";
import { applyDelta, applySnapshot, emptyLive, PULSE_WINDOW_MS } from "./live-state";

/** Builds a client entry. */
const client = (id: string, lastSeen: string) => ({
  id,
  agentName: "a",
  agentVersion: "1",
  era: "modern",
  protocolVersion: "2026-07-28",
  sourceIp: "192.0.2.1",
  presence: "active",
  lastSeen,
  openSessions: 1,
});

/** Builds an edge entry with the given 60 s call count. */
const edge = (clientId: string, serverId: string, calls60s: number) => ({
  clientId,
  serverId,
  calls60s,
  errors60s: 0,
  calls5m: 0,
  errors5m: 0,
  calls60m: calls60s,
  errors60m: 0,
  inFlight: 0,
  p95Ms: 0,
  lastTool: "",
  lastCallAt: "",
});

/** Builds a tool edge entry. */
const toolEdge = (clientId: string, serverId: string, tool: string, calls60s: number) => ({
  ...edge(clientId, serverId, calls60s),
  tool,
});

/** Builds a finished call. */
const call = (id: string, clientId = "c1", serverId = "s1"): CallSummary => ({
  id,
  clientId,
  serverId,
  agentName: "",
  agentVersion: "",
  era: "modern",
  durationMs: 1,
  error: "",
  kind: "tool",
  name: "echo",
  hasPayload: false,
  outcome: "ok",
  startedAt: "2026-01-01T00:00:00Z",
});

/** Builds a delta; every list defaults to null as on the wire. */
const delta = (seq: number, parts: Partial<LiveDelta> = {}): LiveDelta => ({
  seq,
  at: `t${seq}`,
  activity: null,
  calls: null,
  callsTruncated: false,
  clients: null,
  edges: null,
  servers: null,
  toolEdges: null,
  ...parts,
});

/** Builds a snapshot; every list defaults to null as on the wire. */
const snapshot = (seq: number, parts: Partial<LiveSnapshot> = {}): LiveSnapshot => ({
  seq,
  at: `t${seq}`,
  clients: null,
  edges: null,
  servers: null,
  toolEdges: null,
  ...parts,
});

describe("applySnapshot", () => {
  it("replaces the keyed parts, keeps the feeds, and reads null as empty", () => {
    let state = applySnapshot(
      emptyLive(),
      snapshot(5, {
        clients: [client("c1", "x"), client("c2", "x")],
        edges: [edge("c1", "s1", 1)],
        toolEdges: [toolEdge("c1", "s1", "echo", 1)],
        servers: [{ id: "s1", state: "Ready", healthy: true }],
      }),
      0,
    );
    expect(Object.keys(state.clients)).toEqual(["c1", "c2"]);
    expect(Object.keys(state.edges)).toEqual(["c1|s1"]);
    expect(Object.keys(state.toolEdges)).toEqual(["c1|s1|echo"]);
    state = applyDelta(state, delta(6, { calls: [call("k1")], activity: [] }), 100);
    state = applySnapshot(state, snapshot(9, { clients: [client("c2", "y")] }), 200);
    expect(state.seq).toBe(9);
    expect(Object.keys(state.clients)).toEqual(["c2"]);
    expect(state.edges).toEqual({});
    expect(state.servers).toEqual({});
    expect(state.recentCalls.map((c) => c.id)).toEqual(["k1"]);
  });
});

describe("applyDelta", () => {
  it("ignores a delta whose seq is not newer and returns the same object", () => {
    const base = applySnapshot(emptyLive(), snapshot(4, { clients: [client("c1", "old")] }), 0);
    expect(applyDelta(base, delta(4, { clients: [client("c1", "new")] }), 0)).toBe(base);
    expect(applyDelta(base, delta(3, { clients: [client("c1", "new")] }), 0)).toBe(base);
    expect(
      applyDelta(base, delta(5, { clients: [client("c1", "new")] }), 0).clients.c1?.lastSeen,
    ).toBe("new");
  });

  it("merges entries by key and leaves other entries and untouched parts alone", () => {
    const base = applySnapshot(
      emptyLive(),
      snapshot(1, {
        clients: [client("c1", "a"), client("c2", "a")],
        edges: [edge("c1", "s1", 1), edge("c1", "s2", 1)],
        toolEdges: [toolEdge("c1", "s1", "echo", 1), toolEdge("c1", "s1", "ping", 1)],
      }),
      0,
    );
    const next = applyDelta(
      base,
      delta(2, {
        clients: [client("c2", "b")],
        edges: [edge("c1", "s1", 7)],
        toolEdges: [toolEdge("c1", "s1", "ping", 9)],
      }),
      0,
    );
    expect(next.clients.c1?.lastSeen).toBe("a");
    expect(next.clients.c2?.lastSeen).toBe("b");
    expect(next.edges["c1|s1"]?.calls60s).toBe(7);
    expect(next.edges["c1|s2"]?.calls60s).toBe(1);
    expect(next.toolEdges["c1|s1|echo"]?.calls60s).toBe(1);
    expect(next.toolEdges["c1|s1|ping"]?.calls60s).toBe(9);
    expect(next.servers).toBe(base.servers);
    expect(next.recentCalls).toBe(base.recentCalls);
    expect(next.activity).toBe(base.activity);
  });

  it("removes only the expired tool without changing previous snapshots", () => {
    const base = applySnapshot(
      emptyLive(),
      snapshot(1, { toolEdges: [toolEdge("c", "s", "a", 1), toolEdge("c", "s", "b", 1)] }),
      0,
    );
    const next = applyDelta(base, delta(2, { toolEdges: [toolEdge("c", "s", "a", 0)] }), 1);
    expect(Object.keys(next.toolEdges)).toEqual(["c|s|b"]);
    expect(base.toolEdges["c|s|a"]?.calls60m).toBe(1);
  });

  it("puts newest calls and activity first and keeps at most 200", () => {
    let state = emptyLive();
    for (let seq = 1; seq <= 3; seq++) {
      // Each delta lists its calls oldest first, as the gateway does.
      state = applyDelta(
        state,
        delta(seq, {
          calls: [call(`c${seq}a`), call(`c${seq}b`)],
          activity: [
            {
              id: `a${seq}a`,
              actor: "admin",
              at: "",
              subjectId: "",
              subjectType: "",
              summary: "",
              type: "",
            },
            {
              id: `a${seq}b`,
              actor: "admin",
              at: "",
              subjectId: "",
              subjectType: "",
              summary: "",
              type: "",
            },
          ],
        }),
        0,
      );
    }
    expect(state.recentCalls.map((c) => c.id)).toEqual(["c3b", "c3a", "c2b", "c2a", "c1b", "c1a"]);
    expect(state.activity.map((a) => a.id)).toEqual(["a3b", "a3a", "a2b", "a2a", "a1b", "a1a"]);

    const many = Array.from({ length: 150 }, (_, i) => call(`x${i}`));
    state = applyDelta(state, delta(4, { calls: many }), 0);
    state = applyDelta(state, delta(5, { calls: many.map((c) => ({ ...c, id: `y${c.id}` })) }), 0);
    expect(state.recentCalls).toHaveLength(200);
    expect(state.recentCalls[0]?.id).toBe("yx149");
    expect(state.recentCalls[149]?.id).toBe("yx0");
    expect(state.recentCalls[150]?.id).toBe("x149");
    expect(state.recentCalls[199]?.id).toBe("x100");
  });

  it("keeps a pulse per finished call for 2 s and drops older ones", () => {
    let state = applyDelta(
      emptyLive(),
      delta(1, { calls: [call("a"), call("b", "c2", "s9")] }),
      1000,
    );
    expect(state.pulses).toEqual({ "c1|s1": [1000], "c2|s9": [1000] });
    state = applyDelta(state, delta(2, { calls: [call("c")] }), 1000 + PULSE_WINDOW_MS - 1);
    expect(state.pulses["c1|s1"]).toEqual([1000, 2999]);
    expect(state.pulses["c2|s9"]).toEqual([1000]);
    // A delta without calls still expires old pulses.
    state = applyDelta(state, delta(3), 1000 + PULSE_WINDOW_MS);
    expect(state.pulses).toEqual({ "c1|s1": [2999] });
    state = applyDelta(state, delta(4), 2999 + PULSE_WINDOW_MS);
    expect(state.pulses).toEqual({});
  });
});
