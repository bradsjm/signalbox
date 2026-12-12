import type {
  ActivityItem,
  CallSummary,
  ClientLive,
  EdgeLive,
  LiveDelta,
  LiveSnapshot,
  ServerLive,
  ToolEdgeLive,
} from "@/api/gen/signalbox";

/** Most recent calls and activity items that the state keeps. */
export const MAX_RECENT = 200;

/** Window in milliseconds in which a finished call still counts as a pulse on its edge. */
export const PULSE_WINDOW_MS = 2000;

/** Live state of the gateway as the browser knows it; each part is replaced, never changed in place. */
export type LiveState = {
  /** Sequence number of the last applied snapshot or delta. */
  seq: number;
  /** Gateway time of the last applied snapshot or delta. */
  at: string;
  /** Live facts of each client, by client ID. */
  clients: Record<string, ClientLive>;
  /** Live facts of each server, by server ID. */
  servers: Record<string, ServerLive>;
  /** Client-to-server edges, by `${clientId}|${serverId}`. */
  edges: Record<string, EdgeLive>;
  /** Client-to-tool edges, by `${clientId}|${serverId}|${tool}`. */
  toolEdges: Record<string, ToolEdgeLive>;
  /** Finished calls, newest first, at most `MAX_RECENT`. */
  recentCalls: CallSummary[];
  /** Activity events, newest first, at most `MAX_RECENT`. */
  activity: ActivityItem[];
  /** Arrival times in milliseconds of finished calls per edge key, for the last `PULSE_WINDOW_MS`. */
  pulses: Record<string, number[]>;
};

/** Returns the state before the first snapshot arrives. */
export function emptyLive(): LiveState {
  return {
    seq: 0,
    at: "",
    clients: {},
    servers: {},
    edges: {},
    toolEdges: {},
    recentCalls: [],
    activity: [],
    pulses: {},
  };
}

/** Returns the edge key of a client-to-server pair. */
export function edgeKey(clientId: string, serverId: string): string {
  return `${clientId}|${serverId}`;
}

/** Returns the key of a client-to-tool edge. */
function toolEdgeKey(edge: ToolEdgeLive): string {
  return `${edge.clientId}|${edge.serverId}|${edge.tool}`;
}

/** Indexes a list by key; the wire encodes an empty list as null, which counts as empty. */
function indexBy<T>(list: T[] | null, key: (item: T) => string): Record<string, T> {
  /** Entries by key. */
  const out: Record<string, T> = {};
  for (const item of list ?? []) {
    out[key(item)] = item;
  }
  return out;
}

/** Merges a list into a record by key and returns the same record when the list is empty. */
function mergeBy<T>(
  base: Record<string, T>,
  list: T[] | null,
  key: (item: T) => string,
): Record<string, T> {
  return list && list.length > 0 ? { ...base, ...indexBy(list, key) } : base;
}

/**
 * Replaces clients, servers, edges, and tool edges with the snapshot and keeps recent calls and
 * activity, so a reconnect does not empty the feeds. Pulses outside the window are dropped.
 */
export function applySnapshot(state: LiveState, snap: LiveSnapshot, nowMs: number): LiveState {
  return {
    ...state,
    seq: snap.seq,
    at: snap.at,
    pulses:
      Object.keys(state.pulses).length > 0 ? updatePulses(state.pulses, [], nowMs) : state.pulses,
    clients: indexBy(snap.clients, (c) => c.id),
    servers: indexBy(snap.servers, (s) => s.id),
    edges: indexBy(snap.edges, (e) => edgeKey(e.clientId, e.serverId)),
    toolEdges: indexBy(snap.toolEdges, toolEdgeKey),
  };
}

/** Returns `pulses` plus one arrival time per call at `nowMs`, without times older than the window. */
function updatePulses(
  pulses: Record<string, number[]>,
  calls: CallSummary[],
  nowMs: number,
): Record<string, number[]> {
  /** Oldest time that still counts. */
  const cutoff = nowMs - PULSE_WINDOW_MS;
  /** Pulses that stay inside the window, by edge key. */
  const out: Record<string, number[]> = {};
  for (const [key, times] of Object.entries(pulses)) {
    /** Times of this edge inside the window. */
    const kept = times.filter((t) => t > cutoff);
    if (kept.length > 0) {
      out[key] = kept;
    }
  }
  for (const call of calls) {
    /** Edge of the call. */
    const key = edgeKey(call.clientId, call.serverId);
    // Only append to the fresh arrays above, never to a previous snapshot.
    out[key] ??= [];
    out[key].push(nowMs);
  }
  return out;
}

/**
 * Applies one delta. A delta whose `seq` is not newer than the state is ignored. Entries merge by
 * key, calls and activity go to the front newest first, and each finished call adds a pulse at
 * `nowMs` (the arrival time, so the pulse does not depend on the clock of the gateway).
 */
export function applyDelta(state: LiveState, delta: LiveDelta, nowMs: number): LiveState {
  if (delta.seq <= state.seq) {
    return state;
  }
  /** Calls of the delta; the gateway lists them oldest first. */
  const calls = delta.calls ?? [];
  /** Activity items of the delta; the gateway lists them oldest first. */
  const activity = delta.activity ?? [];
  /** Tool edges expire when their last call leaves the longest snapshot window. */
  const toolEdges = mergeBy(state.toolEdges, delta.toolEdges, toolEdgeKey);
  for (const edge of delta.toolEdges ?? []) {
    if (edge.calls60m === 0) {
      delete toolEdges[toolEdgeKey(edge)];
    }
  }
  return {
    ...state,
    seq: delta.seq,
    at: delta.at,
    clients: mergeBy(state.clients, delta.clients, (c) => c.id),
    servers: mergeBy(state.servers, delta.servers, (s) => s.id),
    edges: mergeBy(state.edges, delta.edges, (e) => edgeKey(e.clientId, e.serverId)),
    toolEdges,
    recentCalls:
      calls.length > 0
        ? calls.toReversed().concat(state.recentCalls).slice(0, MAX_RECENT)
        : state.recentCalls,
    activity:
      activity.length > 0
        ? activity.toReversed().concat(state.activity).slice(0, MAX_RECENT)
        : state.activity,
    pulses:
      calls.length > 0 || Object.keys(state.pulses).length > 0
        ? updatePulses(state.pulses, calls, nowMs)
        : state.pulses,
  };
}
