import type { TestServerRequest } from "@/api/gen/signalbox";
import { HttpError, type MockDb, probeCapabilities } from "./db";
import { MODERN_VERSION } from "./fixtures";

/** Sends one named event with JSON data. */
type Send = (event: string, data: unknown) => void;

/**
 * Returns an event-stream response. `start` begins the stream and returns its cleanup; it may call
 * `close` to end the stream. Abort of `signal` fails the body with an `AbortError`, as a real
 * fetch does, and runs the cleanup.
 */
function eventStream(
  signal: AbortSignal,
  start: (send: Send, close: () => void) => () => void,
): Response {
  /** Encoder of the event text. */
  const encoder = new TextEncoder();
  /** Cleanup of the stream source, set when the stream starts. */
  let cleanup = () => {};
  /** Body of the response. */
  const body = new ReadableStream<Uint8Array>({
    /** Starts the source and wires the abort signal. */
    start(controller) {
      /** True after the stream ended or failed. */
      let finished = false;
      /** Ends the stream normally. */
      const close = () => {
        if (!finished) {
          finished = true;
          cleanup();
          controller.close();
        }
      };
      /** Writes one event unless the stream ended. */
      const send: Send = (event, data) => {
        if (!finished) {
          controller.enqueue(encoder.encode(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`));
        }
      };
      signal.addEventListener("abort", () => {
        if (!finished) {
          finished = true;
          cleanup();
          controller.error(new DOMException("The operation was aborted.", "AbortError"));
        }
      });
      cleanup = start(send, close);
    },
    /** Stops the source when the reader cancels the body. */
    cancel() {
      cleanup();
    },
  });
  return new Response(body, { status: 200, headers: { "Content-Type": "text/event-stream" } });
}

/** Returns the `GET /live` stream: one snapshot, then every delta of the database. */
export function liveStream(db: MockDb, signal: AbortSignal): Response {
  return eventStream(signal, (send) => {
    send("snapshot", db.snapshot(Date.now()));
    return db.subscribe((delta) => send("delta", delta));
  });
}

/** ANSI color codes for log levels. */
const LEVEL_COLORS: Record<string, string> = { INFO: "32", WARN: "33", DEBUG: "90", ERROR: "31" };

/** Sample log messages of an MCP server container. */
const LOG_MESSAGES: [level: string, text: string][] = [
  ["INFO", "handling request method=tools/call"],
  ["DEBUG", "request completed in 42ms"],
  ["INFO", "handling request method=tools/list"],
  ["DEBUG", "cache hit for capability list"],
  ["WARN", "slow upstream response: 1.8s"],
  ["INFO", "handling request method=resources/read"],
  ["DEBUG", "gc: heap 38 MiB"],
];

/** Formats one log line with a time stamp and a colored level, as container logs show them. */
function logLine(at: Date, level: string, text: string): string {
  return `${at.toISOString()} \u001b[${LEVEL_COLORS[level] ?? "0"}m${level.padEnd(5)}\u001b[0m ${text}`;
}

/**
 * Returns the `GET /servers/{id}/logs` stream: the buffered tail, then a new line every few
 * seconds. A stopped server answers 409, like the gateway.
 */
export function logStream(db: MockDb, id: string, signal: AbortSignal): Response {
  /** Server of the logs. */
  const { server } = db.serverEntry(id);
  if (server.spec.kind === "remote") {
    throw new HttpError(404, "server has no container");
  }
  if (!server.status.containerName) {
    throw new HttpError(409, "server is stopped");
  }
  return eventStream(signal, (send) => {
    /** Time of the first buffered line. */
    const start = Date.now() - 40 * 15_000;
    send("line", {
      line: logLine(new Date(start), "INFO", `starting ${server.slug} revision ${server.revision}`),
    });
    send("line", { line: logLine(new Date(start + 800), "INFO", "MCP server listening on stdio") });
    /** Number of one buffered line after the two start lines. */
    for (let i = 2; i < 40; i++) {
      /** Message of the buffered line. */
      const [level, text] = LOG_MESSAGES[(i * 5) % LOG_MESSAGES.length] ?? ["INFO", ""];
      send("line", { line: logLine(new Date(start + i * 15_000), level, text) });
    }
    /** Index of the next live line. */
    let next = 0;
    /** Timer of the live lines. */
    const timer = setInterval(() => {
      /** Level and message of the live line. */
      const [level, text] = LOG_MESSAGES[next % LOG_MESSAGES.length] ?? ["INFO", ""];
      next += 1;
      send("line", { line: logLine(new Date(), level, text) });
    }, 2_500);
    return () => clearInterval(timer);
  });
}

/**
 * Returns the `POST /servers/test` stream: pull with layer progress for container kinds, then
 * start, connect, discover, and list, then the result. A remote URL that contains "fail" fails at
 * the connect step, so the error view can be refined too: "fail-401" is an auth failure,
 * "fail-404" an HTTP status, "fail-rpc" a JSON-RPC error, and any other "fail" a network failure.
 */
export function testStream(db: MockDb, body: TestServerRequest, signal: AbortSignal): Response {
  return eventStream(signal, (send, close) => {
    /** Pending step timers. */
    const timers: ReturnType<typeof setTimeout>[] = [];
    /** Time offset of the next scheduled event. */
    let offset = 0;
    /** Schedules one action after the previous one. */
    const then = (ms: number, action: () => void) => {
      offset += ms;
      timers.push(setTimeout(action, offset));
    };
    /** True for a container or package server. */
    const local = body.spec.kind !== "remote";
    /** Steps of the test, in order. */
    const steps = local
      ? ["pull", "start", "connect", "discover", "list"]
      : ["connect", "discover", "list"];
    /** One test step. */
    for (const step of steps) {
      then(150, () => send("step", { name: step, status: "running" }));
      if (step === "pull") {
        /** ID of one image layer. */
        for (const layer of ["a1b2c3d4e5f6", "0f9e8d7c6b5a"]) {
          /** Downloaded quarter of the layer, 1 to 4. */
          for (let part = 1; part <= 4; part++) {
            then(180, () =>
              send("pull_progress", {
                id: layer,
                status: part === 4 ? "Pull complete" : "Downloading",
                current: part * 6_000_000,
                total: 24_000_000,
              }),
            );
          }
        }
      }
      /** Remote URL, which selects the simulated failure. */
      const url = body.spec.remote?.url ?? "";
      if (step === "connect" && url.includes("fail")) {
        then(900, () => {
          send("step", { name: step, status: "failed" });
          if (url.includes("fail-401")) {
            send("error", {
              step,
              kind: "auth",
              httpStatus: 401,
              reason: `upstream: unauthorized at ${url}`,
              stderrTail: "",
            });
          } else if (url.includes("fail-404")) {
            send("error", {
              step,
              kind: "http",
              httpStatus: 404,
              reason: `upstream: connect "${url}": calling "initialize": sending "initialize": Not Found`,
              stderrTail: "",
            });
          } else if (url.includes("fail-rpc")) {
            send("error", {
              step,
              kind: "mcp",
              mcpCode: -32601,
              mcpMessage: "Method not found: server/discover",
              reason: `upstream: connect "${url}": calling "initialize": Method not found: server/discover`,
              stderrTail: "",
            });
          } else {
            send("error", {
              step,
              kind: "network",
              reason: `upstream: connect "${url}": dial tcp 203.0.113.7:443: connect: connection refused`,
              stderrTail: "",
            });
          }
          close();
        });
        return () => timers.forEach(clearTimeout);
      }
      then(local && step === "start" ? 900 : 500, () => send("step", { name: step, status: "ok" }));
    }
    then(200, () => {
      /** Definitions that the server reports. */
      const caps = probeCapabilities(body.spec, body.slug, db.servers);
      send("result", {
        era: "modern",
        protocolVersion: MODERN_VERSION,
        serverInfo: {
          name: body.slug || "mcp-server",
          version: "1.0.0",
          description: "Mock MCP server for UI work.",
          websiteUrl: "https://example.com/mcp-server",
        },
        instructions: "Call list_items before get_item. IDs are case sensitive.",
        tools: (caps.tools ?? []).map((t) => ({ name: t.name, description: t.description ?? "" })),
        prompts: caps.prompts?.length ?? 0,
        resources: caps.resources?.length ?? 0,
      });
      close();
    });
    return () => timers.forEach(clearTimeout);
  });
}
