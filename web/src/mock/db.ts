import type {
  ActivityEvent,
  CallDetail,
  CallPayload,
  CallRecord,
  CallStats,
  CallSummaryItem,
  CallSummaryResult,
  Client,
  ClientBody,
  ClientLive,
  ClientWithToken,
  ConfigClient,
  ConfigDocument,
  ConfigImportItem,
  ConfigImportPreview,
  ConfigImportRequest,
  ConfigProfile,
  ConfigServer,
  ConsoleResult,
  CreateServerRequest,
  EdgeLive,
  LiveDelta,
  LiveSnapshot,
  LookupItem,
  PreviewOutputBody,
  Profile,
  ProfileBody,
  ProfileSignalboxTools,
  PromptPreviewBody,
  PruneResult,
  RegistryCredential,
  RegistryCredentialBody,
  ResourceReadBody,
  Rule,
  Secret,
  Server,
  ServerCapabilities,
  ServerLive,
  ServerSpec,
  SettingsPatch,
  ToolCallBody,
  ToolEdgeLive,
  ToolInfo,
  ToolPreset,
  ToolPresetBody,
  ToolSettingsInputBody,
  UpdateServerRequest,
} from "@/api/gen/signalbox";
import { isErrorOutcome } from "@/components/outcome";
import { SIGNALBOX_SERVER_ID } from "@/lib/server-names";
import {
  DAY,
  HOUR,
  isoAgo,
  MINUTE,
  MODERN_VERSION,
  type MockAgent,
  type MockRegistry,
  type MockSecret,
  type MockSeed,
  type MockServer,
} from "./fixtures";

/** Error that a mock handler throws to answer with RFC 9457 problem details. */
export class HttpError extends Error {
  /** HTTP status code of the response. */
  readonly status: number;
  /** Field errors of the problem. */
  readonly errors: { location: string; message: string; value?: unknown }[];

  /** Creates an error with a status, a title, and optional field errors. */
  constructor(
    status: number,
    title: string,
    errors: { location: string; message: string; value?: unknown }[] = [],
  ) {
    super(title);
    this.status = status;
    this.errors = errors;
  }
}

/** Returns a seeded pseudo-random generator (mulberry32), so every reload shows the same data. */
function seededRandom(seed: number): () => number {
  /** Generator state. */
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    /** Mixed state. */
    let t = state;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** Crockford base-32 alphabet of ULIDs. */
const ULID_ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
/** Install tag that container names carry, as the gateway derives it from the install ID. */
const INSTALL_TAG = "a3f9c1";
/** Window lengths of the call statistics and summaries. */
const WINDOWS: Record<string, number> = { "1h": HOUR, "24h": DAY, "7d": 7 * DAY };
/** Number of buckets in the call statistics. */
const STAT_BUCKETS = 60;

/** Returns the nearest-rank 95th percentile of the durations, or 0 for none. */
function p95(durations: number[]): number {
  if (durations.length === 0) {
    return 0;
  }
  /** Durations in ascending order. */
  const sorted = durations.toSorted((a, b) => a - b);
  return sorted[Math.ceil(sorted.length * 0.95) - 1] ?? 0;
}

/** Signalbox tools level of a profile: off, read, operate, or manage. */
export type SignalboxLevel = ProfileSignalboxTools;

/** Signalbox tool names by the lowest level that exposes them, as `policy.SystemToolNames` lists them. */
const SIGNALBOX_TOOLS: Record<Exclude<SignalboxLevel, "off">, string[]> = {
  read: [
    "status",
    "list_servers",
    "read_server_logs",
    "search_calls",
    "list_activity",
    "list_clients",
    "list_profiles",
  ],
  operate: ["control_server"],
  manage: ["save_server", "save_client", "save_profile", "delete"],
};

/** Returns the Signalbox tool names that a level exposes, without the prefix. */
function signalboxToolNames(level: SignalboxLevel): string[] {
  /** Levels from lowest to highest. */
  const order: Exclude<SignalboxLevel, "off">[] = ["read", "operate", "manage"];
  /** Rank of the level; off is -1 and exposes nothing. */
  const rank = order.indexOf(level as Exclude<SignalboxLevel, "off">);
  return order.slice(0, rank + 1).flatMap((l) => SIGNALBOX_TOOLS[l]);
}

/** Tool that a profile exposes, with its exposed name and its server. */
type ExposedTool = {
  /** Exposed name: server slug, separator, and the alias, tool name, or preset name. */
  name: string;
  /** Server that owns the tool. */
  entry: MockServer;
  /** Tool definition. */
  tool: ToolInfo;
};

/** Counters of one live edge over the last 60 seconds, 5 minutes, and 60 minutes. */
type EdgeCounters = Omit<EdgeLive, "clientId" | "serverId" | "inFlight">;

/** Listener of live deltas. */
export type DeltaListener = (delta: LiveDelta) => void;

/**
 * In-memory replacement of the gateway state. It answers the admin API, keeps a generated call
 * history, simulates live traffic, and publishes live deltas the way the gateway does.
 */
export class MockDb {
  /** Seeded random generator. */
  readonly random: () => number;
  /** Servers by ID. */
  readonly servers = new Map<string, MockServer>();
  /** Profiles in creation order. */
  profiles: Profile[];
  /** Clients in creation order. */
  clients: Client[];
  /** Agents that generate traffic. */
  readonly agents: MockAgent[];
  /** Stored secrets. */
  secrets: MockSecret[];
  /** Registry credentials. */
  registries: MockRegistry[];
  /** Gateway settings. */
  settings: MockSeed["settings"];
  /** Docker engine status. */
  readonly docker: MockSeed["docker"];
  /** Tool presets by server ID, in creation order. */
  readonly presets = new Map<string, ToolPreset[]>();
  /** Admin activity, newest first. */
  activity: ActivityEvent[];
  /** Call records, oldest first. */
  readonly calls: CallRecord[] = [];
  /** Captured payloads by call ID; only calls made while payload capture was on have one. */
  readonly payloads = new Map<string, CallPayload>();
  /** Failure state that a server returns to after each start until its secret or spec changes. */
  readonly failures = new Map<string, { state: string; reason: string }>();
  /** Started OAuth sign-ins: state parameter to server ID. */
  readonly signIns = new Map<string, string>();
  /** True while the admin session is valid. */
  signedIn = true;
  /** Gateway start time. */
  readonly startedAt: string;
  /** Sequence number of the last published delta. */
  private seq = 1;
  /** Live delta listeners. */
  private readonly listeners = new Set<DeltaListener>();
  /** Last published state of each edge, by client and server, to publish only changes. */
  private readonly sentEdges = new Map<string, EdgeLive>();
  /** Last published state of each tool edge, by client, server, and tool. */
  private readonly sentToolEdges = new Map<string, ToolEdgeLive>();
  /** Start or stop generation of each server; a newer start or stop cancels pending steps. */
  private readonly generations = new Map<string, number>();
  /** Number of ticks so far, to publish container statistics every tenth tick. */
  private tickCount = 0;
  /** Number of orphaned objects that the next prune removes. */
  private orphans: PruneResult = { containers: 1, networks: 1, volumes: 0 };
  /** True while an import applies its items, so only its one `config.imported` event is recorded. */
  private muted = false;

  /** Creates the database from a seed and generates seven days of call history before `now`. */
  constructor(seed: MockSeed, now: number) {
    this.random = seededRandom(20261209);
    /** One seed server. */
    for (const entry of seed.servers) {
      this.servers.set(entry.server.id, entry);
    }
    this.profiles = seed.profiles;
    this.clients = seed.clients;
    this.agents = seed.agents;
    this.secrets = seed.secrets;
    this.registries = seed.registries;
    /** Server ID and presets of one seeded server. */
    for (const [serverId, presets] of Object.entries(seed.presets)) {
      this.presets.set(serverId, presets);
    }
    this.settings = seed.settings;
    this.docker = seed.docker;
    this.activity = seed.activity;
    this.startedAt = isoAgo(now, 3 * DAY + 5 * HOUR);
    this.generateHistory(now);
  }

  // ---- Helpers ----

  /** Returns a new ULID-shaped ID. */
  newId(): string {
    /** Time part, 10 characters. */
    let time = "";
    /** Remaining time value to encode. */
    let value = Date.now();
    /** Position of one time character. */
    for (let i = 0; i < 10; i++) {
      time = ULID_ALPHABET[value % 32] + time;
      value = Math.floor(value / 32);
    }
    /** Random part, 16 characters. */
    let rest = "";
    /** Position of one random character. */
    for (let i = 0; i < 16; i++) {
      rest += ULID_ALPHABET[Math.floor(this.random() * 32)];
    }
    return time + rest;
  }

  /** Returns a random element weighted by `weight`, or undefined for an empty list. */
  private pick<T>(items: T[], weight: (item: T) => number): T | undefined {
    /** Sum of all weights. */
    const total = items.reduce((sum, item) => sum + weight(item), 0);
    /** Random point in the weight range. */
    let point = this.random() * total;
    /** One candidate item. */
    for (const item of items) {
      point -= weight(item);
      if (point < 0) {
        return item;
      }
    }
    return items.at(-1);
  }

  /** Returns a standard normal random value (Box-Muller). */
  private gaussian(): number {
    return Math.sqrt(-2 * Math.log(1 - this.random())) * Math.cos(2 * Math.PI * this.random());
  }

  /** Returns the server or throws 404. */
  serverEntry(id: string): MockServer {
    /** Stored server. */
    const entry = this.servers.get(id);
    if (!entry) {
      throw new HttpError(404, "server not found");
    }
    return entry;
  }

  /** Returns the profile or throws 404. */
  profile(id: string): Profile {
    /** Stored profile. */
    const found = this.profiles.find((p) => p.id === id);
    if (!found) {
      throw new HttpError(404, "profile not found");
    }
    return found;
  }

  /** Returns the client or throws 404. */
  client(id: string): Client {
    /** Stored client. */
    const found = this.clients.find((c) => c.id === id);
    if (!found) {
      throw new HttpError(404, "client not found");
    }
    return found;
  }

  /** Returns the secret or throws 404. */
  private secretEntry(id: string): MockSecret {
    /** Stored secret. */
    const found = this.secrets.find((s) => s.id === id);
    if (!found) {
      throw new HttpError(404, "secret not found");
    }
    return found;
  }

  /** Records an admin activity event and publishes it. */
  private audit(type: string, subjectType: string, subjectId: string, summary: string): void {
    if (this.muted) {
      return;
    }
    /** New event. */
    const event: ActivityEvent = {
      id: this.newId(),
      at: new Date().toISOString(),
      actor: "admin",
      type,
      subjectType,
      subjectId,
      summary,
    };
    this.activity.unshift(event);
    this.publish({ activity: [event] });
  }

  // ---- Live deltas ----

  /** Adds a listener of live deltas and returns the function that removes it. */
  subscribe(listener: DeltaListener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  /** Publishes one delta with the given changes to every listener. */
  private publish(changes: Partial<LiveDelta>): void {
    this.seq += 1;
    /** Complete delta. */
    const delta: LiveDelta = {
      seq: this.seq,
      at: new Date().toISOString(),
      calls: [],
      callsTruncated: false,
      edges: [],
      toolEdges: [],
      activity: [],
      clients: [],
      servers: [],
      ...changes,
    };
    /** One delta listener. */
    for (const listener of this.listeners) {
      listener(delta);
    }
  }

  /** Returns the live state of one server. */
  private serverLive(entry: MockServer): ServerLive {
    /** Live state without statistics. */
    const live: ServerLive = {
      id: entry.server.id,
      state: entry.server.status.state,
      healthy: entry.server.status.healthy,
    };
    // Only a Ready container reports statistics, as in the gateway.
    if (live.state === "Ready" && entry.server.spec.kind !== "remote") {
      /** Resource limits of the container. */
      const runtime = entry.server.spec.runtime;
      /** Memory limit in bytes. */
      const limit = (runtime?.memoryMiB ?? 512) * 1024 * 1024;
      live.cpuPercent = (runtime?.cpus ?? 1) * 100 * (0.02 + 0.3 * this.random());
      live.memoryBytes = Math.round(limit * (0.1 + 0.4 * this.random()));
      live.memoryLimitBytes = limit;
    }
    return live;
  }

  /** Publishes new statistics of every Ready container server, as the gateway does every 10 s. */
  private publishServerStats(): void {
    /** Ready container servers. */
    const ready = [...this.servers.values()].filter(
      (e) => e.server.status.state === "Ready" && e.server.spec.kind !== "remote",
    );
    if (ready.length > 0) {
      this.publish({ servers: ready.map((e) => this.serverLive(e)) });
    }
  }

  /** Returns the full live state, as the first event of `GET /live` carries it. */
  snapshot(now: number): LiveSnapshot {
    /** Edges with calls in the last 60 minutes. */
    const edges = this.edges(now);
    return {
      seq: this.seq,
      at: new Date(now).toISOString(),
      clients: this.clientsLive(now),
      servers: [...this.servers.values()].map((entry) => this.serverLive(entry)),
      edges: edges.edges,
      toolEdges: edges.toolEdges.toSorted((a, b) => b.calls60m - a.calls60m).slice(0, 50),
    };
  }

  /** Returns the live state of every client that has made a call. */
  private clientsLive(now: number, only?: Set<string>): ClientLive[] {
    /** Live clients. */
    const result: ClientLive[] = [];
    /** One agent and its client. */
    for (const agent of this.agents) {
      if (only && !only.has(agent.clientId)) {
        continue;
      }
      /** Client of the agent; a deleted client has no live state. */
      const client = this.clients.find((c) => c.id === agent.clientId);
      if (!client?.lastSeenAt) {
        continue;
      }
      /** Time since the last call. */
      const age = now - Date.parse(client.lastSeenAt);
      /** Open sessions: agents that still run keep one session open. */
      const sessions = agent.quietForMs === 0 ? 1 : 0;
      result.push({
        id: client.id,
        agentName: agent.agentName,
        agentVersion: agent.agentVersion,
        era: agent.era,
        protocolVersion: agent.protocolVersion,
        sourceIp: agent.sourceIp,
        lastSeen: client.lastSeenAt,
        openSessions: sessions,
        presence: sessions > 0 || age < MINUTE ? "active" : age < DAY ? "idle" : "offline",
      });
    }
    return result;
  }

  /** Computes the client-server edges and tool edges from the calls of the last 60 minutes. */
  private edges(now: number): { edges: EdgeLive[]; toolEdges: ToolEdgeLive[] } {
    /** Counters and durations by edge key. */
    const edgeMap = new Map<string, EdgeCounters & { durations: number[] }>();
    /** Counters and durations by tool edge key. */
    const toolMap = new Map<string, EdgeCounters & { durations: number[]; tool: string }>();
    /** Adds one call to a counter set. */
    const add = (c: EdgeCounters & { durations: number[] }, call: CallRecord, at: number) => {
      /** True for an error outcome. */
      const failed = isErrorOutcome(call.outcome) ? 1 : 0;
      c.calls60m += 1;
      c.errors60m += failed;
      if (at >= now - 5 * MINUTE) {
        c.calls5m += 1;
        c.errors5m += failed;
      }
      if (at >= now - MINUTE) {
        c.calls60s += 1;
        c.errors60s += failed;
      }
      c.durations.push(call.durationMs);
      // Calls arrive newest first, so the first call of each kind sets the last-call fields.
      if (call.kind === "tool" && !c.lastTool) {
        c.lastTool = call.name;
      }
      if (!c.lastCallAt) {
        c.lastCallAt = call.startedAt;
      }
    };
    /** Returns empty counters. */
    const empty = (): EdgeCounters & { durations: number[] } => ({
      calls60s: 0,
      errors60s: 0,
      calls5m: 0,
      errors5m: 0,
      calls60m: 0,
      errors60m: 0,
      p95Ms: 0,
      lastTool: "",
      lastCallAt: "",
      durations: [],
    });
    /** Index of one call, from the newest. */
    for (let i = this.calls.length - 1; i >= 0; i--) {
      /** One call, newest first. */
      const call = this.calls[i];
      if (!call) {
        continue;
      }
      /** Start time of the call. */
      const at = Date.parse(call.startedAt);
      if (at < now - HOUR) {
        break;
      }
      /** Edge key. */
      const key = `${call.clientId} ${call.serverId}`;
      if (!call.serverId) {
        continue;
      }
      /** Counters of the edge. */
      const edge = edgeMap.get(key) ?? empty();
      edgeMap.set(key, edge);
      add(edge, call, at);
      if (call.kind === "tool") {
        /** Tool edge key. */
        const toolKey = `${key} ${call.name}`;
        /** Counters of the tool edge. */
        const toolEdge = toolMap.get(toolKey) ?? { ...empty(), tool: call.name };
        toolMap.set(toolKey, toolEdge);
        add(toolEdge, call, at);
      }
    }
    /** Returns the edge fields of a counter set, with the p95 in place of the durations. */
    const finish = ({ durations, ...rest }: EdgeCounters & { durations: number[] }) => ({
      ...rest,
      p95Ms: p95(durations),
    });
    return {
      edges: [...edgeMap].map(([key, c]) => {
        /** Client and server of the edge. */
        const [clientId = "", serverId = ""] = key.split(" ");
        /** One call is in flight on an edge whose last call started in the last 3 seconds. */
        const inFlight = Date.parse(c.lastCallAt) >= now - 3_000 ? 1 : 0;
        return { clientId, serverId, inFlight, ...finish(c) };
      }),
      toolEdges: [...toolMap].map(([key, { tool, ...counters }]) => {
        /** Client and server of the tool edge. */
        const [clientId = "", serverId = ""] = key.split(" ");
        return { clientId, serverId, tool, ...finish(counters) };
      }),
    };
  }

  // ---- Traffic ----

  /**
   * Returns the tools that a set of rules exposes, like `policy.BuildProfileView`: a tool rule
   * matches a tool by name or alias and a preset by its name; a server rule includes the presets.
   * A preset follows the enabled flag of its base tool and has the base schema without its fixed
   * parameters.
   */
  exposedTools(rules: Rule[] | null): ExposedTool[] {
    /** Exposed tools, ordered by server slug, then by tool order, then the presets. */
    const result: ExposedTool[] = [];
    /** Servers ordered by slug. */
    const ordered = [...this.servers.values()].toSorted((a, b) =>
      a.server.slug.localeCompare(b.server.slug),
    );
    /** One server, in slug order. */
    for (const entry of ordered) {
      if (!entry.server.enabled || !entry.server.capabilities.fetchedAt) {
        continue;
      }
      /** True when a rule exposes every tool of the server. */
      const all = (rules ?? []).some(
        (r) => r.kind === "all" || (r.kind === "server" && r.serverId === entry.server.id),
      );
      /** Tool names that tool rules expose. */
      const allowed = new Set(
        (rules ?? [])
          .filter((r) => r.kind === "tool" && r.serverId === entry.server.id)
          .map((r) => r.toolName),
      );
      /** Prefix of the exposed names of the server. */
      const prefix = entry.server.slug + this.settings.toolSeparator;
      /** One cached tool of the server. */
      for (const tool of entry.caps.tools ?? []) {
        /** True when a rule names the tool by its name or alias. */
        const named = allowed.has(tool.name) || (tool.alias !== "" && allowed.has(tool.alias));
        if ((all || named) && tool.enabled) {
          result.push({ name: prefix + (tool.alias || tool.name), entry, tool });
        }
      }
      /** One preset of the server. */
      for (const preset of this.presets.get(entry.server.id) ?? []) {
        /** Base tool of the preset. */
        const base = entry.caps.tools?.find((t) => t.name === preset.toolName);
        if (!base?.enabled || !(all || allowed.has(preset.name))) {
          continue;
        }
        /** Base input schema. */
        const schema = base.inputSchema as {
          properties?: Record<string, unknown>;
          required?: string[];
        };
        /** Names of the fixed parameters. */
        const fixed = Object.keys(preset.arguments);
        result.push({
          name: prefix + preset.name,
          entry,
          tool: {
            ...base,
            name: preset.name,
            description: preset.description || base.description,
            inputSchema: {
              ...schema,
              properties: Object.fromEntries(
                Object.entries(schema.properties ?? {}).filter(([key]) => !fixed.includes(key)),
              ),
              required: (schema.required ?? []).filter((key) => !fixed.includes(key)),
            },
          },
        });
      }
    }
    return result;
  }

  /** Creates one call of a Signalbox tool: fast, in process, and never with a payload (TDS 5.11.7). */
  private makeSignalboxCall(
    agent: MockAgent,
    clientId: string,
    names: string[],
    at: number,
  ): CallRecord {
    /** Tool of the call, without the prefix. */
    const tool = names[Math.floor(this.random() * names.length)] ?? "status";
    return {
      id: this.newId(),
      startedAt: new Date(at).toISOString(),
      durationMs: Math.round(4 + this.random() * 40),
      clientId,
      agentName: agent.agentName,
      agentVersion: agent.agentVersion,
      era: agent.era,
      serverId: SIGNALBOX_SERVER_ID,
      kind: "tool",
      name: `${SIGNALBOX_SERVER_ID}${this.settings.toolSeparator}${tool}`,
      outcome: "ok",
      error: "",
      hasPayload: false,
    };
  }

  /** Creates one call of an agent at time `at`, or undefined when its profile exposes nothing. */
  private makeCall(agent: MockAgent, at: number): CallRecord | undefined {
    /** Client of the agent. */
    const client = this.clients.find((c) => c.id === agent.clientId);
    if (!client) {
      return undefined;
    }
    /** Profile of the client. */
    const profile = this.profiles.find((p) => p.id === client.profileId);
    /** Signalbox tool names of the profile level; a few calls of such a client go to them. */
    const signalboxTools = signalboxToolNames(profile?.signalboxTools ?? "off");
    if (signalboxTools.length > 0 && this.random() < 0.08) {
      return this.makeSignalboxCall(agent, client.id, signalboxTools, at);
    }
    /** Tools of the client's profile. */
    const tools = this.exposedTools(profile?.rules ?? []);
    /** Chosen tool; earlier tools of a server are more popular. */
    const chosen = this.pick(tools, (t) => {
      /** Position of the tool in its server; a preset, which is not in the list, counts as first. */
      const index = Math.max(0, t.entry.caps.tools?.indexOf(t.tool) ?? 0);
      return t.entry.weight / (index + 1) ** 0.8;
    });
    if (!chosen) {
      return undefined;
    }
    /** Server of the call. */
    const { server, caps } = chosen.entry;
    /** Kind and exposed name of the call. */
    let kind = "tool";
    /** Exposed name of the call. */
    let name = chosen.name;
    /** Roll for the kind of the call. */
    const roll = this.random();
    if (caps.prompts?.length && roll < 0.04) {
      kind = "prompt";
      name = server.slug + this.settings.toolSeparator + (caps.prompts[0]?.name ?? "prompt");
    } else if (caps.resources?.length && roll < 0.1) {
      kind = "resource";
      name = caps.resources[Math.floor(this.random() * caps.resources.length)]?.uri ?? "";
    }
    /** Duration around the server's typical latency. */
    let durationMs = Math.max(
      3,
      Math.round(chosen.entry.latencyMs * Math.exp(this.gaussian() * 0.55)),
    );
    /** Outcome of the call. */
    let outcome = "ok";
    /** Error text of the call. */
    let error = "";
    /** True when the server was not ready at the call time. */
    const notReady = server.status.state !== "Ready" && at >= Date.parse(server.status.changedAt);
    /** Roll for the outcome. */
    const fate = this.random();
    if (notReady) {
      outcome = "not_ready";
      error = `server ${server.slug} is ${server.status.state}`;
      durationMs = Math.round(1 + this.random() * 3);
    } else if (fate < 0.02) {
      outcome = "tool_error";
      error = chosen.tool.readOnly ? "resource not found" : "permission denied by upstream";
    } else if (fate < 0.023) {
      outcome = "timeout";
      error = `call exceeded the timeout of ${server.callTimeoutMs / 1000} s`;
      durationMs = server.callTimeoutMs;
    } else if (fate < 0.027) {
      outcome = "protocol_error";
      error = "upstream closed the connection";
    } else if (fate < 0.035) {
      outcome = "cancelled";
    } else if (fate < 0.042 && agent.era === "modern") {
      outcome = "input_required";
    }
    /** ID of the new call. */
    const id = this.newId();
    /** True when payload capture is on; like the gateway, a not_ready call stores its arguments with a null result. */
    const hasPayload = this.settings.payloadCapture;
    /** True for an ok call whose result was larger than 64 KiB, so the gateway cut it. */
    const cut = hasPayload && outcome === "ok" && fate > 0.97;
    if (hasPayload) {
      this.payloads.set(id, {
        arguments: kind === "resource" ? { uri: name } : { text: "hello" },
        result: cut
          ? // The gateway stores the first 65 536 bytes of the result JSON as a JSON string.
            JSON.stringify({
              content: [
                { type: "text", text: "2026-12-01 10:00:00 INFO request served\n".repeat(1700) },
              ],
            }).slice(0, 65_536)
          : outcome === "ok"
            ? { content: [{ type: "text", text: "hello" }] }
            : outcome === "not_ready"
              ? null
              : { error: { code: -32603, message: error } },
        truncated: cut,
      });
    }
    return {
      id,
      startedAt: new Date(at).toISOString(),
      durationMs,
      clientId: client.id,
      agentName: agent.agentName,
      agentVersion: agent.agentVersion,
      era: agent.era,
      serverId: server.id,
      kind,
      name,
      outcome,
      error,
      hasPayload,
    };
  }

  /** Generates seven days of calls with a day and night rhythm. */
  private generateHistory(now: number): void {
    /** Time of the next call. */
    let at = now - 7 * DAY;
    while (at < now) {
      /** Local hour of the call time. */
      const hour = new Date(at).getHours();
      /** Mean gap between calls at this hour, in milliseconds. */
      const gap = hour >= 9 && hour < 18 ? 25_000 : hour >= 18 && hour < 23 ? 60_000 : 200_000;
      at += -Math.log(1 - this.random()) * gap;
      /** Agents that were running at this time. */
      const running = this.agents.filter((a) => at <= now - a.quietForMs);
      /** Agent that makes the call. */
      const agent = this.pick(running, (a) => a.weight);
      /** New call. */
      const call = agent && at < now ? this.makeCall(agent, at) : undefined;
      if (call) {
        this.calls.push(call);
      }
    }
    /** One client whose last-seen time comes from the history. */
    for (const client of this.clients) {
      client.lastSeenAt = this.calls.findLast((c) => c.clientId === client.id)?.startedAt;
    }
  }

  /** Simulates one second of live traffic and publishes the changes. */
  tick(now: number): void {
    this.tickCount += 1;
    if (this.tickCount % 10 === 0) {
      this.publishServerStats();
    }
    /** Agents that still run. */
    const running = this.agents.filter((a) => a.quietForMs === 0);
    /** Number of new calls in this tick: about six per minute, sometimes in a burst. */
    const count = this.random() < 0.9 ? 0 : this.random() < 0.7 ? 1 : 2;
    /** New calls. */
    const fresh: CallRecord[] = [];
    /** Number of the new call in this tick. */
    for (let i = 0; i < count; i++) {
      /** Agent that makes the call. */
      const agent = this.pick(running, (a) => a.weight);
      /** New call; it ends now. */
      const call = agent ? this.makeCall(agent, now) : undefined;
      if (call) {
        call.startedAt = new Date(now - Math.min(call.durationMs, 5_000)).toISOString();
        fresh.push(call);
      }
    }
    fresh.sort((a, b) => a.startedAt.localeCompare(b.startedAt));
    this.calls.push(...fresh);
    // Live calls may start before the newest stored call; keep the list ordered by start time.
    this.calls.sort((a, b) => a.startedAt.localeCompare(b.startedAt));
    /** Clients with new calls. */
    const touchedClients = new Set(fresh.map((c) => c.clientId));
    /** One new call. */
    for (const call of fresh) {
      /** Client of the call. */
      const client = this.clients.find((c) => c.id === call.clientId);
      if (client) {
        client.lastSeenAt = new Date(now).toISOString();
      }
    }
    /** Edges and tool edges with their counters at this tick. */
    const current = this.edges(now);
    // Like the gateway, a delta carries every edge whose counters changed, so the counters of
    // idle edges also fall back to zero.
    this.publish({
      calls: fresh,
      clients: this.clientsLive(now, touchedClients),
      edges: changedEdges(this.sentEdges, current.edges, (e) => `${e.clientId} ${e.serverId}`),
      toolEdges: changedEdges(
        this.sentToolEdges,
        current.toolEdges,
        (e) => `${e.clientId} ${e.serverId} ${e.tool}`,
      ),
    });
  }

  // ---- Calls and activity queries ----

  /** Lists calls newest first with the filters and the offset cursor of `GET /calls`. */
  listCalls(query: URLSearchParams): { items: CallRecord[]; nextCursor?: string } {
    /** Filter values. */
    const [clientId, serverId, outcome, kind, name, from, to] = [
      "clientId",
      "serverId",
      "outcome",
      "kind",
      "name",
      "from",
      "to",
    ].map((key) => query.get(key) || undefined);
    /** Matching calls, newest first. */
    const matching = this.calls
      .filter(
        (c) =>
          (!clientId || c.clientId === clientId) &&
          (!serverId || c.serverId === serverId) &&
          (!outcome || (outcome === "error" ? isErrorOutcome(c.outcome) : c.outcome === outcome)) &&
          (!kind || c.kind === kind) &&
          (!name || c.name === name) &&
          (!from || c.startedAt >= new Date(from).toISOString()) &&
          (!to || c.startedAt < new Date(to).toISOString()),
      )
      .toReversed();
    return page(matching, query);
  }

  /** Returns one call with its captured payload, or throws 404. */
  call(id: string): CallDetail {
    /** Stored call. */
    const found = this.calls.find((c) => c.id === id);
    if (!found) {
      throw new HttpError(404, "call not found");
    }
    return { ...found, payload: this.payloads.get(id) };
  }

  /** Returns the 60-bucket statistics of `GET /calls/stats`. */
  callStats(query: URLSearchParams, now: number): CallStats {
    /** Window name. */
    const window = query.get("window") ?? "1h";
    /** Window length. */
    const length = WINDOWS[window] ?? HOUR;
    /** Bucket length. */
    const width = length / STAT_BUCKETS;
    /** End of the open last bucket. */
    const end = (Math.floor(now / width) + 1) * width;
    /** Start of the first bucket. */
    const start = end - length;
    /** Buckets with their durations. */
    const buckets = Array.from({ length: STAT_BUCKETS }, (_, i) => ({
      start: new Date(start + i * width).toISOString(),
      calls: 0,
      errors: 0,
      durations: [] as number[],
    }));
    /** One call in the window. */
    for (const call of this.filtered(query, start, end)) {
      /** Bucket of the call. */
      const bucket = buckets[Math.floor((Date.parse(call.startedAt) - start) / width)];
      if (bucket) {
        bucket.calls += 1;
        bucket.errors += isErrorOutcome(call.outcome) ? 1 : 0;
        bucket.durations.push(call.durationMs);
      }
    }
    return {
      window,
      bucketSeconds: width / 1000,
      buckets: buckets.map(({ durations, ...b }) => ({ ...b, p95Ms: p95(durations) })),
    };
  }

  /** Returns the grouped totals of `GET /calls/summary`. */
  callSummary(query: URLSearchParams, now: number): CallSummaryResult {
    /** Window name. */
    const window = query.get("window") ?? "1h";
    /** Grouping. */
    const groupBy = query.get("groupBy") ?? "none";
    /** Groups by key. */
    const groups = new Map<
      string,
      { item: CallSummaryItem; durations: number[]; clients: Set<string> }
    >();
    /** One call in the window. */
    /** Custom range start; it replaces the window. */
    const customFrom = query.get("from");
    /** Range bounds in milliseconds. */
    const [rangeFrom, rangeTo] = customFrom
      ? [Date.parse(customFrom), query.get("to") ? Date.parse(query.get("to") ?? "") : now]
      : [now - (WINDOWS[window] ?? HOUR), now];
    for (const call of this.filtered(query, rangeFrom, rangeTo)) {
      /** Group key fields. */
      const key: CallSummaryItem = {
        serverId: groupBy === "server" || groupBy === "name" ? call.serverId : "",
        clientId: groupBy === "client" ? call.clientId : "",
        kind: groupBy === "name" ? call.kind : "",
        name: groupBy === "name" ? call.name : "",
        calls: 0,
        errors: 0,
        p95Ms: 0,
        clients: 0,
      };
      /** Map key of the group. */
      const id = [key.serverId, key.clientId, key.kind, key.name].join(" ");
      /** Accumulator of the group. */
      const group = groups.get(id) ?? { item: key, durations: [], clients: new Set() };
      groups.set(id, group);
      group.item.calls += 1;
      group.item.errors += isErrorOutcome(call.outcome) ? 1 : 0;
      group.durations.push(call.durationMs);
      group.clients.add(call.clientId);
    }
    if (groupBy === "none" && groups.size === 0) {
      groups.set("", {
        item: {
          serverId: "",
          clientId: "",
          kind: "",
          name: "",
          calls: 0,
          errors: 0,
          p95Ms: 0,
          clients: 0,
        },
        durations: [],
        clients: new Set(),
      });
    }
    return {
      window: customFrom ? "custom" : window,
      items: [...groups.values()]
        .map((g) => ({ ...g.item, p95Ms: p95(g.durations), clients: g.clients.size }))
        .toSorted(
          (a, b) =>
            b.calls - a.calls ||
            a.serverId.localeCompare(b.serverId) ||
            a.clientId.localeCompare(b.clientId) ||
            a.kind.localeCompare(b.kind) ||
            a.name.localeCompare(b.name),
        ),
    };
  }

  /** Returns the calls in `[from, to)` that match the server, client, kind, and name filters. */
  private filtered(query: URLSearchParams, from: number, to: number): CallRecord[] {
    /** Filter values. */
    const [serverId, clientId, kind, name] = ["serverId", "clientId", "kind", "name"].map(
      (key) => query.get(key) || undefined,
    );
    /** Window bounds as ISO strings, which sort like times. */
    const [fromIso, toIso] = [new Date(from).toISOString(), new Date(to).toISOString()];
    return this.calls.filter(
      (c) =>
        c.startedAt >= fromIso &&
        c.startedAt < toIso &&
        (!serverId || c.serverId === serverId) &&
        (!clientId || c.clientId === clientId) &&
        (!kind || c.kind === kind) &&
        (!name || c.name === name),
    );
  }

  /** Lists activity newest first with the filters and the offset cursor of `GET /activity`. */
  listActivity(query: URLSearchParams): { items: ActivityEvent[]; nextCursor?: string } {
    /** Filter values. */
    const [type, actor, subjectId, from, to] = ["type", "actor", "subjectId", "from", "to"].map(
      (key) => query.get(key) || undefined,
    );
    return page(
      this.activity.filter(
        (e) =>
          (!type || e.type.startsWith(type)) &&
          (!actor || actor.split(",").includes(e.actor)) &&
          (!subjectId || e.subjectId === subjectId) &&
          (!from || e.at >= new Date(from).toISOString()) &&
          (!to || e.at < new Date(to).toISOString()),
      ),
      query,
    );
  }

  // ---- Servers ----

  /** Lists the servers ordered by slug. */
  listServers(): Server[] {
    return [...this.servers.values()]
      .map((e) => e.server)
      .toSorted((a, b) => a.slug.localeCompare(b.slug));
  }

  /** Returns the cached definitions of a server. */
  capabilities(id: string): ServerCapabilities {
    /** Stored server. */
    const entry = this.serverEntry(id);
    return {
      ...entry.caps,
      tools: (entry.caps.tools ?? []).map((t) => ({
        ...t,
        exposedName: entry.server.slug + this.settings.toolSeparator + (t.alias || t.name),
      })),
    };
  }

  /** Creates a server and starts it when it is enabled. */
  createServer(body: CreateServerRequest): Server {
    // The Signalbox tools use the slug signalbox as their name prefix, so the gateway reserves it.
    if (body.slug === "signalbox") {
      throw new HttpError(409, "slug is reserved", [
        { location: "body.slug", message: "is reserved for the Signalbox tools" },
      ]);
    }
    if ([...this.servers.values()].some((e) => e.server.slug === body.slug)) {
      throw new HttpError(409, "slug already in use", [
        { location: "body.slug", message: "already in use", value: body.slug },
      ]);
    }
    /** Index and ID of one requested profile. */
    for (const [i, id] of (body.profileIds ?? []).entries()) {
      if (!this.profiles.some((p) => p.id === id)) {
        throw new HttpError(422, "validation failed", [
          { location: `body.profileIds[${i}]`, message: "unknown profile" },
        ]);
      }
    }
    /** Creation time. */
    const now = new Date().toISOString();
    /** Cached definitions that the first connect returns. */
    const caps = probeCapabilities(body.spec, body.slug, this.servers);
    /** New server. */
    const entry: MockServer = {
      server: {
        id: this.newId(),
        slug: body.slug,
        displayName: body.displayName,
        description: body.description ?? "",
        icon: body.icon ?? "",
        enabled: body.enabled,
        callTimeoutMs: body.callTimeoutMs ?? this.settings.defaultCallTimeoutMs,
        revision: 1,
        spec: body.spec,
        status: {
          state: "Disabled",
          healthy: false,
          reason: "",
          era: "",
          protocolVersion: "",
          changedAt: now,
          containerName: "",
        },
        capabilities: {
          serverInfo: { name: body.slug, version: "1.0.0" },
          tools: caps.tools?.length ?? 0,
          enabledTools: caps.tools?.filter((t) => t.enabled).length ?? 0,
          prompts: caps.prompts?.length ?? 0,
          resources: caps.resources?.length ?? 0,
          templates: caps.templates?.length ?? 0,
        },
        createdAt: now,
        updatedAt: now,
      },
      caps,
      latencyMs: 250,
      weight: 3,
    };
    this.syncOAuth(entry.server);
    this.servers.set(entry.server.id, entry);
    /** ID of one profile that gets the server. */
    for (const id of body.profileIds ?? []) {
      /** Profile that gets a server rule. */
      const target = this.profile(id);
      target.rules = [...(target.rules ?? []), { kind: "server", serverId: entry.server.id }];
    }
    this.audit("server.created", "server", entry.server.id, `Server ${body.slug} created`);
    if (entry.server.enabled) {
      this.start(entry);
    }
    return entry.server;
  }

  /** Replaces the settings of a server and restarts it with the new revision. */
  updateServer(id: string, body: UpdateServerRequest): Server {
    /** Stored server. */
    const entry = this.serverEntry(id);
    /** Server record with the new fields. */
    const server = entry.server;
    server.displayName = body.displayName;
    server.description = body.description ?? "";
    server.icon = body.icon ?? "";
    server.enabled = body.enabled;
    server.callTimeoutMs = body.callTimeoutMs ?? server.callTimeoutMs;
    /** Old and new remote sources; another URL or client ID signs the server out, like the gateway. */
    const [before, after] = [server.spec.remote, body.spec.remote];
    if (
      server.status.oauth?.signedIn &&
      (before?.url !== after?.url || before?.auth.clientId !== after?.auth.clientId)
    ) {
      server.status.oauth = { signedIn: false };
    }
    server.spec = body.spec;
    this.syncOAuth(server);
    server.revision += 1;
    server.updatedAt = new Date().toISOString();
    this.failures.delete(id);
    this.audit("server.updated", "server", id, `Server ${server.slug} updated`);
    if (server.enabled) {
      this.start(entry);
    } else {
      this.stop(entry);
    }
    return server;
  }

  /** Deletes a server and the profile rules that name it. */
  deleteServer(id: string): void {
    /** Stored server. */
    const entry = this.serverEntry(id);
    this.servers.delete(id);
    /** One profile whose rules may name the server. */
    for (const p of this.profiles) {
      p.rules = (p.rules ?? []).filter((r) => r.serverId !== id);
    }
    this.audit("server.deleted", "server", id, `Server ${entry.server.slug} deleted`);
  }

  /** Enables or disables a server. */
  setEnabled(id: string, enabled: boolean): Server {
    /** Stored server. */
    const entry = this.serverEntry(id);
    entry.server.enabled = enabled;
    /** Activity type. */
    const event = enabled ? "server.started" : "server.stopped";
    this.audit(event, "server", id, `Server ${event.slice("server.".length)}`);
    if (enabled) {
      this.start(entry);
    } else {
      this.stop(entry);
    }
    return entry.server;
  }

  /** Restarts an enabled server. */
  restart(id: string): Server {
    /** Stored server. */
    const entry = this.serverEntry(id);
    if (!entry.server.enabled) {
      throw new HttpError(409, "server is stopped");
    }
    this.audit("server.restarted", "server", id, `Server ${entry.server.slug} restarted`);
    this.start(entry);
    return entry.server;
  }

  /** Returns the server for a console request, or throws 404 or 409 like the gateway. */
  private consoleServer(id: string): MockServer {
    /** Stored server. */
    const entry = this.serverEntry(id);
    if (entry.server.status.state !== "Ready") {
      throw new HttpError(409, "server is not ready");
    }
    return entry;
  }

  /** Calls one tool: the result echoes the tool name and arguments as text and structured content. */
  callTool(id: string, body: ToolCallBody): ConsoleResult {
    /** Stored server. */
    const entry = this.consoleServer(id);
    if (!entry.caps.tools?.some((t) => t.name === body.name)) {
      throw new HttpError(404, "tool not found");
    }
    /** Echoed call. */
    const echo = { tool: body.name, arguments: body.arguments ?? {} };
    return {
      outcome: "ok",
      durationMs: 120,
      result: {
        content: [{ type: "text", text: JSON.stringify(echo, null, 2) }],
        structuredContent: echo,
      },
    };
  }

  /** Reads one resource: the contents name the URI. */
  readResource(id: string, body: ResourceReadBody): ConsoleResult {
    this.consoleServer(id);
    return {
      outcome: "ok",
      durationMs: 120,
      result: {
        contents: [{ uri: body.uri, mimeType: "text/plain", text: `Mock contents of ${body.uri}` }],
      },
    };
  }

  /** Gets one prompt: one user message names the prompt and its arguments. */
  previewPrompt(id: string, body: PromptPreviewBody): ConsoleResult {
    this.consoleServer(id);
    return {
      outcome: "ok",
      durationMs: 120,
      result: {
        messages: [
          {
            role: "user",
            content: {
              type: "text",
              text: `Prompt ${body.name} with ${JSON.stringify(body.arguments ?? {})}`,
            },
          },
        ],
      },
    };
  }

  /** Stores the enabled flag, alias, and description override of one tool. */
  setToolSettings(id: string, name: string, body: ToolSettingsInputBody): void {
    /** Stored server. */
    const entry = this.serverEntry(id);
    /** Tool to change. */
    const target = entry.caps.tools?.find((t) => t.name === name);
    if (!target) {
      throw new HttpError(404, "tool not found");
    }
    if (body.alias) {
      this.checkFreeName(id, body.alias, "body.alias", name, "");
    }
    target.enabled = body.enabled;
    target.alias = body.alias;
    target.descriptionOverride = body.description;
    target.descriptionMode = body.descriptionMode;
    entry.server.capabilities.enabledTools = entry.caps.tools?.filter((t) => t.enabled).length ?? 0;
    this.audit(
      "server.tool_updated",
      "server",
      id,
      `Changed settings of ${name} on ${entry.server.displayName}`,
    );
  }

  /** Throws a 409 when the name equals a tool name, alias, or preset name of the server. */
  private checkFreeName(
    id: string,
    name: string,
    location: string,
    exceptTool: string,
    exceptPreset: string,
  ): void {
    /** Tools of the server. */
    const tools = this.serverEntry(id).caps.tools ?? [];
    /** True when another tool, alias, or preset uses the name. */
    const taken =
      tools.some((t) => t.name !== exceptTool && (t.name === name || t.alias === name)) ||
      (this.presets.get(id) ?? []).some((p) => p.id !== exceptPreset && p.name === name);
    if (taken) {
      throw new HttpError(409, "name already in use by a tool, alias, or preset of the server", [
        { location, message: "already in use", value: name },
      ]);
    }
  }

  /** Checks a preset body: the base tool exists, the arguments are its parameters, the name is free. */
  private checkPreset(id: string, body: ToolPresetBody, exceptPreset: string): void {
    /** Base tool of the preset. */
    const base = this.serverEntry(id).caps.tools?.find((t) => t.name === body.toolName);
    if (!base) {
      throw new HttpError(422, "validation failed", [
        { location: "body.toolName", message: "unknown tool" },
      ]);
    }
    /** Property names of the base input schema. */
    const properties = (base.inputSchema as { properties?: Record<string, unknown> }).properties;
    /** Name of one fixed argument. */
    for (const key of Object.keys(body.arguments ?? {}).sort()) {
      if (!properties || !(key in properties)) {
        throw new HttpError(422, "validation failed", [
          { location: `body.arguments.${key}`, message: "not a parameter of the tool" },
        ]);
      }
    }
    this.checkFreeName(id, body.name, "body.name", "", exceptPreset);
  }

  /** Lists the presets of a server. */
  listPresets(id: string): ToolPreset[] {
    this.serverEntry(id);
    return (this.presets.get(id) ?? []).toSorted((a, b) => a.name.localeCompare(b.name));
  }

  /** Creates a preset. */
  createPreset(id: string, body: ToolPresetBody): ToolPreset {
    /** Stored server. */
    const entry = this.serverEntry(id);
    this.checkPreset(id, body, "");
    /** Current time as ISO text. */
    const now = new Date().toISOString();
    /** New preset. */
    const created: ToolPreset = {
      id: this.newId(),
      toolName: body.toolName,
      name: body.name,
      description: body.description,
      arguments: body.arguments ?? {},
      createdAt: now,
      updatedAt: now,
    };
    this.presets.set(id, [...(this.presets.get(id) ?? []), created]);
    this.audit(
      "server.preset_created",
      "server",
      id,
      `Preset ${body.name} of ${entry.server.slug} created`,
    );
    return created;
  }

  /** Replaces a preset. */
  updatePreset(id: string, presetId: string, body: ToolPresetBody): ToolPreset {
    /** Stored server. */
    const entry = this.serverEntry(id);
    /** Preset to change. */
    const target = this.presets.get(id)?.find((p) => p.id === presetId);
    if (!target) {
      throw new HttpError(404, "preset not found");
    }
    this.checkPreset(id, body, presetId);
    target.toolName = body.toolName;
    target.name = body.name;
    target.description = body.description;
    target.arguments = body.arguments ?? {};
    target.updatedAt = new Date().toISOString();
    this.audit(
      "server.preset_updated",
      "server",
      id,
      `Preset ${body.name} of ${entry.server.slug} updated`,
    );
    return target;
  }

  /** Deletes a preset. */
  deletePreset(id: string, presetId: string): void {
    /** Stored server. */
    const entry = this.serverEntry(id);
    /** Preset to delete. */
    const target = this.presets.get(id)?.find((p) => p.id === presetId);
    if (!target) {
      throw new HttpError(404, "preset not found");
    }
    this.presets.set(
      id,
      (this.presets.get(id) ?? []).filter((p) => p.id !== presetId),
    );
    this.audit(
      "server.preset_deleted",
      "server",
      id,
      `Preset ${target.name} of ${entry.server.slug} deleted`,
    );
  }

  /** Sets the state of a server and publishes it. */
  private setState(entry: MockServer, state: string, reason = ""): void {
    /** Status of the server. */
    const status = entry.server.status;
    status.state = state;
    status.reason = reason;
    status.healthy = state === "Ready";
    status.changedAt = new Date().toISOString();
    this.publish({ servers: [this.serverLive(entry)] });
  }

  /** Runs the start sequence of a server: container start, connect, and the final state. */
  private start(entry: MockServer): void {
    /** Server to start. */
    const { server } = entry;
    /** True for a server that runs in a container. */
    const local = server.spec.kind !== "remote";
    /** Runs a step only while no later start or stop happened. */
    const later = this.sequence(server.id);
    if (local) {
      server.status.containerName = `sb-${INSTALL_TAG}-${server.slug}-${server.revision}`;
      this.setState(entry, "Starting");
    } else {
      server.status.containerName = "";
      this.setState(entry, "Connecting");
    }
    later(local ? 1500 : 400, () => this.setState(entry, "Connecting"));
    later(local ? 2800 : 1600, () => {
      /** Stored failure of the server, or NeedsAuth for an OAuth server without a token. */
      const failure =
        this.failures.get(server.id) ??
        (server.status.oauth && !server.status.oauth.signedIn
          ? { state: "NeedsAuth", reason: "Sign in required." }
          : undefined);
      if (failure) {
        this.setState(entry, failure.state, failure.reason);
        return;
      }
      server.status.era = server.status.era || "modern";
      server.status.protocolVersion =
        server.status.protocolVersion ||
        (server.status.era === "modern" ? MODERN_VERSION : "2025-11-25");
      server.capabilities.fetchedAt = new Date().toISOString();
      this.setState(entry, "Ready");
    });
  }

  /** Sets `status.oauth` for a remote OAuth server and removes it for other servers, like the gateway. */
  private syncOAuth(server: Server): void {
    if (server.spec.remote?.auth.type !== "oauth") {
      delete server.status.oauth;
      return;
    }
    server.status.oauth ??= { signedIn: false };
  }

  /**
   * Starts an OAuth sign-in. The mock has no authorization server, so the authorization URL is the
   * callback address that an approval reaches. Its tab shows the not-found page of the app, like
   * a gateway that the browser cannot reach, and its address completes the paste fallback.
   */
  startSignIn(id: string): { authorizationUrl: string } {
    /** Stored server. */
    const entry = this.serverEntry(id);
    /** Remote source of the server. */
    const remote = entry.server.spec.remote;
    if (remote?.auth.type !== "oauth") {
      throw new HttpError(409, "The server does not use OAuth.");
    }
    /** State parameter of the sign-in. */
    const state = this.newId();
    this.signIns.set(state, id);
    return { authorizationUrl: `/oauth/callback?code=mock-code&state=${state}` };
  }

  /** Completes a sign-in from the pasted redirect URL and starts the server with its token. */
  completeSignIn(id: string, redirectUrl: string): void {
    /** Stored server. */
    const entry = this.serverEntry(id);
    /** Query of the pasted address, empty when it does not parse. */
    let query = new URLSearchParams();
    try {
      query = new URL(redirectUrl.trim()).searchParams;
    } catch {
      // An address that does not parse has no code or state.
    }
    /** State and code of the authorization response. */
    const [state, code] = [query.get("state"), query.get("code")];
    if (!state || !code) {
      throw new HttpError(422, "validation failed", [
        {
          location: "body.redirectUrl",
          message:
            "The address has no code or state. Paste the address of the page after the approval.",
        },
      ]);
    }
    if (this.signIns.get(state) !== id) {
      throw new HttpError(404, "The sign-in expired or is unknown. Start the sign-in again.");
    }
    this.signIns.delete(state);
    entry.server.status.oauth = { signedIn: true, updatedAt: new Date().toISOString() };
    this.audit("server.signed_in", "server", id, `Server ${entry.server.slug} signed in`);
    if (entry.server.enabled) {
      this.start(entry);
    }
  }

  /** Deletes the stored token of a server and restarts it, so it needs a new sign-in. */
  signOut(id: string): void {
    /** Stored server. */
    const entry = this.serverEntry(id);
    if (entry.server.status.oauth) {
      entry.server.status.oauth = { signedIn: false };
    }
    this.audit("server.signed_out", "server", id, `Server ${entry.server.slug} signed out`);
    if (entry.server.enabled) {
      this.start(entry);
    }
  }

  /** Runs the stop sequence of a server. */
  private stop(entry: MockServer): void {
    /** Runs a step only while no later start or stop happened. */
    const later = this.sequence(entry.server.id);
    this.setState(entry, "Stopping");
    later(900, () => {
      entry.server.status.containerName = "";
      this.setState(entry, "Disabled");
    });
  }

  /**
   * Starts a new state sequence of a server and returns its step scheduler. A step runs only when
   * no later sequence started and the server still exists.
   */
  private sequence(id: string): (ms: number, step: () => void) => void {
    /** Generation of this sequence. */
    const generation = (this.generations.get(id) ?? 0) + 1;
    this.generations.set(id, generation);
    return (ms, step) => {
      setTimeout(() => {
        if (this.generations.get(id) === generation && this.servers.has(id)) {
          step();
        }
      }, ms);
    };
  }

  // ---- Profiles ----

  /** Throws 422 when a rule names an unknown server. */
  private checkRules(rules: Rule[] | null): void {
    /** Index and value of one rule. */
    for (const [i, rule] of (rules ?? []).entries()) {
      if (rule.kind !== "all" && !this.servers.has(rule.serverId ?? "")) {
        throw new HttpError(422, "validation failed", [
          { location: `body.rules[${i}].serverId`, message: "unknown server" },
        ]);
      }
    }
  }

  /** Lists profiles ordered by name, like the gateway query. */
  listProfiles(): Profile[] {
    return this.profiles
      .toSorted((a, b) => a.name.localeCompare(b.name))
      .map((profile) => {
        /** Direct definitions and instructions for the current rules. */
        const preview = this.preview(profile.rules, profile.signalboxTools);
        /** The mock approximates the two wrapper schemas and the discovery hint. */
        const deferredBytes = preview.instructions.length + 1200;
        /** Base cost before client pins. */
        const deferredTokens = Math.ceil(deferredBytes / 4);
        /** Administration tools are not eligible for deferral. */
        const systemTools = signalboxToolNames(profile.signalboxTools).length;
        /** Eligible upstream tools, including presets. */
        const upstreamTools = (preview.tools?.length ?? 0) - systemTools;
        /** Direct token count shared with the mock profile preview. */
        const directTokens = preview.tokenEstimate;
        return {
          ...profile,
          exposure: {
            automatic:
              (upstreamTools >= 30 || directTokens >= 5000) && directTokens - deferredTokens >= 2000
                ? "deferred"
                : "direct",
            directTokens,
            deferredTokens,
            deferredBytes,
            toolBytes: preview.toolBytes,
            upstreamTools,
            systemTools,
          },
        };
      });
  }

  /** Creates a profile. */
  createProfile(body: ProfileBody): Profile {
    this.checkRules(body.rules);
    /** Creation time. */
    const now = new Date().toISOString();
    /** New profile. */
    const created: Profile = {
      id: this.newId(),
      name: body.name,
      description: body.description ?? "",
      builtIn: false,
      rules: body.rules ?? [],
      signalboxTools: body.signalboxTools ?? "off",
      createdAt: now,
      updatedAt: now,
    };
    this.profiles.push(created);
    this.audit("profile.created", "profile", created.id, `Profile ${body.name} created`);
    return created;
  }

  /** Replaces the name, description, and rules of a profile. */
  updateProfile(id: string, body: ProfileBody): Profile {
    /** Stored profile. */
    const target = this.profile(id);
    this.checkRules(body.rules);
    target.name = body.name;
    target.description = body.description ?? "";
    target.rules = body.rules ?? [];
    target.signalboxTools = body.signalboxTools ?? "off";
    target.updatedAt = new Date().toISOString();
    this.audit("profile.updated", "profile", id, `Profile ${body.name} updated`);
    return target;
  }

  /** Deletes a profile that no client uses. */
  deleteProfile(id: string): void {
    /** Stored profile. */
    const target = this.profile(id);
    if (this.clients.some((c) => c.profileId === id)) {
      throw new HttpError(409, "profile is used by a client");
    }
    if (target.builtIn) {
      throw new HttpError(409, "the default profile cannot be deleted");
    }
    this.profiles = this.profiles.filter((p) => p.id !== id);
    this.audit("profile.deleted", "profile", id, `Profile ${target.name} deleted`);
  }

  /**
   * Returns the exposed tool names and the token estimate of candidate rules with the Signalbox
   * tools of a level. The mock counts only the names of the Signalbox tools, not their definitions.
   */
  preview(
    rules: Rule[] | null,
    level: SignalboxLevel = "off",
  ): PreviewOutputBody & {
    /** Definition costs for the client pin selector. */
    toolBytes: Record<string, number>;
  } {
    this.checkRules(rules);
    /** Exposed tools. */
    const tools = this.exposedTools(rules);
    /** Exposed Signalbox tool names of the level. */
    const system = signalboxToolNames(level).map(
      (name) => `signalbox${this.settings.toolSeparator}${name}`,
    );
    /** Names and sizes come from the profile, never from saved client pins. */
    const toolBytes = Object.fromEntries(
      tools.map((t) => [
        t.name,
        new TextEncoder().encode(
          JSON.stringify({
            name: t.name,
            description: t.tool.description,
            inputSchema: t.tool.inputSchema,
          }),
        ).length,
      ]),
    );
    /** Direct includes each definition once. */
    const size = Object.values(toolBytes).reduce((sum, bytes) => sum + bytes, 0);
    /** Servers that own an exposed tool, in slug order, without repeats. */
    const servers = [...new Set(tools.map((t) => t.entry.server))];
    /**
     * Gateway instructions like `policy.buildInstructions`: the header and one line per server. The
     * mock has no upstream instructions, so it omits their sections.
     */
    const instructions =
      servers.length === 0
        ? ""
        : "Signalbox gateway: tools, prompts, and resources from several MCP servers. " +
          "Each tool and prompt name starts with the prefix of its server.\n\nServers:\n" +
          servers
            .map((s) => {
              /** Description on one line. */
              const description = s.description?.split(/\s+/).filter(Boolean).join(" ") ?? "";
              return `- ${s.slug}${this.settings.toolSeparator} (${s.displayName || s.slug})${description ? `: ${description}` : ""}\n`;
            })
            .join("");
    return {
      tools: [...tools.map((t) => t.name), ...system].toSorted(),
      instructions,
      toolBytes,
      tokenEstimate: Math.ceil((size + instructions.length) / 4),
    };
  }

  // ---- Clients ----

  /** Lists clients ordered by name. */
  listClients(): Client[] {
    return this.clients.toSorted((a, b) => a.name.localeCompare(b.name));
  }

  /** Throws 422 when a profile ID is unknown. */
  private checkProfile(profileId: string): void {
    if (!this.profiles.some((p) => p.id === profileId)) {
      throw new HttpError(422, "validation failed", [
        { location: "body.profileId", message: "unknown profile" },
      ]);
    }
  }

  /** Returns a new client token and its display prefix. */
  private newToken(): { token: string; tokenPrefix: string } {
    /** Base64url alphabet. */
    const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
    /** Token: "sb_" and 43 random characters, like 32 random bytes in base64url. */
    let token = "sb_";
    /** Position of one token character. */
    for (let i = 0; i < 43; i++) {
      token += alphabet[Math.floor(this.random() * alphabet.length)];
    }
    return { token, tokenPrefix: token.slice(0, 8) };
  }

  /** Creates a client and returns it with its token. */
  createClient(body: ClientBody): ClientWithToken {
    this.checkProfile(body.profileId);
    /** New token. */
    const token = this.newToken();
    /** New client. */
    const created: Client = {
      id: this.newId(),
      name: body.name,
      description: body.description ?? "",
      profileId: body.profileId,
      exposure: body.exposure ?? "auto",
      pinnedTools: body.pinnedTools ?? [],
      tokenPrefix: token.tokenPrefix,
      createdAt: new Date().toISOString(),
    };
    this.clients.push(created);
    this.audit("client.created", "client", created.id, `Client ${body.name} created`);
    return { ...created, token: token.token };
  }

  /** Replaces the name, description, and profile of a client. */
  updateClient(id: string, body: ClientBody): Client {
    /** Stored client. */
    const target = this.client(id);
    this.checkProfile(body.profileId);
    target.name = body.name;
    target.description = body.description ?? "";
    target.profileId = body.profileId;
    target.exposure = body.exposure ?? target.exposure;
    target.pinnedTools = body.pinnedTools ?? target.pinnedTools;
    this.audit("client.updated", "client", id, `Client ${body.name} updated`);
    return target;
  }

  /** Deletes a client other than the anonymous client. */
  deleteClient(id: string): void {
    /** Stored client. */
    const target = this.client(id);
    if (id === "anonymous") {
      throw new HttpError(409, "the anonymous client cannot be deleted");
    }
    this.clients = this.clients.filter((c) => c.id !== id);
    this.audit("client.deleted", "client", id, `Client ${target.name} deleted`);
  }

  /** Replaces the token of a client. */
  rotateClient(id: string): ClientWithToken {
    /** Stored client. */
    const target = this.client(id);
    if (id === "anonymous") {
      throw new HttpError(409, "the anonymous client has no token");
    }
    /** New token. */
    const token = this.newToken();
    target.tokenPrefix = token.tokenPrefix;
    this.audit("client.rotated", "client", id, `Token of client ${target.name} rotated`);
    return { ...target, token: token.token };
  }

  // ---- Secrets ----

  /** Returns the IDs of the servers whose spec names a secret. */
  private secretUsers(secretId: string): string[] {
    return [...this.servers.values()]
      .filter(({ server: { spec } }) => specSecrets(spec).includes(secretId))
      .map((e) => e.server.id);
  }

  /** Returns the API view of a secret, without its value; `usedBy` holds server slugs and `usedByRegistries` registry hosts, as the real API returns. */
  private secretView(secret: MockSecret): Secret {
    return {
      id: secret.id,
      name: secret.name,
      createdAt: secret.createdAt,
      updatedAt: secret.updatedAt,
      usedBy: this.secretUsers(secret.id).map((id) => this.servers.get(id)?.server.slug ?? id),
      usedByRegistries: this.registries
        .filter((r) => r.secretId === secret.id)
        .map((r) => r.registry)
        .toSorted(),
    };
  }

  /** Lists secrets ordered by name. */
  listSecrets(): Secret[] {
    return this.secrets
      .toSorted((a, b) => a.name.localeCompare(b.name))
      .map((s) => this.secretView(s));
  }

  /** Throws 409 when another secret has the name. */
  private checkSecretName(name: string, exceptId?: string): void {
    if (this.secrets.some((s) => s.name === name && s.id !== exceptId)) {
      throw new HttpError(409, "secret name already taken");
    }
  }

  /** Creates a secret. */
  createSecret(name: string, value: string): Secret {
    this.checkSecretName(name);
    /** Creation time. */
    const now = new Date().toISOString();
    /** New secret. */
    const created: MockSecret = { id: this.newId(), name, value, createdAt: now, updatedAt: now };
    this.secrets.push(created);
    this.audit("secret.created", "secret", created.id, `Secret ${name} created`);
    return this.secretView(created);
  }

  /** Renames a secret. */
  renameSecret(id: string, name: string): Secret {
    /** Stored secret. */
    const target = this.secretEntry(id);
    this.checkSecretName(name, id);
    target.name = name;
    target.updatedAt = new Date().toISOString();
    this.audit("secret.renamed", "secret", id, `Secret renamed to ${name}`);
    return this.secretView(target);
  }

  /** Replaces the value of a secret; servers that use it recover at their next restart. */
  updateSecretValue(id: string, value: string): Secret {
    /** Stored secret. */
    const target = this.secretEntry(id);
    target.value = value;
    target.updatedAt = new Date().toISOString();
    /** ID of one server that uses the secret. */
    for (const serverId of this.secretUsers(id)) {
      this.failures.delete(serverId);
    }
    this.audit("secret.updated", "secret", id, `Secret ${target.name} value changed`);
    return this.secretView(target);
  }

  /** Deletes a secret that no server uses. */
  deleteSecret(id: string): void {
    /** Stored secret. */
    const target = this.secretEntry(id);
    if (this.secretUsers(id).length > 0) {
      throw new HttpError(409, "secret is used by a server");
    }
    if (this.registries.some((r) => r.secretId === id)) {
      throw new HttpError(409, "secret is used by a registry credential");
    }
    this.secrets = this.secrets.filter((s) => s.id !== id);
    this.audit("secret.deleted", "secret", id, `Secret ${target.name} deleted`);
  }

  // ---- Registry credentials ----

  /** Returns the API view of a credential; the password stays in its secret. */
  private registryView(entry: MockRegistry): RegistryCredential {
    return { ...entry, secretName: this.secretEntry(entry.secretId).name };
  }

  /** Throws 409 for a second credential of one registry and 422 for an unknown secret. */
  private checkRegistry(body: RegistryCredentialBody, exceptId?: string): void {
    if (!this.secrets.some((s) => s.id === body.secretId)) {
      throw new HttpError(422, "validation failed", [
        { location: "body.secretId", message: "secret not found" },
      ]);
    }
    if (this.registries.some((r) => r.registry === body.registry && r.id !== exceptId)) {
      throw new HttpError(409, "registry credential already exists", [
        { location: "body.registry", message: "already has a credential" },
      ]);
    }
  }

  /** Returns one credential or throws 404. */
  private registryEntry(id: string): MockRegistry {
    /** Stored credential. */
    const found = this.registries.find((r) => r.id === id);
    if (!found) {
      throw new HttpError(404, "registry credential not found");
    }
    return found;
  }

  /** Lists credentials ordered by registry. */
  listRegistries(): RegistryCredential[] {
    return this.registries
      .toSorted((a, b) => a.registry.localeCompare(b.registry))
      .map((r) => this.registryView(r));
  }

  /** Creates a credential. */
  createRegistry(body: RegistryCredentialBody): RegistryCredential {
    this.checkRegistry(body);
    /** New credential. */
    const created: MockRegistry = {
      id: this.newId(),
      ...body,
      updatedAt: new Date().toISOString(),
    };
    this.registries.push(created);
    this.audit(
      "registry.created",
      "registry",
      created.id,
      `Registry credential for ${body.registry} created`,
    );
    return this.registryView(created);
  }

  /** Replaces the fields of a credential. */
  updateRegistry(id: string, body: RegistryCredentialBody): RegistryCredential {
    /** Stored credential. */
    const target = this.registryEntry(id);
    this.checkRegistry(body, id);
    Object.assign(target, body, { updatedAt: new Date().toISOString() });
    this.audit(
      "registry.updated",
      "registry",
      id,
      `Registry credential for ${body.registry} updated`,
    );
    return this.registryView(target);
  }

  /** Deletes a credential. */
  deleteRegistry(id: string): void {
    /** Stored credential. */
    const target = this.registryEntry(id);
    this.registries = this.registries.filter((r) => r.id !== id);
    this.audit(
      "registry.deleted",
      "registry",
      id,
      `Registry credential for ${target.registry} deleted`,
    );
  }

  // ---- Settings and Docker ----

  /** Applies a settings patch. */
  updateSettings(patch: SettingsPatch): MockSeed["settings"] {
    this.settings = { ...this.settings, ...patch };
    this.audit("settings.updated", "settings", "", "Settings changed");
    return this.settings;
  }

  /** Removes the orphaned Docker objects and returns their counts. */
  prune(): PruneResult {
    /** Counts of this prune. */
    const removed = this.orphans;
    this.orphans = { containers: 0, networks: 0, volumes: 0 };
    return removed;
  }

  // ---- Configuration export and import ----

  /** Returns the document of `GET /config/export`: secret names, no secret values or tokens. */
  exportConfig(): ConfigDocument {
    /** Secret names by ID. */
    const secretName = new Map(this.secrets.map((s) => [s.id, s.name]));
    /** Server slugs by ID. */
    const slugOf = new Map([...this.servers.values()].map((e) => [e.server.id, e.server.slug]));
    /** Profile names by ID. */
    const profileName = new Map(this.profiles.map((p) => [p.id, p.name]));
    return {
      version: 1,
      exportedAt: new Date().toISOString().replace(/\.\d+Z$/, "Z"),
      settings: {
        toolSeparator: this.settings.toolSeparator,
        payloadCapture: this.settings.payloadCapture,
        defaultCallTimeoutMs: this.settings.defaultCallTimeoutMs,
        metricsEnabled: this.settings.metricsEnabled,
      },
      secrets: this.secrets.map((s) => s.name).sort(),
      registries: this.registries
        .toSorted((a, b) => a.registry.localeCompare(b.registry))
        .map((r) => ({
          registry: r.registry,
          username: r.username,
          secretName: secretName.get(r.secretId) ?? "",
        })),
      servers: [...this.servers.values()]
        .toSorted((a, b) => a.server.slug.localeCompare(b.server.slug))
        .map((e) => this.configServer(e, secretName)),
      profiles: this.listProfiles().map((p) => ({
        name: p.name,
        description: p.description,
        builtIn: p.builtIn || undefined,
        signalboxTools: p.signalboxTools,
        rules: (p.rules ?? []).map((r) => ({
          kind: r.kind,
          server: r.serverId ? slugOf.get(r.serverId) : undefined,
          tool: r.toolName || undefined,
        })),
      })),
      clients: this.listClients().map((c) => ({
        name: c.name,
        description: c.description,
        builtIn: c.id === "anonymous" || undefined,
        profile: profileName.get(c.profileId) ?? "",
        exposure: c.exposure,
        pinnedTools: c.pinnedTools,
      })),
    };
  }

  /** Converts one server to its document form, with secret names instead of secret IDs. */
  private configServer(entry: MockServer, secretName: Map<string, string>): ConfigServer {
    /** Stored server. */
    const { server } = entry;
    /** Returns the name of a secret ID, or undefined without an ID. */
    const nameOf = (id?: string) => (id ? (secretName.get(id) ?? "") : undefined);
    /** Remote source of the spec. */
    const remote = server.spec.remote;
    return {
      slug: server.slug,
      displayName: server.displayName,
      description: server.description,
      icon: server.icon,
      enabled: server.enabled,
      callTimeoutMs: server.callTimeoutMs || undefined,
      spec: {
        kind: server.spec.kind,
        container: server.spec.container,
        package: server.spec.package,
        runtime: server.spec.runtime,
        env: (server.spec.env ?? []).map((v) => ({
          name: v.name,
          literal: v.literal,
          secretName: nameOf(v.secretId),
        })),
        remote: remote && {
          url: remote.url,
          transport: remote.transport,
          headers: (remote.headers ?? []).map((h) => ({
            name: h.name,
            literal: h.literal,
            secretName: nameOf(h.secretId),
          })),
          auth: {
            type: remote.auth.type,
            secretName: nameOf(remote.auth.secretId),
            clientId: remote.auth.clientId,
            clientSecretName: nameOf(remote.auth.clientSecretId),
          },
        },
      },
      tools: (entry.caps.tools ?? [])
        .filter((t) => !t.enabled || t.alias || t.descriptionMode !== "none")
        .map((t) => ({
          name: t.name,
          enabled: t.enabled,
          alias: t.alias,
          description: t.descriptionOverride,
          descriptionMode: t.descriptionMode,
        })),
      presets: this.listPresets(server.id).map((p) => ({
        toolName: p.toolName,
        name: p.name,
        description: p.description,
        arguments: p.arguments,
      })),
    };
  }

  /** Answers `POST /config/import/preview`: the import actions and errors of a document. */
  previewImport(doc: ConfigDocument): ConfigImportPreview {
    return this.planImport(doc, undefined).preview;
  }

  /** Answers `POST /config/import`: merges the document, or throws 422 with the preview errors. */
  applyImport(body: ConfigImportRequest): ConfigImportPreview {
    /** Checked plan with its write steps. */
    const plan = this.planImport(body.document, body.secretValues ?? {});
    /** Preview of the plan. */
    const { preview } = plan;
    if ((preview.errors ?? []).length > 0) {
      throw new HttpError(422, "validation failed", preview.errors ?? []);
    }
    this.muted = true;
    try {
      /** One write step. */
      for (const step of plan.steps) {
        step();
      }
    } finally {
      this.muted = false;
    }
    /** Returns the created and updated counts of one item list. */
    const count = (items: ConfigImportItem[] | null) =>
      `${(items ?? []).filter((i) => i.action === "create").length} created, ${(items ?? []).filter((i) => i.action === "update").length} updated`;
    this.audit(
      "config.imported",
      "config",
      "",
      `Configuration imported: servers ${count(preview.servers)}; profiles ${count(preview.profiles)}; clients ${count(preview.clients)}; registry credentials ${count(preview.registries)}; secrets ${count(preview.secrets)}`,
    );
    return preview;
  }

  /**
   * Matches a document against the mock data with the gateway merge rules (servers by slug,
   * registries by registry, profiles and clients by name, built-in items by their flag) and
   * returns the preview with the write steps. With `values`, each missing secret needs a value.
   * The mock checks duplicates and references, not the server spec rules.
   */
  private planImport(
    doc: ConfigDocument,
    values: Record<string, string> | undefined,
  ): { preview: ConfigImportPreview; steps: (() => void)[] } {
    /** Validation errors. */
    const errors: { location: string; message: string }[] = [];
    /** Write steps in dependency order. */
    const steps: (() => void)[] = [];
    /** Records one error under body.document. */
    const fail = (location: string, message: string) =>
      errors.push({ location: `body.document.${location}`, message });
    /** Current document form of the mock data, for the change checks. */
    const current = this.exportConfig();

    // Secrets: listed and referenced names; existing secrets keep their values.
    /** Listed and referenced secret names. */
    const needed = new Set(doc.secrets ?? []);
    /** One registry credential of the document. */
    for (const r of doc.registries ?? []) {
      needed.add(r.secretName);
    }
    /** One server of the document. */
    for (const s of doc.servers ?? []) {
      /** Secret name of one env entry, header, or auth field. */
      for (const name of [
        ...(s.spec.env ?? []).map((v) => v.secretName),
        ...(s.spec.remote?.headers ?? []).map((h) => h.secretName),
        s.spec.remote?.auth.secretName,
        s.spec.remote?.auth.clientSecretName,
      ]) {
        if (name) {
          needed.add(name);
        }
      }
    }
    /** Secret items of the preview. */
    const secrets: ConfigImportItem[] = [];
    /** Names of the secrets that the gateway does not have. */
    const missing: string[] = [];
    /** One needed name, sorted. */
    for (const name of [...needed].sort()) {
      if (this.secrets.some((s) => s.name === name)) {
        secrets.push({ name, action: "unchanged" });
        continue;
      }
      secrets.push({ name, action: "create" });
      missing.push(name);
      if (values && !values[name]) {
        errors.push({
          location: `body.secretValues.${name}`,
          message: "is required for a missing secret",
        });
      }
      steps.push(() => {
        /** Creation time. */
        const now = new Date().toISOString();
        this.secrets.push({
          id: this.newId(),
          name,
          value: values?.[name] ?? "",
          createdAt: now,
          updatedAt: now,
        });
      });
    }
    /** Returns the ID of a secret name at apply time. */
    const secretId = (name?: string) =>
      name ? this.secrets.find((s) => s.name === name)?.id : undefined;

    // Registry credentials, matched by registry.
    /** Registry items of the preview. */
    const registries: ConfigImportItem[] = [];
    /** Index and value of one document credential. */
    for (const [i, r] of (doc.registries ?? []).entries()) {
      if ((doc.registries ?? []).findIndex((o) => o.registry === r.registry) !== i) {
        fail(`registries[${i}].registry`, "appears more than once");
        continue;
      }
      /** Matched credential in document form. */
      const cur = (current.registries ?? []).find((o) => o.registry === r.registry);
      registries.push({ name: r.registry, action: importAction(cur, r) });
      steps.push(() => {
        /** Stored credential with the registry. */
        const stored = this.registries.find((o) => o.registry === r.registry);
        /** Secret ID of the password. */
        const id = secretId(r.secretName) ?? "";
        if (stored) {
          stored.username = r.username;
          stored.secretId = id;
          return;
        }
        this.registries.push({
          id: this.newId(),
          registry: r.registry,
          username: r.username,
          secretId: id,
          updatedAt: new Date().toISOString(),
        });
      });
    }

    // Servers, matched by slug, with their tool settings and presets.
    /** Server items of the preview. */
    const servers: ConfigImportItem[] = [];
    /** Slugs of the gateway and the document. */
    const slugs = new Set([...this.servers.values()].map((e) => e.server.slug));
    /** Index and value of one document server. */
    for (const [i, s] of (doc.servers ?? []).entries()) {
      if (s.slug === "signalbox") {
        fail(`servers[${i}].slug`, "is reserved for the Signalbox tools");
        continue;
      }
      if ((doc.servers ?? []).findIndex((o) => o.slug === s.slug) !== i) {
        fail(`servers[${i}].slug`, "appears more than once");
        continue;
      }
      slugs.add(s.slug);
      /** Matched server in document form. */
      const cur = (current.servers ?? []).find((o) => o.slug === s.slug);
      servers.push({ name: s.slug, action: importAction(cur, s) });
      steps.push(() => this.importServer(s, secretId));
    }

    // Profiles, matched by name; the built-in profile by its flag.
    /** Profile items of the preview. */
    const profiles: ConfigImportItem[] = [];
    /** Index and value of one document profile. */
    for (const [i, p] of (doc.profiles ?? []).entries()) {
      if ((doc.profiles ?? []).findIndex((o) => o.name === p.name) !== i) {
        fail(`profiles[${i}].name`, "appears more than once");
        continue;
      }
      /** Index and value of one rule. */
      for (const [k, r] of (p.rules ?? []).entries()) {
        if (r.server && !slugs.has(r.server)) {
          fail(`profiles[${i}].rules[${k}].server`, "unknown server");
        }
      }
      /** Matched profile in document form. */
      const cur = (current.profiles ?? []).find((o) =>
        p.builtIn ? o.builtIn : !o.builtIn && o.name === p.name,
      );
      profiles.push({ name: p.name, action: importAction(cur, p) });
      steps.push(() => this.importProfile(p));
    }

    // Clients, matched by name; the anonymous client by its flag. New clients have no token.
    /** Client items of the preview. */
    const clients: ConfigImportItem[] = [];
    /** Profile names of the gateway and the document. */
    const profileNames = new Set([
      ...this.profiles.map((p) => p.name),
      ...(doc.profiles ?? []).map((p) => p.name),
    ]);
    /** Index and value of one document client. */
    for (const [i, c] of (doc.clients ?? []).entries()) {
      if ((doc.clients ?? []).findIndex((o) => o.name === c.name) !== i) {
        fail(`clients[${i}].name`, "appears more than once");
        continue;
      }
      if (!profileNames.has(c.profile)) {
        fail(
          `clients[${i}].profile`,
          "must name exactly one profile of the document or the gateway",
        );
        continue;
      }
      /** Matched client in document form. */
      const cur = (current.clients ?? []).find((o) =>
        c.builtIn ? o.builtIn : !o.builtIn && o.name === c.name,
      );
      clients.push({
        name: c.name,
        action: importAction(cur, {
          ...c,
          exposure: c.exposure ?? cur?.exposure,
          pinnedTools: c.pinnedTools ?? cur?.pinnedTools,
        }),
      });
      steps.push(() => this.importClient(c));
    }

    steps.push(() => {
      this.settings = { ...this.settings, ...doc.settings };
    });
    return {
      preview: {
        servers,
        profiles,
        clients,
        registries,
        secrets,
        missingSecrets: missing,
        errors,
      },
      steps,
    };
  }

  /** Creates or updates one document server with its tool settings and presets. */
  private importServer(s: ConfigServer, secretId: (name?: string) => string | undefined): void {
    /** Remote source of the document spec. */
    const remote = s.spec.remote;
    /** Spec with secret IDs. */
    const spec: ServerSpec = {
      kind: s.spec.kind,
      container: s.spec.container,
      package: s.spec.package,
      runtime: s.spec.runtime,
      env: (s.spec.env ?? []).map((v) => ({
        name: v.name,
        literal: v.literal,
        secretId: secretId(v.secretName),
      })),
      remote: remote && {
        url: remote.url,
        transport: remote.transport,
        headers: (remote.headers ?? []).map((h) => ({
          name: h.name,
          literal: h.literal,
          secretId: secretId(h.secretName),
        })),
        auth: {
          type: remote.auth.type,
          secretId: secretId(remote.auth.secretName),
          clientId: remote.auth.clientId,
          clientSecretId: secretId(remote.auth.clientSecretName),
        },
      },
    };
    /** Server fields of the create and update bodies. */
    const fields = {
      displayName: s.displayName,
      description: s.description,
      icon: s.icon,
      enabled: s.enabled,
      callTimeoutMs: s.callTimeoutMs,
      spec,
    };
    /** Matched server. */
    const existing = [...this.servers.values()].find((e) => e.server.slug === s.slug);
    /** Created or updated server. */
    const server = existing
      ? this.updateServer(existing.server.id, fields)
      : this.createServer({ ...fields, slug: s.slug, profileIds: [] });
    /** Stored entry of the server. */
    const entry = this.serverEntry(server.id);
    /** One document tool setting; tools that the mock cache does not list are skipped. */
    for (const t of s.tools ?? []) {
      /** Cached tool. */
      const target = entry.caps.tools?.find((c) => c.name === t.name);
      if (target) {
        target.enabled = t.enabled;
        target.alias = t.alias;
        target.descriptionOverride = t.description;
        target.descriptionMode = t.descriptionMode;
      }
    }
    entry.server.capabilities.enabledTools = entry.caps.tools?.filter((t) => t.enabled).length ?? 0;
    /** Presets of the server. */
    const presets = this.presets.get(server.id) ?? [];
    /** One document preset, matched by name. */
    for (const p of s.presets ?? []) {
      /** Current time as ISO text. */
      const now = new Date().toISOString();
      /** Matched preset. */
      const stored = presets.find((o) => o.name === p.name);
      if (stored) {
        Object.assign(stored, { ...p, arguments: p.arguments ?? {}, updatedAt: now });
      } else {
        presets.push({
          ...p,
          arguments: p.arguments ?? {},
          id: this.newId(),
          createdAt: now,
          updatedAt: now,
        });
      }
    }
    this.presets.set(server.id, presets);
  }

  /** Creates or updates one document profile; rule servers resolve by slug. */
  private importProfile(p: ConfigProfile): void {
    /** Rules with server IDs. */
    const rules: Rule[] = (p.rules ?? []).map((r) => ({
      kind: r.kind,
      serverId: r.server
        ? [...this.servers.values()].find((e) => e.server.slug === r.server)?.server.id
        : undefined,
      toolName: r.tool,
    }));
    /** Matched profile. */
    const stored = this.profiles.find((o) =>
      p.builtIn ? o.builtIn : !o.builtIn && o.name === p.name,
    );
    /** Current time as ISO text. */
    const now = new Date().toISOString();
    /** Profile fields of the document. */
    const fields = {
      name: p.name,
      description: p.description ?? "",
      rules,
      signalboxTools: p.signalboxTools,
      updatedAt: now,
    };
    if (stored) {
      Object.assign(stored, fields);
      return;
    }
    this.profiles.push({ ...fields, id: this.newId(), builtIn: false, createdAt: now });
  }

  /** Creates a client without a token or updates one; the profile resolves by name. */
  private importClient(c: ConfigClient): void {
    /** Profile ID of the client. */
    const profileId = this.profiles.find((p) => p.name === c.profile)?.id ?? "default";
    /** Matched client. */
    const stored = this.clients.find((o) =>
      c.builtIn ? o.id === "anonymous" : o.id !== "anonymous" && o.name === c.name,
    );
    if (stored) {
      Object.assign(stored, {
        name: c.name,
        description: c.description ?? "",
        profileId,
        exposure: c.exposure ?? stored.exposure,
        pinnedTools: c.pinnedTools ?? stored.pinnedTools,
      });
      return;
    }
    this.clients.push({
      id: this.newId(),
      name: c.name,
      description: c.description ?? "",
      profileId,
      exposure: c.exposure ?? "auto",
      pinnedTools: c.pinnedTools ?? [],
      tokenPrefix: "",
      createdAt: new Date().toISOString(),
    });
  }
}

/**
 * Returns the import action of one document item: create without a match, update when the
 * canonical JSON of the matched item differs.
 */
function importAction(current: unknown, next: unknown): ConfigImportItem["action"] {
  if (current === undefined) {
    return "create";
  }
  return canonicalJson(current) === canonicalJson(next) ? "unchanged" : "update";
}

/** Returns JSON with sorted object keys, without empty strings, false flags, and empty lists. */
function canonicalJson(value: unknown): string {
  return JSON.stringify(value, (_key, v: unknown) => {
    if (v === "" || v === false || v === null || (Array.isArray(v) && v.length === 0)) {
      return undefined;
    }
    if (v && typeof v === "object" && !Array.isArray(v)) {
      return Object.fromEntries(Object.entries(v).sort(([a], [b]) => (a < b ? -1 : 1)));
    }
    return v;
  });
}

/**
 * Returns the edges whose state differs from the last published state, and records them as
 * published. An edge without calls in the last hour comes back once with zero counters.
 */
function changedEdges<T extends EdgeLive | ToolEdgeLive>(
  sent: Map<string, T>,
  current: T[],
  key: (edge: T) => string,
): T[] {
  /** Edges to publish. */
  const changed: T[] = [];
  /** Keys of the edges that still have calls. */
  const seen = new Set<string>();
  /** One edge with its current counters. */
  for (const edge of current) {
    /** Key of this edge. */
    const id = key(edge);
    seen.add(id);
    if (JSON.stringify(sent.get(id)) !== JSON.stringify(edge)) {
      sent.set(id, edge);
      changed.push(edge);
    }
  }
  /** Key and last published state of one edge. */
  for (const [id, edge] of sent) {
    if (!seen.has(id)) {
      sent.delete(id);
      changed.push({
        ...edge,
        ...("inFlight" in edge ? { inFlight: 0 } : {}),
        calls60s: 0,
        errors60s: 0,
        calls5m: 0,
        errors5m: 0,
        calls60m: 0,
        errors60m: 0,
        p95Ms: 0,
      });
    }
  }
  return changed;
}

/** Returns one page of items for the `cursor` and `limit` query parameters; the cursor is an offset. */
function page<T>(items: T[], query: URLSearchParams): { items: T[]; nextCursor?: string } {
  /** Offset of the page. */
  const offset = Number(query.get("cursor") ?? 0) || 0;
  /** Page size. */
  const limit = Number(query.get("limit") ?? 50) || 50;
  /** Items of the page. */
  const slice = items.slice(offset, offset + limit);
  return offset + limit < items.length
    ? { items: slice, nextCursor: String(offset + limit) }
    : { items: slice };
}

/** Returns the secret IDs that a server spec names. */
export function specSecrets(spec: ServerSpec): string[] {
  return [
    ...(spec.env ?? []).map((v) => v.secretId),
    ...(spec.remote?.headers ?? []).map((h) => h.secretId),
    spec.remote?.auth.secretId,
    spec.remote?.auth.clientSecretId,
  ].filter((id): id is string => Boolean(id));
}

/**
 * Returns the definitions that a new server reports. A spec that names a fixture server (by
 * image, package, URL, or slug) reports that server's definitions; any other spec reports a small
 * echo server.
 */
export function probeCapabilities(
  spec: ServerSpec,
  slug: string,
  servers: Map<string, MockServer>,
): ServerCapabilities {
  /** Text that identifies the upstream. */
  const identity = [spec.container?.image, spec.package?.name, spec.remote?.url, slug]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
  /** Fixture server that the spec names. */
  const known = [...servers.values()].find((e) => identity.includes(e.server.slug));
  if (known) {
    return structuredClone(known.caps);
  }
  /** Builds an echo tool. */
  const echo = (name: string, description: string, readOnly: boolean): ToolInfo => ({
    name,
    description,
    enabled: true,
    alias: "",
    descriptionOverride: "",
    descriptionMode: "none",
    exposedName: "",
    readOnly,
    destructive: false,
    idempotent: readOnly,
    openWorld: false,
    inputSchema: {
      type: "object",
      properties: { text: { type: "string", description: "Input text." } },
      required: ["text"],
    },
  });
  return {
    tools: [
      echo("echo", "Return the input text.", true),
      echo("reverse", "Return the input text reversed.", true),
      echo("store_note", "Store the text as a note.", false),
    ],
    prompts: [],
    resources: [],
    templates: [],
  };
}

/** Fixed registry data of the mock lookups. */
const LOOKUP_DATA = {
  /** npm packages with their descriptions. */
  npm: [
    ["@modelcontextprotocol/server-filesystem", "MCP server for filesystem access"],
    ["@modelcontextprotocol/server-memory", "MCP server for a knowledge graph memory"],
    ["@modelcontextprotocol/server-everything", "MCP server that exercises all MCP features"],
    ["@playwright/mcp", "Playwright Tools for MCP"],
    ["mcp-remote", "Remote proxy for MCP servers"],
  ],
  /** Package versions, newest first, by ecosystem and name. */
  versions: {
    "npm:@modelcontextprotocol/server-filesystem": ["2026.7.1", "2026.1.14", "2025.12.18"],
    "pypi:mcp-server-fetch": ["2026.2.3", "2025.4.7", "2025.1.17"],
    "pypi:mcp-server-time": ["2026.1.26", "2025.9.25"],
  } as Record<string, string[]>,
  /** Docker Hub repositories with their descriptions. */
  images: [
    ["mcp/fetch", "Fetches a URL from the internet and extracts its contents as markdown."],
    ["mcp/filesystem", "Node.js server implementing MCP for filesystem operations."],
    ["mcp/github", "Tools for interacting with the GitHub API."],
    ["mcp/postgres", "Read-only database access to PostgreSQL."],
    ["postgres", "The PostgreSQL object-relational database system."],
  ],
  /** Image tags, latest first, by repository. */
  tags: {
    "mcp/fetch": ["latest", "1.2.0", "1.1.0"],
    postgres: ["latest", "18", "18.1", "17", "17.7"],
    "ghcr.io/github/github-mcp-server": ["latest", "v1.4.0", "v1.3.2"],
  } as Record<string, string[]>,
};

/**
 * Returns the mock result of a `/lookup/*` operation: searches match a part of the name, and
 * versions and tags match a prefix.
 */
export function mockLookup(kind: string, query: URLSearchParams): LookupItem[] {
  /** Search text, in lower case. */
  const text = (query.get("query") ?? "").toLowerCase();
  /** Version or tag prefix. */
  const prefix = query.get("prefix") ?? "";
  /** Converts name and detail pairs to items whose name contains the search text. */
  const search = (rows: string[][]) =>
    rows
      .filter(([name = ""]) => name.includes(text))
      .map(([value = "", detail = ""]) => ({ value, detail }));
  /** Converts a list to items that start with the prefix; the first value gets `firstDetail`. */
  const list = (values: string[] | undefined, firstDetail: string) =>
    (values ?? [])
      .map((value, index) => ({ value, detail: index === 0 ? firstDetail : "" }))
      .filter((item) => item.value.startsWith(prefix));
  switch (kind) {
    case "npm-packages":
      return search(LOOKUP_DATA.npm);
    case "package-versions":
      return list(
        LOOKUP_DATA.versions[`${query.get("ecosystem")}:${query.get("name")}`],
        query.get("ecosystem") === "npm" ? "latest" : "",
      );
    case "images":
      return search(LOOKUP_DATA.images);
    default: {
      /** Repository without the Docker Hub prefixes. */
      const image = (query.get("image") ?? "").replace(/^(docker\.io\/)?(library\/)?/, "");
      return list(LOOKUP_DATA.tags[image], "");
    }
  }
}
