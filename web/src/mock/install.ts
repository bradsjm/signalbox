/**
 * Mock mode of the web app (`bun run dev:mock`). It replaces `window.fetch` for `/api/v1` with an
 * in-memory gateway, so every screen works without a gateway, a database, or Docker. Changes last
 * until the page reloads. `main.tsx` loads this module only in the `mock` Vite mode, so production
 * builds do not contain it.
 */
import type {
  ConfigImportPreviewRequest,
  ConfigImportRequest,
  ToolPresetBody,
  ToolSettingsInputBody,
} from "@/api/gen/signalbox";
import { HttpError, MockDb, mockLookup, type SignalboxLevel } from "./db";
import { typicalInstall } from "./fixtures";
import { parseSnippet } from "./snippet";
import { liveStream, logStream, testStream } from "./streams";

/** Request data that a route handler reads. */
type RouteContext = {
  /** Path parameters in pattern order. */
  params: string[];
  /** Query parameters. */
  query: URLSearchParams;
  /** Parsed JSON body, or undefined without a body. */
  body: unknown;
  /** Abort signal of the request. */
  signal: AbortSignal;
};

/** Handler result: a JSON value, a finished response, or undefined for 204. */
type RouteResult = unknown;

/** One API route: method, path pattern relative to `/api/v1`, and handler. */
type Route = [method: string, pattern: RegExp, handler: (ctx: RouteContext) => RouteResult];

/** Path parameter pattern: one segment. */
const SEGMENT = "([^/]+)";

/** Builds an anchored path pattern from a template with `{name}` placeholders. */
function path(template: string): RegExp {
  return new RegExp(`^${template.replace(/\{[^}]+\}/g, SEGMENT)}$`);
}

/** Returns a JSON response. */
function json(status: number, value: unknown): Response {
  return new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

/** Marks a handler result that must be sent with status 201. */
class Created {
  /** Created resource. */
  constructor(readonly value: unknown) {}
}

/** Builds the route table over one mock database. */
function routes(db: MockDb): Route[] {
  return [
    // Auth: the mock starts signed in; any password signs in again after a logout.
    [
      "POST",
      path("/auth/login"),
      () => {
        db.signedIn = true;
      },
    ],
    [
      "POST",
      path("/auth/logout"),
      () => {
        db.signedIn = false;
      },
    ],
    ["GET", path("/auth/me"), () => ({ id: "01JQ8M3S0GADMIN00000000000" })],
    ["POST", path("/auth/password"), () => undefined],
    ["GET", path("/auth/setup"), () => ({ required: false })],
    [
      "POST",
      path("/auth/setup"),
      () => {
        throw new HttpError(409, "setup already completed");
      },
    ],

    // Calls and activity.
    ["GET", path("/activity"), ({ query }) => db.listActivity(query)],
    ["GET", path("/calls"), ({ query }) => db.listCalls(query)],
    ["GET", path("/calls/stats"), ({ query }) => db.callStats(query, Date.now())],
    ["GET", path("/calls/summary"), ({ query }) => db.callSummary(query, Date.now())],
    ["GET", path("/calls/{id}"), ({ params: [id = ""] }) => db.call(id)],
    ["GET", path("/live"), ({ signal }) => liveStream(db, signal)],

    // Clients.
    ["GET", path("/clients"), () => db.listClients()],
    ["POST", path("/clients"), ({ body }) => new Created(db.createClient(body as never))],
    ["GET", path("/clients/{id}"), ({ params: [id = ""] }) => db.client(id)],
    [
      "PUT",
      path("/clients/{id}"),
      ({ params: [id = ""], body }) => db.updateClient(id, body as never),
    ],
    ["DELETE", path("/clients/{id}"), ({ params: [id = ""] }) => db.deleteClient(id)],
    ["POST", path("/clients/{id}/rotate"), ({ params: [id = ""] }) => db.rotateClient(id)],

    // Docker and system.
    ["GET", path("/docker"), () => db.docker],
    ["POST", path("/docker/prune-orphans"), () => db.prune()],
    ["GET", path("/system"), () => ({ version: "0.9.0-mock", startedAt: db.startedAt })],
    ["GET", path("/settings"), () => db.settings],
    ["PATCH", path("/settings"), ({ body }) => db.updateSettings(body as never)],

    // Profiles.
    ["GET", path("/profiles"), () => db.listProfiles()],
    ["POST", path("/profiles"), ({ body }) => new Created(db.createProfile(body as never))],
    ["GET", path("/profiles/{id}"), ({ params: [id = ""] }) => db.profile(id)],
    [
      "PUT",
      path("/profiles/{id}"),
      ({ params: [id = ""], body }) => db.updateProfile(id, body as never),
    ],
    ["DELETE", path("/profiles/{id}"), ({ params: [id = ""] }) => db.deleteProfile(id)],
    [
      "POST",
      path("/profiles/{id}/preview"),
      ({ params: [id = ""], body }) => {
        /** Candidate rules and Signalbox tools level; an empty level keeps the stored one. */
        const candidate = body as { rules: never; signalboxTools?: SignalboxLevel };
        return db.preview(
          candidate.rules,
          candidate.signalboxTools || db.profile(id).signalboxTools,
        );
      },
    ],

    // Secrets.
    ["GET", path("/secrets"), () => db.listSecrets()],
    [
      "POST",
      path("/secrets"),
      ({ body }) => {
        /** Name and value of the new secret. */
        const { name, value } = body as { name: string; value: string };
        return new Created(db.createSecret(name, value));
      },
    ],
    [
      "PATCH",
      path("/secrets/{id}"),
      ({ params: [id = ""], body }) => db.renameSecret(id, (body as { name: string }).name),
    ],
    [
      "PUT",
      path("/secrets/{id}/value"),
      ({ params: [id = ""], body }) => db.updateSecretValue(id, (body as { value: string }).value),
    ],
    ["DELETE", path("/secrets/{id}"), ({ params: [id = ""] }) => db.deleteSecret(id)],

    // Registry credentials.
    ["GET", path("/registries"), () => db.listRegistries()],
    ["POST", path("/registries"), ({ body }) => new Created(db.createRegistry(body as never))],
    [
      "PUT",
      path("/registries/{id}"),
      ({ params: [id = ""], body }) => db.updateRegistry(id, body as never),
    ],
    ["DELETE", path("/registries/{id}"), ({ params: [id = ""] }) => db.deleteRegistry(id)],

    // Registry lookups of the wizard suggestions.
    ["GET", path("/lookup/{kind}"), ({ params: [kind = ""], query }) => mockLookup(kind, query)],

    // Configuration export and import.
    ["GET", path("/config/export"), () => db.exportConfig()],
    [
      "POST",
      path("/config/import/preview"),
      ({ body }) => db.previewImport((body as ConfigImportPreviewRequest).document),
    ],
    ["POST", path("/config/import"), ({ body }) => db.applyImport(body as ConfigImportRequest)],

    // Servers.
    ["GET", path("/servers"), () => db.listServers()],
    ["POST", path("/servers"), ({ body }) => new Created(db.createServer(body as never))],
    [
      "POST",
      path("/servers/parse-snippet"),
      ({ body }) => parseSnippet((body as { text: string }).text),
    ],
    ["POST", path("/servers/test"), ({ body, signal }) => testStream(db, body as never, signal)],
    ["GET", path("/servers/{id}"), ({ params: [id = ""] }) => db.serverEntry(id).server],
    [
      "PUT",
      path("/servers/{id}"),
      ({ params: [id = ""], body }) => db.updateServer(id, body as never),
    ],
    ["DELETE", path("/servers/{id}"), ({ params: [id = ""] }) => db.deleteServer(id)],
    ["GET", path("/servers/{id}/capabilities"), ({ params: [id = ""] }) => db.capabilities(id)],
    [
      "POST",
      path("/servers/{id}/tools/call"),
      ({ params: [id = ""], body }) => db.callTool(id, body as never),
    ],
    [
      "POST",
      path("/servers/{id}/resources/read"),
      ({ params: [id = ""], body }) => db.readResource(id, body as never),
    ],
    [
      "POST",
      path("/servers/{id}/prompts/get"),
      ({ params: [id = ""], body }) => db.previewPrompt(id, body as never),
    ],
    [
      "GET",
      path("/servers/{id}/logs"),
      ({ params: [id = ""], signal }) => logStream(db, id, signal),
    ],
    ["POST", path("/servers/{id}/restart"), ({ params: [id = ""] }) => db.restart(id)],
    ["POST", path("/servers/{id}/oauth/start"), ({ params: [id = ""] }) => db.startSignIn(id)],
    [
      "POST",
      path("/servers/{id}/oauth/complete"),
      ({ params: [id = ""], body }) =>
        db.completeSignIn(id, (body as { redirectUrl: string }).redirectUrl),
    ],
    ["DELETE", path("/servers/{id}/oauth"), ({ params: [id = ""] }) => db.signOut(id)],
    ["POST", path("/servers/{id}/start"), ({ params: [id = ""] }) => db.setEnabled(id, true)],
    ["POST", path("/servers/{id}/stop"), ({ params: [id = ""] }) => db.setEnabled(id, false)],
    [
      "PUT",
      path("/servers/{id}/tools/{name}/settings"),
      ({ params: [id = "", name = ""], body }) =>
        db.setToolSettings(id, name, body as ToolSettingsInputBody),
    ],
    ["GET", path("/servers/{id}/presets"), ({ params: [id = ""] }) => db.listPresets(id)],
    [
      "POST",
      path("/servers/{id}/presets"),
      ({ params: [id = ""], body }) => new Created(db.createPreset(id, body as ToolPresetBody)),
    ],
    [
      "PUT",
      path("/servers/{id}/presets/{presetId}"),
      ({ params: [id = "", presetId = ""], body }) =>
        db.updatePreset(id, presetId, body as ToolPresetBody),
    ],
    [
      "DELETE",
      path("/servers/{id}/presets/{presetId}"),
      ({ params: [id = "", presetId = ""] }) => db.deletePreset(id, presetId),
    ],
  ];
}

/** Paths that answer without an admin session. */
const PUBLIC_PATHS = new Set(["/auth/login", "/auth/setup"]);

/** Waits for a short random time, like a request to a local gateway, or rejects on abort. */
function latency(signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException("The operation was aborted.", "AbortError"));
      return;
    }
    /** Timer of the delay. */
    const timer = setTimeout(resolve, 80 + Math.random() * 220);
    signal.addEventListener("abort", () => {
      clearTimeout(timer);
      reject(new DOMException("The operation was aborted.", "AbortError"));
    });
  });
}

/** Answers one `/api/v1` request from the mock database. */
async function handle(
  db: MockDb,
  table: Route[],
  request: Request,
  apiPath: string,
): Promise<Response> {
  await latency(request.signal);
  /** Route whose method and pattern match. */
  const match = table
    .map(([method, pattern, handler]) => ({ method, groups: pattern.exec(apiPath), handler }))
    .find((r) => r.method === request.method && r.groups);
  if (!match?.groups) {
    return json(404, {
      title: "Not Found",
      status: 404,
      detail: `no mock route for ${request.method} ${apiPath}`,
    });
  }
  if (!db.signedIn && !PUBLIC_PATHS.has(apiPath)) {
    return json(401, { title: "Unauthorized", status: 401, detail: "not signed in" });
  }
  /** Request body text. */
  const text = await request.text();
  try {
    /** Handler result. */
    const result = match.handler({
      params: match.groups.slice(1).map(decodeURIComponent),
      query: new URL(request.url).searchParams,
      body: text ? JSON.parse(text) : undefined,
      signal: request.signal,
    });
    if (result instanceof Response) {
      return result;
    }
    if (result instanceof Created) {
      return json(201, result.value);
    }
    return result === undefined ? new Response(null, { status: 204 }) : json(200, result);
  } catch (error) {
    if (error instanceof HttpError) {
      return json(error.status, {
        title: error.message,
        status: error.status,
        detail: error.message,
        errors: error.errors.length > 0 ? error.errors : undefined,
      });
    }
    throw error;
  }
}

/** Replaces `window.fetch` so that `/api/v1` requests reach the mock gateway. */
export function installMockApi(): void {
  /** Start time of the mock data. */
  const now = Date.now();
  /** Mock gateway state. */
  const db = new MockDb(typicalInstall(now), now);
  /** Route table. */
  const table = routes(db);
  /** Browser fetch for every other request. */
  const realFetch = window.fetch.bind(window);
  window.fetch = (input, init) => {
    /** Request with the init applied. */
    const request = new Request(input, init);
    /** Parsed request URL. */
    const url = new URL(request.url);
    if (url.origin !== window.location.origin || !url.pathname.startsWith("/api/v1/")) {
      return realFetch(input, init);
    }
    return handle(db, table, request, url.pathname.slice("/api/v1".length));
  };
  setInterval(() => db.tick(Date.now()), 1_000);
  console.info(
    "Signalbox mock mode: the API is simulated in the browser. Reload to reset the data.",
  );
}
