<a id="readme-top"></a>

<div align="center">

# Signalbox

**One self-hosted URL for all your MCP servers.**

Signalbox is a self-hosted MCP gateway for people who use AI apps and coding agents.
Add each server once in the web UI, then point every client at one `/mcp` URL.

[![CI](https://github.com/bradsjm/signalbox/actions/workflows/ci.yml/badge.svg)](https://github.com/bradsjm/signalbox/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/bradsjm/signalbox?color=1F63E6)](https://github.com/bradsjm/signalbox/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-1F63E6)](LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/bradsjm/signalbox?color=1F63E6)](go.mod)
[![Container Image](https://img.shields.io/badge/ghcr.io-bradsjm%2Fsignalbox-1F63E6)](https://github.com/bradsjm/signalbox/pkgs/container/signalbox)

[Quick Start](#quick-start) · [Features](#key-features) · [How It Works](#how-it-works) ·
[Examples](#what-this-looks-like) · [Use Cases](#common-use-cases) · [Security](#security-model) ·
[Build from Source](#building-from-source)

</div>

<img src="docs/assets/hero.svg" alt="Signalbox MCP Gateway connecting AI apps through one /mcp URL to local and remote MCP servers" width="100%" />

> [!NOTE]
> Signalbox runs as a single container with an embedded web UI.
> Your servers, clients, and secrets stay in a local SQLite database inside the data volume.

---

## Quick Start

You need Docker and Docker Compose. For access outside your local machine, put an
HTTPS reverse proxy (Caddy, Traefik, Nginx, or Cloudflare Tunnel) in front of Signalbox.

### Option 1: Docker Compose with the Host Docker Socket

This is the fastest option. Signalbox runs local MCP servers as sibling containers
on your existing Docker daemon.

1. Download [`deploy/compose.socket.yaml`](deploy/compose.socket.yaml) into an empty directory.
2. Find the numeric group ID of your host Docker socket:

   ```sh
   docker run --rm -v /var/run/docker.sock:/s busybox stat -c %g /s
   ```

3. Start Signalbox with that group ID:

   ```sh
   DOCKER_GID=<group-id> docker compose -f compose.socket.yaml up -d
   ```

4. Open `http://localhost:8080` in your browser.

> [!WARNING]
> Mounting `/var/run/docker.sock` gives the gateway permission to create containers on the
> host Docker daemon. Socket access is equal to root on the host.
> For strict isolation from your host Docker daemon, use Option 2 instead.

<details>
<summary><b>Option 2: Isolated Docker daemon (Docker-in-Docker)</b></summary>

Signalbox runs MCP containers inside a private Docker-in-Docker (`dind`) sidecar
container over TLS. Host paths and host containers are not visible to MCP servers.

1. Download [`deploy/compose.dind.yaml`](deploy/compose.dind.yaml) into an empty directory.
2. Start the stack:

   ```sh
   docker compose -f compose.dind.yaml up -d
   ```

3. Open `http://localhost:8080` in your browser.

</details>

<details>
<summary><b>Option 3: Remote MCP servers only (no Docker access)</b></summary>

Run Signalbox without any Docker socket or `DOCKER_HOST` if you only want to
aggregate and monitor remote HTTP or SSE MCP servers. Signalbox detects that Docker
is unavailable and hides local container options in the UI.

```sh
docker run -d \
  --name signalbox \
  --init \
  --restart unless-stopped \
  --stop-grace-period 50s \
  -p 127.0.0.1:8080:8080 \
  -e SIGNALBOX_PUBLIC_URL=http://localhost:8080 \
  -v signalbox-data:/data \
  ghcr.io/bradsjm/signalbox:latest
```

</details>

### First-Run Setup

1. Open `http://localhost:8080` (or your configured `SIGNALBOX_PUBLIC_URL`).
2. Create your admin password on the setup screen.
   To set the password automatically on first boot, pass `SIGNALBOX_ADMIN_PASSWORD` in your environment.
3. Sign in to reach the `Dashboard`.

The supplied Compose files bind Signalbox to `127.0.0.1:8080`.
To expose Signalbox on another hostname or over HTTPS, set `SIGNALBOX_PUBLIC_URL` to
your external URL (for example, `https://mcp.example.com`).
The built-in `Host` header check uses this value to accept requests.

The Compose files default to `ghcr.io/bradsjm/signalbox:latest`, which tracks `main`
and rebuilds weekly. To pin a release, set `SIGNALBOX_IMAGE` to a full version such as
`ghcr.io/bradsjm/signalbox:0.5.0`. Use `0.5` instead of `0.5.0` to follow patch releases
in that series.

<details>
<summary><b>Environment variables</b></summary>

All servers, clients, profiles, and secrets are stored in SQLite inside
`SIGNALBOX_DATA_DIR`. Only startup settings use environment variables:

| Variable | Default | Purpose |
| --- | --- | --- |
| `SIGNALBOX_PUBLIC_URL` | `http://localhost:8080` | External URL used for `Host` header checks and generated client setup snippets |
| `SIGNALBOX_PORT` | `8080` | Port that Signalbox listens on inside the container |
| `SIGNALBOX_DATA_DIR` | `/data` | Directory for the SQLite database and generated `master.key` |
| `SIGNALBOX_MASTER_KEY` | Auto-generated | Optional base64-encoded 32-byte key for encrypting secrets |
| `SIGNALBOX_ADMIN_PASSWORD` | Not set | Optional initial admin password. When unset, the web UI shows a setup page. |
| `SIGNALBOX_LOG_LEVEL` | `info` | Log verbosity: `debug`, `info`, `warn`, or `error` |
| `DOCKER_HOST` | Not set | Docker daemon address (for example, `tcp://dind:2376`). Uses `/var/run/docker.sock` when present. |
| `DOCKER_TLS_VERIFY` | Not set | Set to `1` to require TLS when connecting to `DOCKER_HOST` |
| `DOCKER_CERT_PATH` | Not set | Directory containing TLS certificates for `DOCKER_HOST` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Not set | Enables OpenTelemetry trace export to an OTLP collector |

</details>

---

## Key Features

- 🔌 **One `/mcp` endpoint:** Aggregates tools, prompts, and resources from all servers.
  Prefixes tool names by server (for example, `github__list_issues`) to avoid collisions.
- 🐳 **Five server types:** Docker image (stdio), Docker image (HTTP), npm package
  (`npx`), PyPI package (`uvx`), and remote server (Streamable HTTP and legacy SSE).
- 🪄 **Point-and-click wizard:** Paste a `docker run`, `npx`, `uvx`, URL, or MCP JSON
  snippet into `Add server`. Signalbox fills the form and tests the connection before you save.
- 🔑 **Per-client tokens and profiles:** Gives each app or agent its own bearer token.
  Profiles choose which servers and tools that client can see.
- 🪶 **Deferred tool loading:** Keeps large tool catalogs out of the model context window.
  Clients search and load tools on demand and pin tools they use on every turn.
- 🔐 **Encrypted vault and OAuth:** Stores API keys and passwords encrypted in SQLite and
  never returns secret values through the API. Handles remote OAuth sign-in in the UI.
- 🔄 **Modern and legacy MCP:** Bridges modern MCP (`2026-07-28`) and legacy MCP
  (`2025-11-25` and earlier) in both directions, with elicitation across eras.
- 📊 **Live operations:** Dashboard, topology graph, activity log, and built-in tester,
  with configuration export and import, Prometheus metrics, and optional OTLP traces.

---

## Why Use Signalbox

**Your client accepts only a URL.**
Many clients, such as Claude Desktop custom connectors, web UIs, and hosted agents, connect
only to an HTTP URL. Signalbox runs stdio, `npx`, and `uvx` servers in containers and serves
them through `/mcp`. You do not need Node.js, Python, or MCP runtimes on each client device.

**You want one control point for your AI tools.**
Without Signalbox, you paste API keys and server commands into Claude Code, Cursor, VS Code,
and custom agents separately. With Signalbox, you add each server once, give each client its
own token and profile, and watch live status, call counts, latency, errors, and full call
logs in one web UI. You do not need to write or edit JSON configuration files.

---

## How It Works

```mermaid
%%{init: {'theme': 'base', 'themeVariables': { 'primaryColor': '#EAF1FE', 'primaryBorderColor': '#1F63E6', 'primaryTextColor': '#141518', 'lineColor': '#1F63E6', 'secondaryColor': '#EEF6F0', 'tertiaryColor': '#F5F6F8'}}}%%
flowchart LR
  subgraph Clients["AI apps and agents"]
    CC["Claude Code"]
    CD["Claude Desktop"]
    CU["Cursor and VS Code"]
    WEB["Web and custom agents"]
  end

  subgraph SB["Signalbox (one container, port 8080)"]
    GW["MCP endpoint (/mcp)<br/>Auth, profiles, routing"]
    UI["Web UI and Admin API"]
    DB[("SQLite database<br/>and encrypted secrets")]
  end

  subgraph Local["Managed Docker containers"]
    S1["Docker image (stdio)"]
    S2["Docker image (HTTP)"]
    S3["npm (npx) and PyPI (uvx)"]
  end

  Remote["Remote MCP servers<br/>(HTTP, SSE, OAuth)"]

  CC & CD & CU & WEB -- "HTTPS /mcp + Bearer token" --> GW
  UI --- GW
  GW --- DB
  GW -- "Docker attach (stdio)" --> S1
  GW -- "HTTP" --> S2
  GW -- "Docker attach (stdio)" --> S3
  GW -- "HTTPS" --> Remote
```

Every client connects to Signalbox with a bearer token (or without a token if you turn off
client authentication in `Settings`). Signalbox checks the client's profile, lists only the
permitted tools, and forwards each tool call to the matching upstream server.

![Signalbox live topology graph showing traffic between clients and MCP servers](docs/assets/topology.png)

Topology shows live traffic between clients and servers.
It marks calls that are in flight or failing.

---

## What This Looks Like

### A Live Dashboard for Every Server

![Signalbox dashboard showing server health, latency, and resource use](docs/assets/dashboard.png)

The dashboard names the cause of each alert and shows error rates, p95 latency, and
container CPU and memory use for every server.

### One Token and Profile per Client

<table>
<tr>
<th align="left">Without Signalbox</th>
<th align="left">With Signalbox</th>
</tr>
<tr>
<td valign="top">

> Paste the same `npx` command and API key into Claude Code, Cursor, and VS Code.

> Rotate a key or fix a command in each app separately.

<em>The URL, token, and tool list differ in every app.</em>

</td>
<td valign="top">

> Add the server once in Signalbox.

> Give each app its own token and profile. The client sees only its permitted tools.

<em>Rotate one token or change one profile rule in one place. The `/mcp` URL never changes.</em>

</td>
</tr>
</table>

### Connect a Client with One Command

```bash
claude mcp add --transport http signalbox https://mcp.example.com/mcp \
  --header "Authorization: Bearer <YOUR_TOKEN>"
```

Signalbox generates this command on the client `Connect` tab, with your endpoint URL and token.

---

## Common Use Cases

### Add a Local Server with the Wizard

Many MCP guides give you an `npx`, `uvx`, or `docker run` command that a URL-only client
cannot execute. Paste that command into Signalbox instead.

1. Open `Servers` in the sidebar and click `Add server`.
2. Paste an `npx`, `uvx`, or `docker run` command, a URL, or an MCP JSON snippet into the
   top box. You can also select one of the five source cards.

   ![Add server wizard with a paste field and five source cards](docs/assets/add-server-wizard.png)

3. Click `Next`. Review the extracted package or image, arguments, and environment variables.
4. For any API key or token, select an existing secret or create a new encrypted secret
   directly in the field.
5. In `Identity and access`, set the server name and short slug.
   The slug prefixes all tools from this server.
6. In `Test and create`, click `Test connection`.
   Signalbox starts a temporary container, lists the discovered tools, and confirms the server responds.
7. Click `Create server`. The server is now reachable through your `/mcp` URL.

### Connect Your AI App

1. Open `Clients` in the sidebar and click `New client`.
2. Enter a name (for example, `Claude Desktop` or `Cursor`) and choose a profile.
3. Click `Create client`. Signalbox displays the bearer token one time.
4. Open the `Connect` tab for that client and select your app:
   - **Claude Code (CLI):** Copy and run the `claude mcp add` command.
   - **Claude Code (`.mcp.json`), Cursor, or VS Code:** Copy the ready-to-paste JSON snippet.
   - **Claude Desktop:** Follow the custom connector steps with your `/mcp` URL and
     `Authorization: Bearer <token>` header.
   - **Generic HTTP client:** Copy the `/mcp` URL and `Authorization` header.

![Signalbox clients page with per-client tokens and connect snippets](docs/assets/clients.png)

### Limit Tools for Each Client

You do not have to expose every tool to every AI app.

1. Open `Profiles` in the sidebar and click `New profile`.
2. Add rules to allow or block specific servers, individual tools, or tool name patterns.
3. Choose whether the profile includes built-in Signalbox management tools
   (`Off`, `Read`, `Operate`, or `Manage`).
4. Assign the profile to one or more clients on the `Clients` page.
5. If a client has many tools, set its exposure mode to `Deferred`.
   Pin only the tools it uses on every turn.

Each client sees only the tools permitted by its profile.
Any attempt to call a blocked tool fails and appears as `Denied` in `Activity`.

### Monitor Calls and Fix Errors

- Use **`Dashboard`** to see server health, attention alerts (such as expired OAuth
  sign-ins), and error rates. It also shows p95 latency and container CPU and memory use.
- Use **`Topology`** to inspect live traffic between clients and servers and see which
  calls are in flight or failing.
- Use **`Activity`** to search tool calls by client, server, tool name, or outcome, and
  inspect request timing and error details.

![Signalbox activity log with searchable tool calls and outcomes](docs/assets/activity.png)

---

## Security Model

- **Encrypted secrets:** Secret values are encrypted at rest with a 32-byte master key.
  Signalbox reads `SIGNALBOX_MASTER_KEY` or generates `master.key` in `/data`.
  The admin API never returns secret values.
- **Hashed client tokens:** Signalbox stores only SHA-256 hashes of client bearer tokens.
  Tokens can be rotated or revoked individually without affecting other clients.
- **Hardened server containers:** Local MCP server containers run with strict container
  policies and an install label. On startup, Signalbox cleans up orphaned containers from
  previous runs, and on shutdown (`SIGTERM`) it stops the containers it started.
- **Minimal runtime image:** The published container image holds one static Go binary with
  the embedded web UI. It runs as a non-root user (`UID 65532`) on Google Distroless
  without a shell.
- **Host and origin protection:** Signalbox checks the HTTP `Host` header against
  `SIGNALBOX_PUBLIC_URL` and any extra allowed hosts in `Settings`.
  It also blocks cross-origin requests.

---

## Building from Source

### Prerequisites

- Go (version listed in [`go.mod`](go.mod))
- [Bun](https://bun.sh) (for the web UI)
- Docker (optional, for running local MCP server containers)

### Build and Run

```sh
# Download Go modules and web dependencies
go mod download
cd web && bun install --frozen-lockfile && bun run build && cd ..

# Build the single binary (embeds web/dist/app)
go build -o signalbox ./cmd/signalbox

# Run locally
SIGNALBOX_DATA_DIR=./data ./signalbox serve
```

To run the full local validation suite (Go formatting, `go vet`, Go tests, OpenAPI and
client generation drift checks, Biome lint, Vitest, and binary build):

```sh
scripts/check.sh
```

<details>
<summary><b>Repository layout</b></summary>

```text
cmd/signalbox/        Entry point and serve, healthcheck, and openapi subcommands
internal/httpserver/  Mux, Host check, cross-origin protection, embedded UI, health
internal/gateway/     Era router, downstream MCP handlers, profile servers, MRTR
internal/upstream/    One supervisor per server: dial, state machine, capability cache
internal/docker/      Docker client, container spec, attach transport, reconciler, log rings
internal/policy/      Client token auth, profile rules, BuildProfileView
internal/telemetry/   Event bus, live state, call recorder
internal/tracing/     Optional OpenTelemetry trace export (OTEL_* variables), MCP span attributes
internal/api/         Huma operations, API types, SSE streams
internal/store/       SQLite, goose migrations, sqlc queries, secrets vault
internal/lookup/      Registry lookups (npm, PyPI, Docker Hub, OCI tags) for wizard suggestions
web/                  React SPA; web/embed.go embeds web/dist/app into the binary
test/fixtures/        Echo MCP test server for both eras, stdio and HTTP
test/acceptance/      Compose stack suite (build tag `acceptance`)
deploy/               Dockerfile and Compose files for the socket and dind modes
```

</details>

<details>
<summary><b>Third-Party Acknowledgments</b></summary>

Signalbox builds on open-source projects from the Go, TypeScript, and Docker ecosystems.

### Gateway (Go)

| Library | Role |
| --- | --- |
| [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) | Official Model Context Protocol server and client SDK for Go |
| [Moby / Docker Engine Client](https://github.com/moby/moby) | Container lifecycle management and stdio stream attachment |
| [Huma v2](https://github.com/danielgtaylor/huma) | Typed HTTP admin API and OpenAPI 3.1 schema generation |
| [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) | Pure-Go SQLite database driver without cgo |
| [Goose](https://github.com/pressly/goose) and [sqlc](https://github.com/sqlc-dev/sqlc) | Database schema migrations and type-safe SQL code generation |
| [Prometheus Go Client](https://github.com/prometheus/client_golang) and [OpenTelemetry Go](https://github.com/open-telemetry/opentelemetry-go) | Metrics and optional OTLP distributed tracing |
| [mvdan/sh](https://github.com/mvdan/sh) and [distribution/reference](https://github.com/distribution/reference) | Shell snippet parsing and OCI image reference parsing |
| [oklog/ulid](https://github.com/oklog/ulid) and [yosida95/uritemplate](https://github.com/yosida95/uritemplate) | Sortable IDs and URI templates |
| [google/jsonschema-go](https://github.com/google/jsonschema-go) | JSON Schema validation |

### Web UI (TypeScript and React)

| Library | Role |
| --- | --- |
| [React](https://react.dev), [Vite](https://vite.dev), and [Tailwind CSS](https://tailwindcss.com) | Application runtime, bundler, and styling |
| [TanStack](https://tanstack.com) (`Router`, `Query`, `Form`, `Table`, `Virtual`) | Routing, server state caching, forms, and virtualized tables |
| [Base UI](https://base-ui.com) and [shadcn/ui](https://ui.shadcn.com) | Accessible headless primitives and UI components |
| [React Flow](https://reactflow.dev) and [Recharts](https://recharts.org) | Live topology graph and dashboard charts |
| [Orval](https://orval.dev) and [Zod](https://zod.dev) | OpenAPI TypeScript client generation and runtime schema validation |
| [Shiki](https://shiki.style), [Lucide](https://lucide.dev), and [Sonner](https://sonner.emilkowal.ski) | Code highlighting, icons, and notifications |
| [react-resizable-panels](https://github.com/bvaughn/react-resizable-panels), [ansi_up](https://github.com/drudru/ansi_up), and [Fontsource](https://fontsource.org) | Split layouts, terminal log formatting, and bundled fonts |
| [Biome](https://biomejs.dev), [Vitest](https://vitest.dev), and [Playwright](https://playwright.dev) | Linting, unit testing, and end-to-end browser verification |

### Runtime and Packaging

| Project | Role |
| --- | --- |
| [Bun](https://bun.sh) | JavaScript runtime and package manager for the web UI build |
| [Google Distroless](https://github.com/GoogleContainerTools/distroless) | Minimal non-root container base image |

</details>

---

## License

Signalbox is released under the [MIT License](LICENSE).

<div align="center">

[↑ Back to Top](#readme-top)

</div>
