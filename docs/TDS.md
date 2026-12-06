# Switchyard: MCP Aggregation Gateway

Technical Design Specification (TDS)

| Field | Value |
| --- | --- |
| Status | Draft for review |
| Date | 2026-12-05 |
| Working name | Switchyard (placeholder, rename freely) |
| Target MCP revision | `2026-07-28` (modern era), plus `2025-11-25` and `2025-06-18` (legacy era) |
| Primary inputs | mcpx at commit `193e070` of `TheLunarCompany/lunar` (`mcpx/`), Dockhand public screenshots, MCP specification `2026-07-28`, MCP TypeScript SDK `2.4.0` |

Conventions:

- "Modern" means MCP `2026-07-28`. "Legacy" means MCP `2025-11-25` and earlier, which use the `initialize` handshake. These terms come from the MCP versioning page.
- "Upstream" means an MCP server that the gateway connects to. "Downstream" means an MCP client (Claude Code, Cursor, VS Code, an agent) that connects to the gateway.
- mcpx paths are relative to `mcpx/` in the Lunar repository. Line numbers refer to commit `193e070`.
- M1, M2, and M3 name the delivery milestones in section 12.

---

## 1. Summary

Switchyard is a self-hosted MCP gateway. It runs as one Docker container and exposes one MCP endpoint, `/mcp`. It connects to many upstream MCP servers and aggregates their tools, prompts, and resources. It starts local MCP servers as Docker containers. It does this through a restricted Docker socket proxy (Docker-outside-of-Docker) or through a Docker-in-Docker sidecar.

A web UI configures the whole system with forms, wizards, and editors. The UI never asks the user to edit JSON. A live dashboard and a topology graph show which clients use which servers and tools.

Main differences from mcpx:

| Area | mcpx | Switchyard |
| --- | --- | --- |
| MCP revision | SDK 1.x, legacy era only | SDK 2.x, modern and legacy era on both sides |
| Local servers | `npx`, `uvx`, `node`, `docker` processes in the gateway image | All local servers run as hardened containers |
| Docker | `dockerd` inside the privileged gateway container | External daemon: socket proxy or `docker:dind` sidecar |
| Configuration | `app.yaml`, `mcp.json`, JSON in Monaco editors | SQLite, typed forms, wizards, export and import |
| Access control | consumer tags, allow/block lists, tool groups | Client tokens and profiles |
| Live data | socket.io system state | Server-Sent Events (SSE) with snapshots and deltas |
| Removed | catalog, registry browser, hub, skills, LLM tool unlocking, saved setups | n/a |

---

## 2. Goals, non-goals, and acceptance criteria

### 2.1 Goals

- **G1** Aggregate tools, prompts, and resources from many upstream servers behind one endpoint.
- **G2** Serve modern and legacy downstream clients. Connect to modern and legacy upstream servers.
- **G3** Run local MCP servers as containers: stdio images, HTTP images, npm packages, and PyPI packages.
- **G4** Support Docker-outside-of-Docker (socket proxy) and Docker-in-Docker (sidecar daemon).
- **G5** Configure all objects through forms, wizards, and editors.
- **G6** Show live usage: client to server to tool.
- **G7** Control tool visibility for each client.
- **G8** Ship one image plus Compose files for each Docker mode.

### 2.2 Non-goals

- MCP server catalog, marketplace, or registry browser.
- High availability or more than one gateway instance.
- Multi-tenant administration or role-based access control.
- LLM-driven tool selection (mcpx "dynamic capabilities").
- Kubernetes as a container runtime.
- Interactive shell access into server containers.
- Proxy of deprecated MCP features: sampling, roots, and logging.

### 2.3 Acceptance criteria

| ID | Criterion |
| --- | --- |
| A1 | A modern client and a legacy client can each list and call tools from three upstreams (container stdio, container HTTP, remote HTTP) through `/mcp`. |
| A2 | Exposed tool names have a server prefix, contain no duplicates, and come in a deterministic order. |
| A3 | A user can add each server kind with the wizard without typing JSON. The test step shows the discovered tools before the user saves. |
| A4 | The API never returns secret values. The database stores secret values encrypted. |
| A5 | On a local deployment, the dashboard shows a completed call on its client-to-server edge within 1 s (p95). |
| A6 | Each client sees only the tools in its profile. A call to another tool fails and the activity log records it as `denied`. |
| A7 | After a gateway restart, the gateway removes orphaned containers and returns enabled servers to `Ready` without manual action. |
| A8 | The supplied Compose files work in `socket-proxy` mode and in `dind` mode. |
| A9 | An elicitation request from a modern upstream (MRTR) reaches a modern client and a legacy client with a session, and the call completes after the user answers. |

---

## 3. Source analysis

### 3.1 mcpx functional inventory

mcpx is a Node.js monorepo: `mcpx-server` (Express, MCP SDK `1.32.2`), `ui` (React 18), and shared packages.

| Feature | mcpx evidence | Decision |
| --- | --- | --- |
| Aggregated Streamable HTTP endpoint `/mcp` | `packages/mcpx-server/src/server/downstream-transports.ts:38` | Keep. Rebuild for both eras. |
| Tool name prefix `server__tool` | `packages/mcpx-server/src/services/oauth-tools.ts:11` (`SERVICE_DELIMITER = "__"`) | Keep `__` as default separator. |
| Upstream kinds: stdio (`npx`, `uvx`, `docker`, `node`), SSE, Streamable HTTP | `packages/shared-model/src/api/request-schemas.ts:82`, `packages/mcpx-server/src/model/target-servers.ts` | Change. Run every stdio server in a container. Keep legacy SSE for remote servers only. |
| Docker-in-Docker: image built `FROM docker:28.3.2-dind-alpine3.22`, entrypoint starts `dockerd` when the container is privileged | `Dockerfile:97`, `rootfs/usr/local/bin/entrypoint.sh:10` | Replace. Use an external daemon (section 4.2). |
| Stdio and Docker policy flags | `packages/mcpx-server/src/env.ts:112`, `env.ts:147` | Replace with a detected Docker mode. |
| Server states: `connecting`, `connected`, `pending-auth`, `pending-input`, `connection-failed` | `packages/shared-model/src/api/system-state.ts:26` | Keep the concept. Extend the state machine (section 5.3.3). |
| Env values: literal, `fromEnv`, `fromSecret` | `request-schemas.ts` (`envValueSchema`) | Keep literal and secret reference. |
| Permissions: `default`, `consumers`, `clientNames` with allow/block lists, tool groups | `packages/shared-model/src/config/next-version.ts`, `config/config.ts` | Replace with client tokens and profiles. |
| Identity: `x-lunar-consumer-tag` header and `clientInfo.name` normalization | `packages/mcpx-server/src/server/metadata.ts:54`, `packages/shared-model/src/config/clients.ts` | Replace with per-client tokens. Show `clientInfo` as an agent label. |
| Tool extensions: child tools with fixed parameters, description append or rewrite | `packages/mcpx-server/src/model/config/tool-extensions.ts` | Keep as tool overrides and presets (M2). |
| Server activate and deactivate | `packages/mcpx-server/src/server/control-plane.ts:379` | Keep as enable and disable. |
| Audit log | `packages/mcpx-server/src/services/audit-log/`, `model/audit-log-type.ts` | Keep as the Activity log. |
| Prometheus metrics | `packages/mcpx-server/src/server/prometheus.ts` | Keep in M2. |
| Upstream OAuth (DCR, CIMD, device flow, static client) | `packages/mcpx-server/src/oauth-providers/` | Keep in M2 with SDK auth. Prefer CIMD. |
| Live UI over socket.io | `packages/mcpx-server/src/server/ws-ui.ts`, `packages/ui/src/store/socket.ts` | Replace with SSE. |
| Catalog, MCP registry page, strict mode | `server/catalog.ts`, `ui/src/pages/Catalog.tsx`, `ui/src/pages/McpRegistry.tsx`, `server/admin.ts` | Remove. |
| Hub connection, saved setups, usage stats to hub | `services/hub.ts`, `services/saved-setups-client.ts`, `services/usage-stats-sender.ts` | Remove. Export and import replace saved setups. |
| Skills | `server/skills.ts`, `services/skills/` | Remove. |
| Dynamic capabilities (an LLM unlocks tools for a session) | `internal-tools/dynamic-capabilities.ts` | Remove. Per-connection tool lists conflict with MCP `2026-07-28` (section 3.4). |
| Config files `config/app.yaml` and `config/mcp.json` | `packages/mcpx-server/src/env.ts:108-109` | Replace with SQLite plus export and import. |

### 3.2 mcpx UI observations

- Stack: React 18, Radix and shadcn components, React Flow, zustand, socket.io, Monaco (`packages/ui/package.json`).
- The "Add server" dialog has three tabs: all, custom, and migrate (`packages/ui/src/components/dashboard/AddServerModal.tsx:138`). The custom and migrate tabs ask the user for JSON in a Monaco editor (`McpJsonForm.tsx`). The edit dialog also uses JSON (`EditServerModal.tsx`). Custom tool parameters use JSON editors (`components/tools/JsonEditor.tsx`, `DynamicJsonForm.tsx`).
- The dashboard shows a connectivity graph: agents, then the MCPX node, then servers. A dashed animated edge marks active use. The analytics cards show "Coming soon" placeholders (`control-plane.png`).
- The sidebar changes with feature flags (`packages/ui/src/components/layout/sidebar/McpxSidebar.data.ts`).
- The UI runs as a separate static server on port 5173. The Dockerfile has four `FROM` stages.

Design consequences: keep the connectivity graph and make it the center of the product. Fill it with real metrics. Serve UI, API, and MCP on one port. Remove feature-flag navigation.

### 3.3 Dockhand design language

Dockhand uses the Business Source License 1.1. Its README asks AI tools not to process its source. This design uses only Dockhand's public screenshots and its published stack list (SvelteKit, shadcn-svelte, Tailwind, Bun, Drizzle, direct Docker API calls). The design reuses no Dockhand code or assets.

Patterns to adopt:

1. Dark-first, dense layout. Charcoal surfaces, 1 px borders, blue accent for primary actions, and green, amber, red, and violet as semantic colors.
2. Fixed left sidebar with icon and label for each item, a collapse button, and the version in the footer.
3. Top status bar with environment facts (host, engine version, connection type, resources, uptime, clock), a "Live" indicator, `⌘K` search, and a theme toggle.
4. Page header: icon, title, count badge, live dot, filter chips, and an icon toolbar on the right.
5. Status cards in a grid: counts by state, a health banner, progress bars, small charts, top-N lists, and recent events.
6. Dense sortable data grid with state pills, chips, and icon actions on each row.
7. Dialog forms with tabs, select options with icons, inline help, and a footer with "Test connection" on the left and Cancel and the primary action on the right.
8. Split editor: content on the left, key-value environment editor on the right with a status icon and secret toggle on each row, and an "Unsaved changes" footer with Save and "Save & redeploy".
9. Graph view with typed node colors, a legend, and zoom controls.
10. Activity log: streaming table with monospace timestamps, colored action icons, filters, a paging count, a "Stream" toggle, and a details button on each row.

### 3.4 MCP `2026-07-28` changes that shape this design

| # | Change | Design effect |
| --- | --- | --- |
| 1 | The revision removes protocol sessions, `Mcp-Session-Id`, and the `initialize` handshake. Each request carries `io.modelcontextprotocol/protocolVersion`, `clientCapabilities`, and `clientInfo` in `_meta`. | The gateway identifies clients by credential, not by session. `clientInfo` becomes a display label. |
| 2 | `tools/list` "MUST NOT vary per-connection" but "MAY vary by the authorization presented on the request". | Per-client visibility keys on the client token. Session-based tool unlocking is not allowed. |
| 3 | Multi Round-Trip Requests (MRTR) replace server-initiated requests (`elicitation/create`, `sampling/createMessage`, `roots/list`). A server returns `InputRequiredResult` with `inputRequests` and an optional `requestState`. The client retries with `inputResponses`. | The gateway passes `inputRequests` through and wraps `requestState` (section 5.2.5). |
| 4 | `subscriptions/listen` replaces the HTTP GET stream and `resources/subscribe`. | The gateway serves listen streams and opens one to each modern upstream. |
| 5 | Servers MUST implement `server/discover`. | The gateway uses it for upstream health checks and era detection. |
| 6 | Each result carries `resultType`. List results carry `ttlMs` and `cacheScope`. | The gateway sets `cacheScope: "private"`, because lists vary by credential. |
| 7 | Streamable HTTP POSTs carry `Mcp-Method` and `Mcp-Name` headers. Intermediaries validate headers against the body. | The SDK handler validates them. The gateway sets them on upstream requests through the SDK client. |
| 8 | The revision removes SSE resumability (`Last-Event-ID`). | The gateway stores no event history for MCP streams. |
| 9 | The revision deprecates sampling, roots, logging, HTTP+SSE, and Dynamic Client Registration (in favor of Client ID Metadata Documents). | The gateway does not proxy sampling, roots, or logging. It supports legacy SSE upstreams only as a remote option. |
| 10 | Tasks move to the extension `io.modelcontextprotocol/tasks`. | Task support moves to M3. |
| 11 | The tools page says that proxies "SHOULD implement a disambiguation strategy such as prefixing tool names with a server identifier" and must not rely on `serverInfo.name`. | The gateway prefixes tool names with a unique slug that the user chooses. |
| 12 | The compatibility matrix shows that a modern-only client fails against a legacy-only server. | The gateway is dual-era on both sides. It bridges legacy servers to modern clients. |

TypeScript SDK facts (verified in the published `2.4.0` packages):

- `@modelcontextprotocol/server` and `@modelcontextprotocol/client` `2.4.0` implement `2026-07-28`. The v1 package `@modelcontextprotocol/sdk` `1.32.2` is a maintenance line for revisions up to `2025-11-25`.
- `createMcpHandler(factory, { legacy })` accepts `legacy: 'stateless' | 'reject'`. The SDK documentation shows `isLegacyRequest(request)` as the way to route legacy traffic to a sessionful `WebStandardStreamableHTTPServerTransport` in front of a strict modern handler.
- The `Client` class accepts `versionNegotiation: { mode: 'auto' }`. It probes with `server/discover` and falls back to `initialize`.
- The client package exports a `Transport` interface (`start`, `send`, `close`, `onmessage`, `onclose`, `onerror`). The gateway uses it to build a Docker attach transport.
- The client package still exports `SSEClientTransport` for legacy HTTP+SSE servers.

---

## 4. System context

### 4.1 Context diagram

```mermaid
flowchart LR
  subgraph Clients["Downstream MCP clients"]
    CC[Claude Code]
    CU[Cursor]
    VS[VS Code]
    AG[Custom agents]
  end
  Admin[Admin browser]

  subgraph SY["Switchyard container"]
    GW[Gateway process<br/>MCP endpoint, API, UI]
    DB[(SQLite /data)]
  end

  subgraph Docker["Docker daemon: host via socket proxy, or dind sidecar"]
    N1[MCP container: stdio]
    N2[MCP container: HTTP]
    N3[MCP container: npx or uvx runner]
  end

  R1[Remote MCP servers]

  CC & CU & VS & AG -- "HTTPS /mcp, Bearer token" --> GW
  Admin -- "HTTPS UI and /api/v1" --> GW
  GW --- DB
  GW -- "Docker Engine API" --> Docker
  GW -- "attach stream (stdio)" --> N1
  GW -- "Streamable HTTP" --> N2
  GW -- "attach stream (stdio)" --> N3
  GW -- "Streamable HTTP or legacy SSE" --> R1
```

### 4.2 Docker modes

| Mode | `DOCKER_HOST` | Where MCP containers run | Privileged component | Notes |
| --- | --- | --- | --- | --- |
| `socket-proxy` (default) | `tcp://docker-proxy:2375` | Host daemon, as siblings | None. The proxy mounts the host socket. | The proxy limits API endpoints. It does not limit container options. The gateway enforces the container policy (section 5.4.3). |
| `socket` | `unix:///var/run/docker.sock` | Host daemon, as siblings | None | Simplest mode. Socket access is equal to root on the host. |
| `dind` | `tcp://dind:2376` with TLS | Separate daemon in a sidecar | The `docker:dind` sidecar runs privileged. Sysbox (`runtime: sysbox-runc`) removes this need. | Separate image cache and networks. Host paths are not visible. HTTP servers use published ports (section 5.4.5). |
| `none` | not set | n/a | n/a | Remote servers only. The wizard hides local server kinds. |

The gateway detects the mode at startup from the environment and from a `GET /_ping` call. The top status bar shows the mode.

Rejected option: the mcpx all-in-one image, which runs `dockerd` inside the gateway container. That design puts a privileged daemon in the same container as the internet-facing process.

Facts from the Docker research:

- The official `docker` image documentation states that `--privileged` "is required for Docker-in-Docker to function properly" and "provides full access to the host environment".
- `docker:dind` generates TLS certificates and listens on port 2376 when `DOCKER_TLS_CERTDIR` is set. Current stable tag: `29.10.1-dind` (2026-11-24).
- Rootless dind (`docker:dind-rootless`) still requires `--privileged`, per the Docker rootless documentation.
- Sysbox runs Docker in a container without `--privileged`. The host must have Sysbox installed.
- Tecnativa `docker-socket-proxy` (release `v0.6.0`) allows API sections with environment flags. It controls `/exec` separately from container endpoints. `/info` needs `INFO=1`, which is off by default.

---

## 5. Architecture

### 5.1 Components

```mermaid
flowchart TB
  subgraph P["Gateway process (Node.js 26)"]
    HTTP[HTTP server<br/>Hono]
    subgraph DS["Downstream"]
      ER[Era router]
      MH[Modern handler<br/>createMcpHandler]
      LS[Legacy session manager]
      AF[Aggregate server factory]
    end
    AGG[Aggregator<br/>profile views, name maps, routing tables]
    POL[Policy<br/>clients, profiles, tool settings]
    UM[Upstream manager<br/>connections, state machine, list cache]
    CR[Container runtime<br/>dockerode, attach transport, reconciler]
    TEL[Telemetry<br/>event bus, live state, call recorder]
    API[Admin API<br/>REST and SSE]
    ST[(Store<br/>SQLite, Drizzle, secrets vault)]
  end

  HTTP --> ER --> MH & LS
  MH & LS --> AF --> AGG
  AGG --> POL
  AGG --> UM --> CR
  UM --> TEL
  AF --> TEL
  HTTP --> API --> POL & UM & TEL & ST
  POL & UM & TEL --> ST
```

| Component | Responsibility |
| --- | --- |
| HTTP server | One port. Routes `/mcp`, `/api/v1/*`, `/api/v1/live`, `/healthz`, `/readyz`, and the static UI. M2 adds `/metrics`. |
| Era router | Classifies each `/mcp` request as legacy or modern with `isLegacyRequest`. |
| Modern handler | `createMcpHandler(factory, { legacy: 'reject' })`. Builds a server per request. |
| Legacy session manager | Owns legacy sessions: one `McpServer` and one `WebStandardStreamableHTTPServerTransport` per session. |
| Aggregate server factory | Builds an MCP server for a principal from the cached profile view. |
| Aggregator | Keeps an immutable `ProfileView` for each profile and revision: exposed definitions, name map, resource routing table. |
| Policy | Authenticates client tokens. Evaluates profiles and tool settings. |
| Upstream manager | One connection per enabled server. Runs the state machine, health checks, and list refresh. |
| Container runtime | Builds container specs, manages images, networks, and volumes, provides the attach transport, and reconciles orphans. |
| Telemetry | In-process event bus, live state, and call recorder. M2 adds Prometheus metrics. |
| Admin API | REST endpoints with Zod validation. SSE stream for live state. |
| Store | SQLite through Drizzle ORM. Encrypted secret storage. |

Process model: one Node.js process and one gateway instance. Durable state lives in SQLite. Live state and legacy sessions live in memory.

### 5.2 Downstream MCP endpoint

#### 5.2.1 Request routing

1. Accept `POST`, `GET`, and `DELETE` on `/mcp`.
2. Validate the `Host` and `Origin` headers with the SDK helpers (`hostHeaderValidationResponse`, `originValidationResponse`). The allow list contains the host of the public base URL and the hosts in the "Extra allowed hostnames" setting (for example `switchyard` for agents on the same Compose network, or a LAN IP address).
3. Authenticate the request (section 5.2.2). The result is a principal: one client record.
4. If `isLegacyRequest(request)` returns `true`, send the request to the legacy session manager.
5. Else, send the request to the modern handler.

The legacy session manager:

- Creates a session on `initialize`: an `McpServer` from the same factory and a `WebStandardStreamableHTTPServerTransport` with a session ID.
- Binds the session to the principal. Rejects a later request on the session that presents a different token (`403`).
- Does not freeze the tool set at `initialize`. The session server handlers read the principal's current `ProfileView` on every request (see the performance rule below).
- Closes a session after 30 min without traffic. Allows a maximum of 20 sessions for each client (setting).

Reason for sessionful legacy serving: legacy clients receive `list_changed` notifications on the GET stream and receive `elicitation/create` as a server-to-client request. The SDK stateless legacy fallback cannot carry either.

Performance rule: the handlers read the precomputed `ProfileView` of the principal's current profile on each request. They do not query the database or upstreams. The factory registers low-level request handlers for the list, call, get, read, and complete methods, not one registration for each tool. Thus a profile change or a client move to another profile takes effect on the next request in both eras. M0 spike 2 measures the cost of a per-request server.

#### 5.2.2 Client authentication and identity

- Auth mode `token` (default). The client sends `Authorization: Bearer sy_<random>`. The gateway hashes the token with SHA-256 and looks up the client. An unknown or revoked token returns `401` with `WWW-Authenticate: Bearer realm="switchyard"`. Tokens have 256 bits of entropy, so a fast hash is sufficient.
- Auth mode `none`. An explicit setting enables it. The principal is the built-in "Anonymous" client with the default profile. The UI shows a warning banner while this mode is on.
- Agent label. Modern requests carry `_meta["io.modelcontextprotocol/clientInfo"]`. Legacy sessions carry `clientInfo` from `initialize`. The gateway records `name` and `version` as the agent label. The label is for display. It is not a security boundary.
- M3 adds a spec-conformant OAuth 2.1 resource server with Protected Resource Metadata (RFC 9728) and a built-in authorization server. This serves clients that cannot send static headers.

#### 5.2.3 Capability aggregation

The exposed set for a principal is:

```text
exposed = union(profile rules) ∩ enabled servers ∩ enabled tools ∩ servers with a cached capability list
```

Profiles also filter prompts, resources, resource templates, and completions by server. A client sees the prompts and resources of a server only if its profile includes at least one tool rule or server rule for that server. `resources/read`, `prompts/get`, and `completion/complete` check this rule after the gateway resolves the owner server.

| Capability | Rule |
| --- | --- |
| Tools | Exposed name = `<slug><separator><upstream name>`. Default separator `__`. Definitions (`title`, `description`, `inputSchema`, `outputSchema`, `annotations`, `icons`) pass through unchanged. M2 adds alias and description overrides. |
| Prompts | Same prefix rule as tools. |
| Resources and templates | URIs pass through unchanged. A routing table maps each URI to its server. Sources: `resources/list` results and resource template matches. If two servers list the same URI, the first slug in sort order wins, and the server page shows the conflict. |
| Completions | Route by prompt name prefix or by the owner of the resource template. |
| Server info | `server/discover` and `initialize` return name `switchyard`, the gateway version, and `instructions`. The instructions combine the `instructions` of each exposed upstream, with a maximum of 2 KB for each server (setting, default on). |
| Declared capabilities | `tools`, `prompts`, and `resources` with `listChanged: true`, and `completions`. The gateway does not declare `logging` or the tasks extension (M3). |
| Order | Sort by exposed name. The order is deterministic, as the spec recommends. |
| Caching fields | `ttlMs` = 60 000 (setting). `cacheScope: "private"`. |
| Pagination | None. Each list returns all items in one result. Pagination is optional for servers, and 500 tool definitions fit in one response. |

Tool name length: the MCP spec allows up to 128 characters. Many LLM provider APIs limit function names to 64 characters (inference, not verified for each provider). The Anthropic API requires tool names to match `^[a-zA-Z0-9_-]{1,128}$`, and OpenAI does not allow `.`. Thus the separator setting allows only `__` and `-`, and the gateway rejects slugs with other characters. The wizard warns when `slug + separator + tool name` is longer than 64 characters.

Tools of a server that is not `Ready` stay in the list if the cache has them. A call to such a tool returns a tool error (section 5.2.4). This keeps tool lists stable and prevents notification churn when a server restarts. Tools leave the list only when the user disables the server or the tool, or when the upstream removes the tool.

#### 5.2.4 Request forwarding

```mermaid
sequenceDiagram
  participant C as Client
  participant G as Gateway
  participant U as Upstream (container stdio)
  C->>G: POST /mcp tools/call github__create_issue (_meta, progressToken)
  G->>G: Authenticate token, resolve ProfileView
  G->>G: Map name to (server github, tool create_issue)
  G->>U: tools/call create_issue (progressToken, traceparent)
  U-->>G: notifications/progress
  G-->>C: notifications/progress (same request stream)
  U-->>G: result (resultType complete)
  G->>G: Record call, update live state, learn resource links
  G-->>C: result
```

1. Resolve the exposed name to `(serverId, upstreamName)` in the principal's `ProfileView`. If the name is not in the view, return JSON-RPC error `-32602` ("Unknown tool"). Record outcome `denied` if the tool exists in another profile. Else, record `unknown`.
2. If the server is not `Ready`, return a tool result with `isError: true` and the text `Server "<display name>" is <state>.` The model can read this text.
3. Forward the request with the SDK client. Pass the arguments, the `progressToken`, and the trace keys `traceparent`, `tracestate`, and `baggage`. Pass the downstream abort signal. Apply the server call timeout (default 120 s, setting for each server).
4. Relay progress notifications to the downstream request stream.
5. If the result is `complete`, pass `content`, `structuredContent`, and `isError` through unchanged. 
6. If the result is `input_required`, apply section 5.2.5.
7. Emit a `call.finished` event.

An upstream JSON-RPC error passes through with the same code. The gateway adds the server slug to the start of the message.

Cancellation: a modern client cancels a request when it closes the request stream. A legacy client sends `notifications/cancelled`. In both cases, the SDK aborts the handler signal, and the gateway passes the abort to the upstream request.

#### 5.2.5 Multi Round-Trip Requests (MRTR)

The gateway does not keep MRTR state in memory. It wraps the routing data in the `requestState` value that the client sends back. The upstream SDK client runs with `inputRequired: { autoFulfill: false }` and calls use `allowInputRequired: true`, so the gateway receives the raw `InputRequiredResult`.

1. The upstream returns `InputRequiredResult` with `inputRequests` and an optional `requestState`.
2. The gateway returns `InputRequiredResult` with the same `inputRequests` and a new `requestState` from the SDK codec `createRequestStateCodec({ key, bind })`.
   - Payload: `{ v: 1, sid: serverId, rs: upstreamRequestState | null }`.
   - `bind` covers the client ID, the method, and the exposed name (tool or prompt name, or resource URI), as the MRTR spec recommends. The codec adds an expiry of 10 min.
   - The key comes from the master key through HKDF (section 5.8).
3. The client retries with `inputResponses` and the wrapped `requestState`.
4. The gateway verifies the state with the codec. The check fails if the client, method, or name differs, if the state expired, or if `sid` is not the owner server of the name. Then the gateway returns `-32602` ("Invalid requestState").
5. The gateway forwards the retry with `inputResponses` and the upstream `requestState`.

Era combinations:

| Downstream | Upstream | Behavior |
| --- | --- | --- |
| Modern | Modern | Pass-through with a wrapped state, as described above. |
| Legacy with session | Modern | The gateway handler returns `inputRequired(...)`. The SDK legacy shim sends `elicitation/create` to the client and runs the handler again with the responses. |
| Any | Legacy | M1: the gateway client does not declare `elicitation`, `sampling`, or `roots` in its `initialize` request, so the upstream must work without them. M2: the gateway bridges an upstream `elicitation/create` request to MRTR with a pending-call registry in memory (timeout 10 min). |

Capabilities: on each forwarded request to a modern upstream, the gateway sets `_meta["io.modelcontextprotocol/clientCapabilities"]` to the elicitation modes (form, URL) that the downstream client declared. The SDK client lets request `_meta` keys replace the keys that it adds. Thus an upstream sends only input requests that the client can answer, and it can use its own fallback for clients without elicitation. Legacy downstream sessions declare their capabilities in `initialize`, and the gateway uses those.

#### 5.2.6 Change notifications

1. An upstream reports a list change, or the admin changes the configuration.
2. The gateway refreshes the lists of that server (debounce 500 ms) and builds new `ProfileView` objects.
3. For each profile whose exposed set changed, the gateway notifies:
   - modern clients with an open `subscriptions/listen` stream that requested the matching type, through the SDK server event bus (the package exports `ServerEventBus` and `InMemoryServerEventBus`);
   - legacy sessions of clients with that profile, through the SDK list-changed notification methods of the session server.

M0 spike 2 confirms how the SDK event bus selects listen streams. If it cannot select streams by principal, the gateway notifies all listen streams. An extra `list_changed` notification is harmless: the client lists again and gets an unchanged result.

Forwarding of resource subscriptions (`resourceSubscriptions`) is in M3.

### 5.3 Upstream manager

#### 5.3.1 Server kinds

| Kind | Transport from gateway | Runtime |
| --- | --- | --- |
| `container-stdio` | Docker attach transport (section 5.4.4) | User image, for example `mcp/github` |
| `container-http` | SDK Streamable HTTP client to the container (section 5.4.5) | User image that serves Streamable HTTP |
| `package` | Docker attach transport | Runner image. npm: `npx -y <package>@<version> <args>` in the Node.js LTS image. PyPI: `uvx <package>@<version> <args>` in the official uv image. Shared cache volumes. |
| `remote` | SDK Streamable HTTP client. Legacy HTTP+SSE as an advanced option (deprecated). | None |

#### 5.3.2 Era detection

Each upstream connection uses an SDK `Client` with `versionNegotiation: { mode: 'auto' }`. The client probes with `server/discover` and falls back to `initialize`. The gateway caches the era for each server revision and shows the era and protocol version on the server page.

#### 5.3.3 State machine

```mermaid
stateDiagram-v2
  [*] --> Disabled
  Disabled --> Starting: enable
  Starting --> NeedsConfig: required secret missing
  Starting --> Connecting: container running or remote server
  Connecting --> Ready: discover or initialize succeeds
  Connecting --> NeedsAuth: HTTP 401 from remote server
  Ready --> Starting: container exits or connection lost
  Ready --> Failed: 3 consecutive failed health checks
  Starting --> Failed: error, including pull error
  Connecting --> Failed: error or timeout
  Failed --> Starting: backoff timer or Retry
  NeedsConfig --> Starting: config changed
  NeedsAuth --> Connecting: credentials set
  Stopping --> Disabled
```

- Disable: every state except `Disabled` goes to `Stopping` when the user disables the server. The diagram omits these edges.
- `Starting` includes the image pull. The UI shows the steps (pull with progress, create, start).
- Health: a `Ready` server has a health flag, `healthy` or `unhealthy`. It is `unhealthy` after a failed health check, or when more than 50% of its calls in the last minute end with a protocol error, timeout, or transport error. Tool results with `isError: true` do not count. An `unhealthy` server still takes calls.
- Backoff: 1 s, doubled after each failure, maximum 60 s. A restart from `Ready` counts as a failure, unless the server stayed `Ready` for 5 min. After 5 consecutive failures, the server stays in `Failed` until the user selects Retry.
- Failure reason: for container servers, the last 50 lines of stderr. For remote servers, the HTTP status and body summary.

#### 5.3.4 Health checks

- Modern upstream: `server/discover` every 30 s when the server had no traffic in the last 30 s. Timeout 10 s.
- Legacy upstream: `ping` on the same schedule.
- Container upstream: Docker `die` and `oom` events cause an immediate state change.

#### 5.3.5 Capability cache

When a server becomes `Ready`, the gateway fetches all pages of `tools/list`, `prompts/list`, `resources/list`, and `resources/templates/list`. It stores the lists in `server_capabilities` with a content hash. It compares the new lists with the previous lists and writes an activity event, for example "3 tools added, 1 removed". The UI shows cached lists while a server is not `Ready` and marks them as cached.

When an upstream cannot send list-change notifications, the gateway refreshes its lists after `ttlMs` (minimum 60 s).

### 5.4 Container runtime

#### 5.4.1 Docker client

- Library: dockerode `5.0.1`. Configuration comes from `DOCKER_HOST`, `DOCKER_TLS_VERIFY`, and `DOCKER_CERT_PATH`.
- At startup: `_ping`, `version`, and `info` (the socket proxy needs `INFO=1`). The top status bar shows the engine version, API version, and Docker mode.
- The gateway subscribes to `GET /events` with a label filter and reconnects with backoff.

#### 5.4.2 Docker objects owned by the gateway

| Object | Name | Notes |
| --- | --- | --- |
| Networks | `sy-net-<slug>` (bridge), one for each server with network access | Created if absent. Servers cannot reach each other. In socket modes, the gateway connects its own container to the network of each `container-http` server. It finds its own container by hostname, which Docker sets to the short container ID. |
| Volumes | `sy-cache-<slug>` | Package cache for one `package` server. Not shared, so one package cannot change the code of another server. |
| Containers | `sy-<slug>-<revision>` | One container for each enabled local server. |

Labels on each container:

| Label | Value |
| --- | --- |
| `dev.switchyard.managed` | `true` |
| `dev.switchyard.install` | Install ID, generated on first boot |
| `dev.switchyard.server` | Server ID |
| `dev.switchyard.revision` | Server configuration revision |

#### 5.4.3 Container policy

| Setting | Default | User control |
| --- | --- | --- |
| Network | `sy-net-<slug>` with internet access | "Network access" or "No network". `container-http` requires a network. For `package`, "No network" shows the warning "The runner cannot download the package without a network." |
| CPU limit | 1.0 CPU | 0.25 to 8 |
| Memory limit | 1024 MiB | 128 MiB to 16 GiB |
| PID limit | 512 | none |
| `no-new-privileges` | on | none |
| Linux capabilities | drop `ALL` | "Keep default capabilities" (compatibility toggle) |
| Read-only root filesystem | off | toggle, adds a `tmpfs` on `/tmp` |
| Init process | on (`Init: true`) | none |
| Restart policy | `no` (the gateway supervises) | none |
| Environment | configured values only | yes |
| Mounts | none | yes. Read-only by default. The gateway refuses the Docker socket as a mount source. |
| Log driver | `json-file`, 10 MB × 3 files | none |
| Privileged mode, host network, host PID | never | none |

The Docker MCP Gateway uses similar defaults: `no-new-privileges`, CPU and memory limits, and no host environment ([docker/mcp-gateway security docs](https://github.com/docker/mcp-gateway/blob/main/docs/security.md)).

#### 5.4.4 Attach transport (stdio over the Docker API)

The class `DockerAttachTransport` implements the SDK `Transport` interface.

`start()`:

1. Remove any container with the same name (for example, an exited container from a crash). Then create the container with `OpenStdin: true`, `StdinOnce: false`, `AttachStdin: true`, `AttachStdout: true`, `AttachStderr: true`, and `Tty: false`.
2. Attach with `{ stream: true, stdin: true, stdout: true, stderr: true, hijack: true }`. Attach before start, so that no output is lost.
3. Start the container.
4. Demultiplex the stream with `modem.demuxStream`. Send stdout to a newline splitter, then to JSON parse, then to `onmessage`. Send stderr to the log sink.

`send(message)`: serialize the message as JSON plus `\n` and write it to the hijacked socket.

`close()`: end stdin, stop the container with a 10 s grace period, then remove it.

If the socket ends or fails, the transport calls `onclose`, and the state machine restarts the server. The maximum line length is 16 MiB (setting). A longer line is a protocol error and causes a restart.

Stream format (Docker Engine API, attach endpoint): with `Tty: false`, each frame has an 8-byte header `[STREAM_TYPE, 0, 0, 0, SIZE1, SIZE2, SIZE3, SIZE4]`, where the size is a big-endian `uint32` and the stream type is 1 for stdout and 2 for stderr.

Open item (M0 spike): confirm that the hijacked attach connection passes through the socket proxy. Tecnativa's proxy is HAProxy in HTTP mode. If it does not pass, the fallback is the `socket` mode.

#### 5.4.5 HTTP containers

- Socket modes: the gateway connects to `http://sy-<slug>-<revision>:<port><path>` on `sy-net-<slug>`. Container DNS resolves the name.
- `dind` mode: the gateway is outside the inner daemon and cannot use its DNS. The container publishes its port to an ephemeral port on the dind host. The gateway reads the mapping with `inspect` and connects to `http://dind:<published port><path>`.
- Readiness: the gateway tries `server/discover` (or `initialize`) every 500 ms, for a maximum of 60 s.

#### 5.4.6 Images

- The gateway pulls an image when it is missing, or when the user selects "Pull latest". It streams `POST /images/create` progress to the UI.
- After a pull, the gateway records the image digest in the server status.
- Private registry credentials (`X-Registry-Auth`) are in M2.

#### 5.4.7 Reconciliation

1. At startup, list containers with label `dev.switchyard.install=<install ID>` and remove them.
2. Start all enabled servers.
3. Every 5 min, remove labeled containers that have exited, and containers whose server is deleted or disabled. Wizard test containers have the label `dev.switchyard.role=test`. The gateway removes them when the test ends, and the sweep removes them after 10 min.
4. Settings → Docker has a "Remove orphaned containers" action.

The gateway recreates containers instead of reattaching. A legacy upstream keeps session state that a gateway restart loses.

#### 5.4.8 Logs

- Stdio kinds: stderr from the attach stream.
- HTTP kinds: `container.logs({ follow: true, stdout: true, stderr: true })`.
- The gateway keeps a ring buffer of 5000 lines for each server and streams new lines to the UI over SSE. The UI offers a download of the buffer.
- Docker keeps the `json-file` log while the container exists. The gateway does not store logs in SQLite.

#### 5.4.9 Mount paths in each mode

- Socket modes: a mount source is a path on the Docker host, not in the gateway container.
- `dind` mode: a mount source is a path in the dind container. The `dind` Compose file mounts the `switchyard-workspace` volume at `/workspace` in the dind container.
- The wizard shows the rule for the current mode next to the mount fields.

### 5.5 Policy

#### 5.5.1 Clients

A client has a name, a description, one profile, and one active token. The UI shows the token once, at creation or rotation. Rotation revokes the previous token immediately. The confirmation dialog states this consequence.

#### 5.5.2 Profiles

A profile is a list of rules:

- All-servers rule: include all tools of all servers, including servers and tools added later.
- Server rule: include all tools of a server. Option "Include new tools" adds tools that the server adds later.
- Tool rule: include one tool.

The built-in profile "Default" has the all-servers rule. New clients and the "Anonymous" client use it. The user can edit it but cannot delete it.

Evaluation is deny by default. A tool is exposed only if a rule includes it, its server is enabled, and the tool is enabled.

#### 5.5.3 Tool settings

| Setting | Scope | Milestone |
| --- | --- | --- |
| Enabled | All profiles | M1 |
| Alias (exposed name override) | All profiles | M2 |
| Description override (append or replace) | All profiles | M2 |
| Parameter presets (fixed argument values, removed from the exposed schema) | All profiles, as a new derived tool | M2 |

### 5.6 Telemetry and live state

#### 5.6.1 Events

The in-process event bus carries typed events:

| Event | Producer |
| --- | --- |
| `call.started`, `call.finished` | Aggregate server |
| `client.seen` | Downstream router |
| `server.state`, `server.capabilities` | Upstream manager |
| `docker.status`, `image.pull.progress` | Container runtime |
| `server.log` | Container runtime |
| `config.changed`, `activity.created` | Admin API |

#### 5.6.2 Call records

The gateway records each `tools/call`, `prompts/get`, `resources/read`, and `completion/complete` request.

| Field | Content |
| --- | --- |
| `id` | ULID |
| `started_at`, `duration_ms` | Timing |
| `client_id`, `agent_name`, `agent_version`, `era` | Caller |
| `server_id`, `kind`, `name` | Target |
| `outcome` | `ok`, `tool_error`, `protocol_error`, `denied`, `unknown`, `not_ready`, `timeout`, `cancelled`, `input_required` |
| `error` | Short error text |
| `request_bytes`, `response_bytes` | Sizes |
| `payload` | Arguments and result. Stored only if payload capture is on (default off). |

The recorder inserts rows in batches every 1 s or every 200 rows. List requests update live state but do not create call records.

#### 5.6.3 Live state

Memory model:

- Clients: last seen time, agent labels, open listen streams and legacy sessions, era.
- Servers: state, in-flight call count.
- Edges (client to server): in-flight count, calls and errors in a ring buffer of 60 one-second slots and 60 one-minute slots, last tool, last call time.
- Tool edges (client, server, tool): the same counters. The UI receives the top 50.

Client presence:

| Presence | Condition |
| --- | --- |
| Active | A request in the last 60 s, or an open listen stream or legacy session |
| Idle | Last request within 24 h |
| Offline | No request within 24 h |

SSE protocol (`GET /api/v1/live`):

1. On connect, the server sends a `snapshot` event with the full live state.
2. The server sends deltas in batches every 250 ms: `calls` (finished call summaries), `edges` (changed counters), `servers`, `clients`, and `activity`.
3. After a reconnect, the server sends a new snapshot. SSE event IDs are not used.

#### 5.6.4 Charts and retention

- Charts for 1 h, 24 h, and 7 d query `call_records` with indexes on `(started_at)`, `(client_id, started_at)`, and `(server_id, started_at)`. The p95 comes from a sorted query.
- Retention (settings): call records 14 d, activity 90 d. A cleanup job runs every hour.

#### 5.6.5 Metrics and tracing

- M2: `/metrics` returns Prometheus text when the metrics setting is on. An optional bearer token protects it.
- Metrics: `switchyard_calls_total{client,server,outcome}`, `switchyard_call_duration_seconds{server}` (histogram), `switchyard_upstream_state{server,state}`, `switchyard_inflight_calls`. Tool names are not labels, to keep cardinality bounded. The UI has per-tool data.
- Tracing: the gateway passes `traceparent`, `tracestate`, and `baggage` `_meta` keys to upstreams unchanged. It does not export spans in M1.

### 5.7 Persistence

- File: `/data/switchyard.db`. WAL mode, `synchronous=NORMAL`.
- Drizzle migrations run at startup.

| Table | Content |
| --- | --- |
| `servers` | `id`, `slug` (unique), `display_name`, `description`, `icon`, `kind`, `enabled`, `spec` (JSON validated by the Zod schema for the kind), `revision`, timestamps |
| `server_capabilities` | `server_id`, tools, prompts, resources, templates, `hash`, `era`, `protocol_version`, `server_info`, `instructions`, `fetched_at` |
| `tool_settings` | `server_id`, `tool_name`, `enabled`, `alias`, `description_override`, `presets` |
| `profiles`, `profile_rules` | Profile metadata and rules (section 5.5.2) |
| `clients` | `id`, `name`, `description`, `profile_id`, `token_hash`, `token_prefix`, `last_seen_at`, `revoked_at` |
| `secrets` | `id`, `name` (unique), `ciphertext`, `nonce`, timestamps |
| `settings` | Key-value settings |
| `admin_users`, `admin_sessions` | One admin user in M1. Session records allow logout and revocation. |
| `activity_events` | `ts`, `actor` (`admin`, `system`, `client`), `type`, `subject_type`, `subject_id`, `summary`, `details` |
| `call_records` | Section 5.6 |
| `oauth_credentials` | Upstream OAuth tokens and client registrations, keyed by issuer (M2) |

Server spec contract (shared Zod schema, TypeScript view):

```ts
/** Server definition. The `kind` field selects the variant. */
type ServerSpec =
  | { kind: "container-stdio"; image: string; command?: string[]; args: string[]; env: EnvVar[]; runtime: ContainerRuntime }
  | { kind: "container-http"; image: string; port: number; path: string; command?: string[]; args: string[]; env: EnvVar[]; runtime: ContainerRuntime }
  | { kind: "package"; ecosystem: "npm" | "pypi"; package: string; version: string; args: string[]; env: EnvVar[]; runtime: ContainerRuntime }
  | { kind: "remote"; url: string; transport: "streamable-http" | "sse"; headers: Header[]; auth: RemoteAuth };

/** Environment variable. The value is a literal or a secret reference. */
type EnvVar = { name: string; value: { type: "literal"; value: string } | { type: "secret"; secretId: string } };

/** HTTP header for a remote server. The value is a literal or a secret reference. */
type Header = EnvVar;

/** Container limits and options (section 5.4.3). */
type ContainerRuntime = {
  cpus: number;
  memoryMiB: number;
  network: "gateway" | "none";
  mounts: { type: "bind" | "volume"; source: string; target: string; readOnly: boolean }[];
  readOnlyRootFs: boolean;
  user?: string;
  keepDefaultCapabilities: boolean;
};

/** Remote authentication. OAuth is M2. */
type RemoteAuth = { type: "none" } | { type: "bearer"; secretId: string } | { type: "oauth"; clientId?: string };
```

Common fields on every server: `slug`, `displayName`, `description`, `icon`, `enabled`, and `callTimeoutMs`.

Concurrency: each resource has a `revision`. `PUT` and `PATCH` require `If-Match: <revision>`. A mismatch returns `409`. The UI then shows "Changed in another session. Reload to see the latest version."

### 5.8 Secrets

- Master key: environment variable `SWITCHYARD_MASTER_KEY` (32 bytes, base64), or the file `/data/master.key`, created at first boot with mode `0600`.
- Encryption: AES-256-GCM for each value, random 96-bit nonce, and the secret ID as additional authenticated data.
- API: create, update value, rename, and delete. Delete fails while a server references the secret. The API never returns a value. The UI shows "Set", the update time, and "Used by".
- Use: the gateway decrypts values when it creates a container (environment) or sends a request to a remote server (headers).
- Exposure: container environment is visible to any user of the Docker API (`docker inspect`). The Security section of the settings page states this.
- Wrong key at startup: the gateway cannot decrypt secrets. Affected servers go to `NeedsConfig`, and the UI shows "Master key does not match stored secrets."
- Key rotation is in M2.
- Backups: if `master.key` is on the same volume as the database, a volume backup contains both. The settings page states this and recommends `SWITCHYARD_MASTER_KEY` for separation.

### 5.9 Admin API

- Base path `/api/v1`. JSON bodies and Zod validation with `@hono/zod-validator`.
- The Zod schemas live in the shared `contracts` package. The UI forms use the same schemas.

| Resource | Operations |
| --- | --- |
| `/auth` | `POST /login`, `POST /logout`, `GET /me`, `POST /setup` (first run only) |
| `/servers` | list, create, get, update, delete. Actions: `start`, `stop`, `restart`, `pull`, `test`. Sub-resources: `capabilities`, `tools/{name}/settings`, `logs` (SSE) |
| `/servers/test` | Test an unsaved spec. SSE stream of steps. Used by the wizard. |
| `/profiles` | list, create, get, update, delete. `preview` returns the exposed tool set and a token estimate. |
| `/clients` | list, create (returns the token once), get, update, delete, `rotate` |
| `/secrets` | list (metadata only), create, update value, rename, delete |
| `/activity` | Query with filters and cursor paging |
| `/calls` | Query with filters, get one record, statistics |
| `/live` | SSE (section 5.6.3) |
| `/docker` | status, `prune-orphans` |
| `/settings` | get, update |
| `/config` | `export` (YAML or JSON download), `import/preview` (diff), `import/apply` |

Admin authentication:

- One admin user in M1. The first-run page asks for the password, unless `SWITCHYARD_ADMIN_PASSWORD` sets it.
- Password hash: `scrypt` from `node:crypto` with N = 2^17, r = 8, p = 1 (OWASP parameters). This needs no native dependency.
- Session cookie `sy_session`: `HttpOnly`, `SameSite=Strict`, and `Secure` when the public URL uses HTTPS.
- Mutating requests must have an `Origin` header that matches the public URL.

### 5.10 Security model

| Boundary | Trust | Controls |
| --- | --- | --- |
| Admin browser to API | Trusted admin | Password login, session cookie, Origin check |
| Client to `/mcp` | Authenticated, input not trusted | Token per client, profile filter, Host and Origin validation, 4 MiB SDK body limit, bound MRTR state |
| Gateway to upstream code | Partly trusted third-party code | Container policy (section 5.4.3), no host environment, network choice per server, read-only mounts by default |
| Upstream metadata | Not trusted | The UI shows tool annotations as hints. The MCP spec says that clients must treat annotations as untrusted unless the server is trusted. |
| Gateway to Docker daemon | Root-equivalent | Socket proxy limits API sections. `dind` mode moves containers to a separate daemon. |
| Data at rest | Sensitive | Secrets encrypted. Token hashes only. Payload capture off by default. |

The gateway never logs environment values, header values, or tokens. Code review checks this rule.

---

## 6. UI and UX design

### 6.1 Principles

1. Forms, not JSON. JSON appears only in read-only views (schemas, payloads), with a copy button.
2. Live by default. Lists and charts update over SSE. A Refresh button stays available.
3. Dense and easy to scan: data grids, chips, and status pills.
4. Each destructive action has a confirmation that states the consequence.
5. Each long operation (pull, start, discover) shows its steps and progress.
6. Keyboard access: `⌘K` command palette, `/` focuses the page search, and all dialogs and grids work with the keyboard.

### 6.2 Visual language

| Token | Dark (default) | Light | Use |
| --- | --- | --- | --- |
| Background | zinc 950 | zinc 50 | App background |
| Surface | zinc 900 | white | Cards, tables, dialogs |
| Border | zinc 800 | zinc 200 | 1 px borders |
| Text, muted text | zinc 100, zinc 400 | zinc 900, zinc 500 | Body, secondary text |
| Accent | blue 500 | blue 600 | Primary buttons, links, focus ring |
| Success | emerald 500 | emerald 600 | `Ready`, `ok` |
| Warning | amber 500 | amber 600 | `unhealthy` badge, `NeedsConfig`, `NeedsAuth` |
| Danger | red 500 | red 600 | `Failed`, errors, destructive actions |
| Gateway | violet 500 | violet 600 | Gateway node and profile chips |

- Type: Inter Variable for UI text. JetBrains Mono for identifiers, tool names, timestamps, and numbers in tables. Base size 14 px. Table row height 36 px.
- Shape: 8 px radius on controls, 12 px radius on cards.
- Icons: Lucide, 16 px in tables, 20 px in headers.
- Motion: 150 ms transitions. Edge pulses for calls. All motion stops when `prefers-reduced-motion` is set.
- Themes: Dark, Light, and System.

Server state display:

| State | Pill | Icon |
| --- | --- | --- |
| `Ready` | green | circle-check |
| `Ready` with `unhealthy` flag | green pill plus amber "Unhealthy" badge | triangle-alert on the badge |
| `Starting`, `Connecting` | blue | loader (animated) |
| `NeedsConfig` | amber | key-round |
| `NeedsAuth` | amber | log-in |
| `Failed` | red | circle-x |
| `Disabled`, `Stopping` | gray | circle-pause |

The pill always shows the state label, so color is never the only signal.

### 6.3 App shell

```text
┌───────────┬──────────────────────────────────────────────────────────────────────────────┐
│ ◆ Switch- │ https://mcp.home.lan/mcp ⧉ │ MCP 2026-07-28 + legacy │ 🐳 socket-proxy · Engine   │
│   yard    │ 29.10.1 · 9 containers │ ⏱ 3d 4h │ ● Live │        [⌕ Search  ⌘K] [◐] [admin ▾] │
├───────────┼──────────────────────────────────────────────────────────────────────────────┤
│ ▦ Dash-   │                                                                              │
│   board   │                          page content                                        │
│ ⑃ Topology│                                                                              │
│ ▤ Servers │                                                                              │
│ ◎ Clients │                                                                              │
│ ⛉ Profiles│                                                                              │
│ ∿ Activity│                                                                              │
│ ⚙ Settings│                                                                              │
│           │                                                                              │
│ v0.1.0  ◧ │                                                                              │
└───────────┴──────────────────────────────────────────────────────────────────────────────┘
```

- Sidebar items: Dashboard, Topology, Servers, Clients, Profiles, Activity, Settings. The footer shows the version and the collapse button.
- Top bar: the MCP endpoint URL with a copy button, the protocol revisions served, a Docker chip (mode, engine version, container count), uptime, the live connection indicator, search, theme, and the user menu.
- Live indicator states: "Live" (green), "Reconnecting" (amber), "Offline" (red).

### 6.4 Screens

#### 6.4.1 Dashboard

Purpose: show health and current usage on one page.

```text
┌ Dashboard ─────────────────────────────────────────────────────────────── [1h ▾] ┐
│ ┌Servers──┐ ┌Clients──┐ ┌Tools────┐ ┌Calls/min┐ ┌Error rate┐ ┌p95──────┐         │
│ │ 8/9 ✓   │ │ 3 active│ │ 142     │ │ 37 ▁▃▅▇ │ │ 1.2 %    │ │ 840 ms  │         │
│ └─────────┘ └─────────┘ └─────────┘ └─────────┘ └──────────┘ └─────────┘         │
│ ┌ Live topology ──────────────────────────────────────────────── Open ⤢ ┐        │
│ │ [Claude Code]─ ─ ─►┐                    ┌──►[github   ✓ 41 tools]    │        │
│ │ [Cursor     ]─────►├──►[ Switchyard ]───┼─ ►[postgres ✓ 12 tools]    │        │
│ │ [n8n agent  ]      ┘                    └──►[notion   ⚠ unhealthy]   │        │
│ └───────────────────────────────────────────────────────────────────────┘        │
│ ┌ Recent calls ── ● Stream ───────────┐ ┌ Top tools (1h) ─────────────────┐      │
│ │ 14:03:12 Cursor → github__search  ✓ │ │ github__search_code   ████ 212  │      │
│ │ 14:03:10 Claude → postgres__query ✗ │ │ postgres__query       ███  140  │      │
│ └─────────────────────────────────────┘ └─────────────────────────────────┘      │
│ ┌ Server health ──────────────────────────────────────────────────────────┐      │
│ │ card per server: icon, name, kind, state pill, tools, calls 1h sparkline,│      │
│ │ errors, p95, container CPU and memory bars (M2)                         │      │
│ └─────────────────────────────────────────────────────────────────────────┘      │
└──────────────────────────────────────────────────────────────────────────────────┘
```

- KPI cards link to filtered lists.
- The topology card is the compact form of the Topology page (section 6.4.2).
- Server health cards follow the Dockhand environment card pattern: header with icon and state, counts row, health banner, sparkline.

#### 6.4.2 Topology

Purpose: show which clients use which servers and tools, live.

- Layout: three columns from left to right: clients, the gateway, servers. ELK layered layout. Optional fourth column: tools of the selected server.
- Client node: client name, agent labels (for example "Claude Code 2.4"), presence dot, era badge (`modern` or `legacy`).
- Server node: icon, display name, kind icon, state pill, tool count.
- Edge: width scales with calls per minute. The edge is dashed and animated while a call is in flight. A pulse runs once for each finished call, with a maximum of 4 pulses per second on an edge. Red marks an edge with errors in the last minute.
- Hover on an edge: calls, errors, p95, last tool, last call time.
- Select a node: a side panel shows details and links to the client page or server page.
- Controls: time window (1 min, 5 min, 1 h), client filter, server filter, "Show tools", zoom, fit, and a legend.
- "View as table" shows the same edges in a data grid for screen reader users.

#### 6.4.3 Servers

```text
┌ ▤ Servers (9) ● ── [⌕ Search servers] [All states ▾] [All kinds ▾] [+ Add server] [↻] ┐
│ Name ↕        Kind            State      Tools   Clients Calls 1h Errors p95    Actions│
│ ◉ github      Container stdio ● Ready    41/41   3       812      0.4 %  620ms  ≣ ↻ ⏸ ✎ 🗑│
│ ◉ postgres    Container HTTP  ● Ready    12/12   2       140      2.1 %  85ms   ≣ ↻ ⏸ ✎ 🗑│
│ ◉ fetch       npm package     ◌ Starting —       —       —        —      —      ≣ ↻ ⏸ ✎ 🗑│
│ ◉ notion      Remote          ● Ready ▲  22/22   1       31       12 %   2.4s   ≣ ↻ ⏸ ✎ 🗑│
└──────────────────────────────────────────────────────────────────────────────────────┘
```

- Row actions: Logs, Restart, Stop or Start, Edit, Delete.
- A row selection opens the server detail page.
- Bulk actions for selected rows: Start, Stop, Restart.

#### 6.4.4 Server detail

Tabs:

| Tab | Content |
| --- | --- |
| Overview | State timeline (last 24 h), connection facts (era, protocol version, server info, URL or image digest, container ID), resource limits, call and latency charts, last failure reason with stderr lines |
| Tools | Grid: name, title, annotation chips (read-only, destructive, idempotent, open world), enabled switch, profiles that include the tool, calls 24 h. An expanded row shows the input and output schema as a parameter table. "View JSON" opens a read-only view. M2: "Try tool" form generated from `inputSchema`. |
| Prompts | Grid: name, arguments, calls |
| Resources | Grid: URI, name, MIME type. Templates in a second section. URI conflicts at the top. |
| Logs | Live log viewer: ANSI colors, search, follow toggle, pause, download |
| Settings | The wizard sections as one form. Footer: "Unsaved changes", Cancel, Save, and "Save & restart" (the Dockhand "Save & redeploy" pattern) |
| Activity | Activity events for this server |

#### 6.4.5 Add server wizard

The wizard is a full-height dialog with a step list on the left. "Next" validates the current step with the shared Zod schema. "Back" keeps the entered values.

```text
┌ Add server ─────────────────────────────────────────────────────────────────────── ✕ ┐
│ ① Source           │  How does this server run?                                      │
│ ② Details          │  ┌───────────────┐ ┌───────────────┐ ┌───────────────┐           │
│ ③ Environment      │  │ 🐳 Docker     │ │ 🐳 Docker     │ │ ⬢ npm package │           │
│ ④ Runtime          │  │ image (stdio) │ │ image (HTTP)  │ │ runs with npx │           │
│ ⑤ Identity, access │  └───────────────┘ └───────────────┘ └───────────────┘           │
│ ⑥ Test and create  │  ┌───────────────┐ ┌───────────────┐                             │
│                    │  │ 🐍 PyPI       │ │ 🌐 Remote     │                             │
│                    │  │ runs with uvx │ │ server (URL)  │                             │
│                    │  └───────────────┘ └───────────────┘                             │
├────────────────────┴─────────────────────────────────────────────────────────────────┤
│                                                               [Cancel]  [Next →]     │
└──────────────────────────────────────────────────────────────────────────────────────┘
```

| Step | Fields and behavior |
| --- | --- |
| 1 Source | Five kind cards. In Docker mode `none`, the three container kinds are disabled with the hint "Requires Docker access". M2: "Paste a command or config snippet" fills the later steps from an `mcpServers` entry, a `docker run` line, or an `npx` or `uvx` line. |
| 2 Details | Docker kinds: image reference, "Pull now" with a progress bar, command override and arguments as a token list (add, edit, drag to reorder). HTTP image: container port and MCP path (default `/mcp`). Package kinds: package name, version (default `latest`, M2 resolves the exact version), arguments. Remote: URL, transport (Auto, Streamable HTTP, Legacy SSE), authentication (None, Bearer token from a secret, OAuth in M2), custom headers. |
| 3 Environment | Key-value editor (Dockhand pattern): name, value, secret toggle. The secret toggle replaces the value with a secret picker ("Use existing" or "Create secret"). Status icon on each row: set, missing, or invalid name. "Load .env" imports `KEY=value` lines as rows. Name rule: `^[A-Za-z_][A-Za-z0-9_]*$`. |
| 4 Runtime | Container kinds only. CPU limit, memory limit, network ("Network access" or "No network", with the rules in section 5.4.3), mounts (type, source, target, read-only switch, with the path rule for the current Docker mode), user, read-only root filesystem, "Keep default capabilities". |
| 5 Identity, access | Slug (generated from the image or package name, editable, unique, `^[a-z0-9][a-z0-9-]{0,31}$`), display name, icon (from the server `icons` after the test, a Lucide picker, or an upload), description, profiles that include this server (profiles with the all-servers rule show as included and locked), call timeout. |
| 6 Test and create | Runs pull, start, connect, discover, and list as visible steps. Shows era, protocol version, server info, and the discovered tools, prompts, and resources. Warns about tool names longer than 64 characters with the prefix. Buttons: Back, "Create disabled", and "Create and start". |

A test failure shows the failed step, the reason, and the last stderr lines. The user can go back, change a field, and run the test again.

#### 6.4.6 Clients

- Grid: name, profile, token prefix, presence, agent labels, era, last seen, calls 24 h.
- "New client" dialog: name, description, profile. On create, a second dialog shows the token once and the "Connect" panel.
- Connect panel: copyable setup snippets for Claude Code, Cursor, VS Code, and a generic HTTP client. The gateway generates each snippet from a template with the endpoint URL and token. The templates live in code and need a check against each client release.
- Client detail tabs:
  - Overview: presence, agent labels with versions, era, protocol version, source IP, open streams or sessions.
  - Access: the exposed tool list from the profile, with a link to the profile editor.
  - Usage: calls by server and by tool over time.
  - Activity: activity events for this client.
- Token rotation: the confirmation text is "Rotate token? The current token stops working immediately."

#### 6.4.7 Profiles

```text
┌ Profile: Coding agents ────────────────────────────────── [Cancel] [Save profile] ┐
│ ┌ Servers and tools ─────────────── [⌕ Filter tools] [Read-only only ☐] ┐ ┌ Summary ──────┐ │
│ │ ☑ github            41/41  ☑ Include new tools                       │ │ 58 tools      │ │
│ │   ☑ search_code     read-only                                        │ │ ≈ 9.4k tokens │ │
│ │   ☑ create_issue    destructive                                      │ │ 2 clients     │ │
│ │ ◩ postgres          5/12                                             │ │ Cursor, n8n   │ │
│ │   ☑ query           read-only                                        │ └───────────────┘ │
│ │   ☐ execute         destructive                                      │                   │
│ │ ☐ notion            0/22                                             │                   │
│ └──────────────────────────────────────────────────────────────────────┘                   │
└────────────────────────────────────────────────────────────────────────────────────────────┘
```

- Tree with three-state checkboxes for servers and tools. Search and annotation filters.
- Summary: tool count, estimated context tokens of the tool definitions (characters divided by 4), and the clients that use the profile. mcpx has a similar estimator (`services/tool-token-estimator.ts`).

#### 6.4.8 Activity

- Streaming table (Dockhand pattern): time (monospace), type icon, actor, subject, summary, outcome.
- Filters: type (calls, configuration, lifecycle), client, server, outcome, time range.
- "Stream" toggle. When the user scrolls away from the top, the table pauses and shows "N new events".
- The details drawer for a call shows client, agent, server, tool, duration, outcome, and error. If payload capture was on, it also shows arguments and result in a read-only JSON view.

#### 6.4.9 Settings

| Section | Content |
| --- | --- |
| General | Public base URL, tool name separator (`__` or `-`), extra allowed hostnames, default call timeout, server instructions on or off |
| Security | Admin password, client auth mode (`token` or `none`), session lifetime |
| Docker | Mode and status (read-only), network name, runner images (npm and PyPI, pinned by digest), "Remove orphaned containers", registry credentials (M2) |
| Secrets | Name, used by, updated time. Create, update value, rename, delete. |
| Data | Retention periods, payload capture (with the hint "Stores tool arguments and results in the database."), export configuration, import configuration with a diff preview |
| About | Version, build, SDK versions, license notices |

Export format: a versioned YAML document (`apiVersion: switchyard/v1`, `kind: Config`). It contains servers, profiles, tool settings, client names and profiles (without tokens), and secret names (without values). Import shows a diff and asks for the missing secret values before it applies the changes.

#### 6.4.10 First run

1. Set the admin password.
2. Show the Docker status and mode, with a link to the deployment documentation when the mode is `none`.
3. Show the MCP endpoint URL and offer "Add server" and "New client".

### 6.5 JSON surfaces in mcpx and their replacements

| mcpx JSON surface | Evidence | Replacement |
| --- | --- | --- |
| Add server, "custom" tab: `mcpServers` JSON in Monaco | `AddServerModal.tsx`, `McpJsonForm.tsx` | Add server wizard (section 6.4.5) |
| Edit server JSON | `EditServerModal.tsx` | Server Settings tab |
| Add server, "migrate" tab: JSON paste or upload of many servers | `AddServerModal.tsx`, `components/ui/json-upload.tsx` | Configuration import with diff (M1). Snippet prefill in the wizard (M2). |
| `app.yaml`: permissions, tool groups, tool extensions, auth | `packages/mcpx-server/src/config.ts`, `env.ts:108` | Profiles editor, client editor, tool settings, Security settings |
| `mcp.json` server list | `env.ts:109` | Server records in SQLite |
| Env value objects `{ fromEnv }` and `{ fromSecret }` | `request-schemas.ts` (`envValueSchema`) | Environment editor with secret toggle and secret picker |
| Custom tool parameter JSON | `components/tools/JsonEditor.tsx`, `DynamicJsonForm.tsx` | Parameter presets form generated from `inputSchema` (M2) |

### 6.6 Real-time behavior

- The UI opens one SSE connection after login. The handler writes snapshot and delta data into the TanStack Query cache, so all views read one source.
- On reconnect, the UI applies the new snapshot without notifications.
- New rows in live tables show a highlight for 1 s.
- Above 4 pulses per second on one edge, the graph shows a steady glow and the call rate instead of single pulses.

### 6.7 Accessibility

- WCAG 2.2 AA contrast in both themes.
- Status always has an icon and a text label.
- The topology graph has a table view.
- The wizard, grids, and tree support full keyboard use. Dialogs use the focus management of the Radix primitives.
- An ARIA live region (polite) announces only changes of the live connection state. It does not announce each call.

---

## 7. Technology stack

Versions are the latest stable releases on npm on 2026-12-05. Pin exact versions in `package.json` and commit the lockfile.

### 7.0 Engine language options

The UI is React in all options. The engine (MCP processing, Docker control, store, admin API) can use Node.js, Go, or Rust. The MCP SDK page lists the TypeScript, Go, and Rust SDKs as Tier 1. Sections 7.1 and 7.2 describe the Node.js option. The workload is I/O-bound with few clients, so raw speed does not decide the choice.

| Factor | Node.js (TypeScript SDK `2.4.0`) | Go (go-sdk `v1.9.0`, Go 1.27.4) | Rust (`rmcp` 3.12.1) |
| --- | --- | --- | --- |
| Modern and legacy serving | `createMcpHandler` for modern, sessionful transport for legacy, `isLegacyRequest` router | Streamable HTTP serves `2026-07-28` only with `Stateless: true`. Stateful mode serves legacy only. Thus two handlers and a router, as in Node.js. | One Streamable HTTP server: modern requests are stateless, and `legacy_session_mode` (default on) keeps `initialize` sessions |
| Upstream era detection | `versionNegotiation: { mode: 'auto' }` | `Client.Connect` tries `server/discover`, then falls back to `initialize` | `ClientLifecycleMode::Auto` |
| MRTR pass-through | Verified: `autoFulfill: false`, `allowInputRequired`, `createRequestStateCodec` | Supported. The pass-through API is not verified. | Manual rounds with the `*_once` client methods. State codec not verified. |
| Legacy HTTP+SSE upstream client | `SSEClientTransport` | `SSEClientTransport` (`mcp/sse.go`) | Not provided. Drop the option or write it. |
| Custom stdio-over-Docker transport | `Transport` interface | `Transport` interface | `Transport` trait |
| Docker client | dockerode `5.0.1` (community). Types target v4. | Official `github.com/moby/moby/client` `v0.6.3`, the same code as the Docker CLI attach | bollard `0.22.0` (community, mature) |
| Reference implementation | none | Docker MCP Gateway (Go) does container-per-server aggregation | none |
| SQLite | better-sqlite3 (native module, ABI check in build) | `modernc.org/sqlite` `v1.64.0` (pure Go, no cgo) | rusqlite or sqlx (bundled C) |
| Shared contracts with the React UI | Same Zod schemas in API and forms | Huma `v2.41.0` makes OpenAPI 3.1 from Go types. Orval `8.52.0` makes the TS client and Zod form schemas. | utoipa OpenAPI, then Orval (same as Go) |
| Image | `node:26-slim` plus app, about 250 MB | Static binary on distroless, about 30 MB | Static binary on distroless, about 20 MB |
| Build and iteration speed | Fast | Fast | Slow compiles, steeper language |
| Languages in the repository | One | Two | Two |

Image sizes are estimates, not measurements.

Recommendation: **Go**.

- The engine is mostly Docker control and stream relay. The official Docker client and the Docker MCP Gateway source give a proven base for the riskiest part (attach transport, section 5.4.4).
- One static binary with no native modules removes the better-sqlite3 build step and gives a small image.
- The cost is a second language and generated contracts instead of shared Zod schemas. Orval generates the Zod schemas for forms, so the wizard keeps client-side validation.
- Rust gives the simplest dual-era server, but has no legacy SSE client and has slower iteration. Its speed gain does not matter at this load.
- Node.js is the lowest-effort choice for one person (one language, and the SDK that gets features first). Choose it if one language matters more than the Docker fit.

If the choice is Go, M0 spike 3 also verifies MRTR pass-through in go-sdk, and sections 7.1, 7.2, 8, and 9.1 change to the Go stack.

### 7.1 Runtime and tooling

| Item | Version | Reason |
| --- | --- | --- |
| Node.js | 26.14.0 (LTS "Lithium") | Active LTS. MCP SDK v2 and dockerode target Node.js. |
| TypeScript | 7.0.2 | Current stable. If a tool needs the TypeScript JavaScript API, pin TypeScript 6 for that tool only. |
| Bun | 1.4.5, package manager and workspaces only | Project default package manager. The gateway runs on Node.js, because dockerode's hijacked attach streams target Node.js HTTP. |
| Biome | 2.6.10 | Lint and format, one tool |
| Vitest | 5.1.2 | Unit and integration tests |
| Playwright | 1.65.2 | UI end-to-end tests |

### 7.2 Gateway

| Package | Version | Use |
| --- | --- | --- |
| `@modelcontextprotocol/server` | 2.4.0 | Downstream MCP, dual-era |
| `@modelcontextprotocol/client` | 2.4.0 | Upstream MCP, version negotiation, Streamable HTTP and legacy SSE clients |
| `hono` | 4.13.23 | HTTP routing. `createMcpHandler().fetch` mounts on `c.req.raw`. |
| `@hono/node-server` | 2.1.11 | Node.js adapter, static files |
| `@hono/zod-validator` | 0.9.1 | Request validation with the shared Zod schemas |
| `zod` | 4.6.7 | Shared schemas |
| `dockerode` | 5.0.1 | Docker Engine API, attach, demux, events |
| `@types/dockerode` | 4.0.2 | Types. They target dockerode 4. M0 checks the subset in use. |
| `drizzle-orm` | 0.45.4 | Type-safe SQL and migrations |
| `drizzle-kit` | 0.31.11 | Migration generation |
| `better-sqlite3` | 13.2.0 | SQLite driver. `node:sqlite` is still at stability 1.2 in Node.js 26, and Drizzle 0.45.4 has no driver for it. |
| `pino` | 10.4.0 | JSON logs |
| `prom-client` | 15.1.3 | Prometheus metrics (M2) |
| `shell-quote` | 1.12.0 | Snippet import tokenizer (M2) |
| `node:crypto` | built in | scrypt, AES-256-GCM, HKDF, SHA-256 |

### 7.3 Web UI

| Package | Version | Use |
| --- | --- | --- |
| `react`, `react-dom` | 19.3.1 | UI runtime |
| `vite`, `@vitejs/plugin-react` | 8.4.1, 6.3.1 | Build and dev server |
| `tailwindcss` | 4.3.5 | Styling and design tokens |
| `shadcn` (CLI) with `radix-ui` | 4.24.1, 1.8.2 | Copied-in components on Radix primitives |
| `@tanstack/react-router` | 1.171.0 | Type-safe routes and search parameters |
| `@tanstack/react-query` | 5.108.5 | Server state and the live cache |
| `@tanstack/react-table` | 9.3.1 | Data grids |
| `@tanstack/react-virtual` | 3.14.32 | Virtual lists for logs and activity |
| `@tanstack/react-form` | 1.33.6 | Wizard and settings forms with Zod validation |
| `@xyflow/react` | 13.0.3 | Topology graph |
| `elkjs` | 0.12.2 | Graph layout |
| `recharts` | 3.11.3 | Charts through the shadcn chart component |
| `lucide-react` | 1.88.0 | Icons |
| `sonner` | 2.0.8 | Toasts |
| `cmdk` | 1.1.1 | Command palette |
| `motion` | 15.0.1 | Edge and layout animation |
| `@uiw/react-codemirror` | 4.25.14 | Read-only JSON and YAML views |
| `ansi_up` | 6.0.6 | ANSI colors in the log viewer |

### 7.4 Images

| Image | Tag | Use |
| --- | --- | --- |
| `node` | `26-slim`, pinned by digest | Gateway base and npm runner |
| `docker` | `29.10.1-dind` | `dind` sidecar |
| `tecnativa/docker-socket-proxy` | release `v0.6.0`. Confirm the Docker Hub tag name in M0. | Socket proxy |
| `ghcr.io/astral-sh/uv` | Python variant, pinned by digest | PyPI runner |

---

## 8. Repository layout

```text
.
├── apps/
│   ├── gateway/                 Node.js service
│   │   └── src/
│   │       ├── main.ts          Startup, wiring, shutdown
│   │       ├── http/            Hono app, static UI, health
│   │       ├── mcp/             Era router, legacy sessions, aggregate server, MRTR state
│   │       ├── upstream/        Connections, state machine, capability cache
│   │       ├── docker/          Client, container spec, attach transport, reconciler
│   │       ├── policy/          Client auth, profiles, tool settings
│   │       ├── telemetry/       Event bus, live state, recorder, metrics (M2)
│   │       ├── api/             Admin REST routes and SSE
│   │       └── store/           Drizzle schema, migrations, secrets vault
│   └── web/                     React SPA
│       └── src/
│           ├── routes/          TanStack Router file routes
│           ├── features/        dashboard, topology, servers, wizard, clients, profiles, activity, settings
│           ├── components/      shadcn components and shared widgets
│           └── live/            SSE client and query cache updates
├── packages/
│   └── contracts/               Zod schemas: ServerSpec, API types, live events
├── test/
│   └── fixtures/echo-mcp/       Test MCP server image (stdio and HTTP, modern and legacy)
├── deploy/
│   ├── Dockerfile
│   ├── compose.socket-proxy.yaml
│   └── compose.dind.yaml
└── docs/
    └── TDS.md
```

---

## 9. Packaging and deployment

### 9.1 Image

Multi-stage build:

1. Stage `build` on `node:26-slim`: copy the Bun binary from the official Bun image, run `bun install --frozen-lockfile`, and build `contracts`, `web`, and `gateway`.
2. Check the native module in the build stage: `node -e "require('better-sqlite3')"`. This makes sure that the binary matches the Node.js ABI of the runtime.
3. Stage `runtime` on `node:26-slim`: copy the build output and production dependencies. Run as user `node` (UID 1000). Expose port 8080. Declare volume `/data`. Add a `HEALTHCHECK` that calls `/healthz`.

In `socket` mode, the gateway user needs the group of the Docker socket. The Compose file sets `group_add` with the socket GID.

### 9.2 Compose: `socket-proxy` mode

```yaml
services:
  switchyard:
    image: ghcr.io/OWNER/switchyard:0.1.0
    init: true
    ports: ["127.0.0.1:8080:8080"]
    environment:
      SWITCHYARD_PUBLIC_URL: http://localhost:8080
      DOCKER_HOST: tcp://docker-proxy:2375
    volumes: ["switchyard-data:/data"]
    networks: [default, docker-api]
    depends_on: [docker-proxy]
  docker-proxy:
    image: tecnativa/docker-socket-proxy:PINNED_TAG
    environment:
      # Validate this list against the pinned image in M0.
      INFO: 1
      CONTAINERS: 1
      IMAGES: 1
      NETWORKS: 1
      VOLUMES: 1
      EVENTS: 1
      POST: 1
      EXEC: 0
    volumes: ["/var/run/docker.sock:/var/run/docker.sock:ro"]
    networks: [docker-api]
networks:
  default: {}
  docker-api: { internal: true }
volumes:
  switchyard-data: {}
```

The `:ro` flag on the socket mount does not make the API read-only. The proxy flags control the API.

### 9.3 Compose: `dind` mode

```yaml
services:
  switchyard:
    image: ghcr.io/OWNER/switchyard:0.1.0
    init: true
    ports: ["127.0.0.1:8080:8080"]
    environment:
      SWITCHYARD_PUBLIC_URL: http://localhost:8080
      DOCKER_HOST: tcp://dind:2376
      DOCKER_TLS_VERIFY: "1"
      DOCKER_CERT_PATH: /certs/client
    volumes:
      - switchyard-data:/data
      - dind-certs-client:/certs/client:ro
    depends_on: [dind]
  dind:
    image: docker:29.10.1-dind
    privileged: true          # With Sysbox: remove this line and set runtime: sysbox-runc.
    environment:
      DOCKER_TLS_CERTDIR: /certs
      DOCKER_TLS_SAN: DNS:dind   # The server certificate must be valid for the name in DOCKER_HOST.
    volumes:
      - dind-certs-ca:/certs/ca
      - dind-certs-client:/certs/client
      - dind-data:/var/lib/docker
      - switchyard-workspace:/workspace
volumes:
  switchyard-data: {}
  dind-certs-ca: {}
  dind-certs-client: {}
  dind-data: {}
  switchyard-workspace: {}
```

### 9.4 Environment variables

| Variable | Default | Use |
| --- | --- | --- |
| `SWITCHYARD_PUBLIC_URL` | `http://localhost:8080` | Origin and Host allow list, links in snippets |
| `SWITCHYARD_PORT` | `8080` | Listen port |
| `SWITCHYARD_DATA_DIR` | `/data` | Database, master key file |
| `SWITCHYARD_MASTER_KEY` | not set | Secret encryption key (base64, 32 bytes) |
| `SWITCHYARD_ADMIN_PASSWORD` | not set | First-run admin password |
| `SWITCHYARD_LOG_LEVEL` | `info` | pino level |
| `DOCKER_HOST`, `DOCKER_TLS_VERIFY`, `DOCKER_CERT_PATH` | not set | Docker connection. If not set and no socket exists, the mode is `none`. |

All other settings live in the database and in the UI.

---

## 10. Failure modes

| Failure | Detection | Behavior | User sees |
| --- | --- | --- | --- |
| Docker not reachable | `_ping` fails at startup or later | Local servers go to `Failed`. Retry with backoff. Remote servers continue. | Docker chip red, "Docker not reachable at `<DOCKER_HOST>`." |
| Image pull fails | Pull stream error | Server `Failed` with the registry message | Wizard step or server page shows the message and "Retry" |
| Container exits at start | `die` event, attach stream end | Restart with backoff, then `Failed` | Last 50 stderr lines on the server page |
| Upstream hangs | Call timeout | Tool error `timeout`. Health checks can mark the server `unhealthy`. | Call row with outcome `timeout` |
| Invalid JSON on stdout | Parse error in the transport | Log the line, restart the server | Log line and state change |
| Gateway restart | Startup | Remove orphaned containers. Start enabled servers. Legacy sessions end: the SDK returns `404` for an unknown session, and the client sends `initialize` again. Modern clients lose only in-flight requests. | Short `Starting` states |
| SSE drops | EventSource error | Browser reconnects. The server sends a snapshot. | Live indicator amber, then green |
| Wrong master key | Decryption failure | Affected servers `NeedsConfig` | Banner "Master key does not match stored secrets." |
| Disk full | SQLite write error | Call recorder drops batches and counts drops. Configuration writes fail with `507`. | Banner with free space hint |
| Notification storm from an upstream | Debounce counter | Refresh at most every 500 ms for each server | None |
| URI conflict across servers | Routing table insert | First slug in sort order wins | Warning on both server pages |

---

## 11. Verification strategy

| Level | Scope | Method |
| --- | --- | --- |
| Unit | Name mapping, profile evaluation, `ProfileView` build, MRTR state bind and verify, container spec builder, env and secret resolution, Zod schemas | Vitest. Table-driven cases with boundary and invalid inputs. |
| Attach transport | Frame demux, line split, large messages, stream end | Vitest with recorded frame fixtures, plus an integration test with a real daemon |
| Dual-era downstream | Modern client and legacy client against the gateway: list, call, prompts, resources, notifications, MRTR | SDK `Client` in both modes against a gateway with the `echo-mcp` fixture upstreams |
| Upstream eras | Gateway against modern and legacy `echo-mcp` servers, stdio and HTTP | Integration tests in CI with Docker |
| Docker modes | `socket-proxy` and `dind` Compose stacks | CI job: start each stack, run the smoke suite, check orphan cleanup after a restart |
| Interoperability | External client | MCP Inspector `2.18.0` CLI mode against `/mcp` |
| UI | Wizard for each kind, profile editor, live dashboard updates | Playwright with the gateway and fixture servers |
| Accessibility | Main screens | Playwright with an axe-core check |
| Load smoke | 100 concurrent tool calls across 3 servers | Script. Check p95 overhead of the gateway below 20 ms and no lost calls. |

The `echo-mcp` fixture is a small MCP server in this repository. It uses the SDK, supports both eras, both transports, elicitation through MRTR, list changes on command, and slow or failing tools.

---

## 12. Delivery plan

### M0: Spikes

Each spike ends with a short written result in `docs/spikes/`.

1. Attach transport through the Tecnativa proxy, a direct socket, and `dind`.
2. SDK v2: `isLegacyRequest` routing, a legacy sessionful transport, and the cost of a per-request server with 500 tools.
3. MRTR pass-through with a wrapped `requestState` through the SDK APIs, for modern and legacy-session clients.
4. Client matrix: which era Claude Code, Cursor, VS Code, and the MCP Inspector use today, and the exact header configuration for each client.
5. `@types/dockerode` 4.0.2 against dockerode 5.0.1 for the APIs in use.

Exit: each spike has a pass result or a recorded design change.

### M1: Core

- Downstream: dual-era endpoint, token auth, profiles, tools, prompts, resources, completions, change notifications, MRTR for modern upstreams.
- Upstream: all four kinds, era detection, state machine, health checks, capability cache.
- Docker: `socket-proxy`, `socket`, `dind`, and `none` modes, container policy, reconciliation, logs, image pull progress.
- UI: shell, Dashboard, Topology, Servers, Server detail (without "Try tool"), Add server wizard (without snippet prefill), Clients, Profiles, Activity, Settings, first run.
- Data: SQLite, secrets, call records, retention, export and import.

Exit: acceptance criteria A1 to A8 pass in CI. A9 passes for modern upstreams.

### M2: Depth

- Upstream OAuth: authorization code with PKCE, Client ID Metadata Documents first, Dynamic Client Registration as fallback, pre-registered clients. `NeedsAuth` flow in the UI.
- Legacy upstream elicitation bridged to MRTR (A9 for all combinations).
- Tool alias, description override, and parameter presets.
- "Try tool" runner with a form generated from `inputSchema`.
- Snippet prefill in the wizard.
- Private registry credentials. Container CPU and memory statistics on server cards.
- Master key rotation.
- Prometheus `/metrics` endpoint (mcpx parity).

### M3: Reach

- OAuth 2.1 resource server and built-in authorization server for downstream clients (RFC 9728 metadata, CIMD).
- Tasks extension (`io.modelcontextprotocol/tasks`) with task handle routing.
- Resource subscription forwarding.

---

## 13. Risks and open decisions

### 13.1 Risks

| Risk | Effect | Mitigation |
| --- | --- | --- |
| Popular clients still use the legacy era | Legacy path carries most traffic | Sessionful legacy serving in M1. M0 spike 4 measures the actual mix. |
| Socket proxy breaks the attach hijack | Stdio containers fail in `socket-proxy` mode | M0 spike 1. Fallback to `socket` mode with a documented risk. |
| Docker API access is equal to host root | A gateway compromise takes the host | `socket-proxy` limits API sections. `dind` with Sysbox isolates containers. Container policy blocks privileged options. |
| SDK v2 changes between minor versions | Rework | Pin exact versions. Upgrade with the integration suite. |
| Clients that require OAuth (for example, remote connectors in some desktop apps) cannot use static tokens | These clients cannot connect before M3 | M3 adds the authorization server. M0 spike 4 confirms which clients need it. |
| Per-request server construction is slow with many tools | Higher latency | M0 spike 2. Use low-level handlers if needed. |
| Long prefixed tool names break LLM APIs with a 64-character limit | Some clients reject tools | Wizard warning. Alias in M2. Separator `-` saves one character. |
| Third-party MCP images contain malicious code | Data loss or exfiltration from mounts and network | Read-only mounts by default, "No network" option, no host environment, capability drop |

### 13.2 Open decisions

| Decision | Options | Recommendation |
| --- | --- | --- |
| Product name | Switchyard or another name | Choose before M1, because the name appears in labels, environment variables, and the image name. |
| Engine language | Node.js, Go, or Rust (section 7.0) | Go |
| Default Docker mode | Decided: `socket-proxy` | n/a |
| Downstream OAuth timing | M1 or M3 | M3, unless M0 spike 4 shows that a primary client needs OAuth. |
| UI framework | Decided: React | n/a |

---

## 14. References

MCP specification and SDK:

- Changelog `2026-07-28`: <https://modelcontextprotocol.io/specification/2026-07-28/changelog>
- Versioning and compatibility: <https://modelcontextprotocol.io/specification/2026-07-28/basic/versioning>
- Streamable HTTP: <https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http>
- Multi Round-Trip Requests: <https://modelcontextprotocol.io/specification/2026-07-28/basic/patterns/mrtr>
- Subscriptions: <https://modelcontextprotocol.io/specification/2026-07-28/basic/patterns/subscriptions>
- Tools (tool names, proxy guidance): <https://modelcontextprotocol.io/specification/2026-07-28/server/tools>
- Authorization: <https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization>
- TypeScript SDK: <https://github.com/modelcontextprotocol/typescript-sdk>
- MCP Inspector: <https://github.com/modelcontextprotocol/inspector>

Docker:

- Docker official image (dind): <https://hub.docker.com/_/docker>
- Engine API, container attach: <https://docs.docker.com/reference/api/engine/>
- Rootless mode tips: <https://docs.docker.com/engine/security/rootless/tips/>
- Tecnativa socket proxy: <https://github.com/Tecnativa/docker-socket-proxy>
- Sysbox: <https://github.com/nestybox/sysbox>
- Docker MCP Gateway: <https://github.com/docker/mcp-gateway>
- dockerode: <https://github.com/apocas/dockerode>

Source products:

- mcpx: <https://github.com/TheLunarCompany/lunar/tree/main/mcpx> (commit `193e070`)
- Dockhand: <https://dockhand.pro/#screenshots>, <https://github.com/Finsys/dockhand> (screenshots and stack list only)
