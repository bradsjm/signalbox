<div align="center">

<img src="docs/assets/hero.svg" alt="Signalbox MCP Gateway connecting AI apps through one /mcp URL to local and remote MCP servers" width="100%" />

# Signalbox

**One self-hosted URL for all your MCP servers, with a web UI to manage tools, permissions, and live traffic.**

[![CI](https://github.com/bradsjm/signalbox/actions/workflows/ci.yml/badge.svg)](https://github.com/bradsjm/signalbox/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/bradsjm/signalbox)](https://github.com/bradsjm/signalbox/releases)
[![License: MIT](https://img.shields.io/github/license/bradsjm/signalbox)](LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/bradsjm/signalbox)](go.mod)
[![Container Image](https://img.shields.io/badge/ghcr.io-bradsjm%2Fsignalbox-1F63E6)](https://github.com/bradsjm/signalbox/pkgs/container/signalbox)

</div>

---

## Table of contents

- [What Signalbox does](#what-signalbox-does)
- [Why use Signalbox](#why-use-signalbox)
- [Key features](#key-features)
- [How it works](#how-it-works)
- [Quick start and deployment](#quick-start-and-deployment)
  - [Option 1: Docker Compose with the host Docker socket (fastest)](#option-1-docker-compose-with-the-host-docker-socket-fastest)
  - [Option 2: Docker Compose with an isolated Docker daemon](#option-2-docker-compose-with-an-isolated-docker-daemon)
  - [Option 3: Remote MCP servers only (no Docker access)](#option-3-remote-mcp-servers-only-no-docker-access)
  - [First-run setup](#first-run-setup)
  - [Environment variables](#environment-variables)
- [Common use cases](#common-use-cases)
  - [Use case 1: Use stdio, npm, PyPI, or Docker servers in a URL-only client](#use-case-1-use-stdio-npm-pypi-or-docker-servers-in-a-url-only-client)
  - [Use case 2: Connect Claude Code, Cursor, VS Code, or Claude Desktop](#use-case-2-connect-claude-code-cursor-vs-code-or-claude-desktop)
  - [Use case 3: Limit which tools an app or agent can access](#use-case-3-limit-which-tools-an-app-or-agent-can-access)
  - [Use case 4: Monitor tool calls and troubleshoot errors](#use-case-4-monitor-tool-calls-and-troubleshoot-errors)
- [Security model](#security-model)
- [Building from source](#building-from-source)
- [Third-party acknowledgments](#third-party-acknowledgments)
- [License](#license)

---

## What Signalbox does

Model Context Protocol (MCP) lets AI apps and coding agents call external tools such as GitHub, databases, web browsers, or local files.

Without a gateway, you must configure every MCP server separately in each AI app. Many MCP servers also run as local command-line programs (`stdio` servers using `npx`, `uvx`, or `docker run`). Web apps, mobile apps, and many hosted agents only accept a remote URL and cannot run those local commands.

Signalbox runs as a single self-hosted container on your computer or home server. It starts your local MCP servers inside isolated Docker containers, connects to your remote MCP servers, and exposes every tool behind one standard URL: `/mcp`.

You manage everything from a built-in web interface. You do not need to write or edit JSON configuration files.

![Signalbox Dashboard](docs/assets/dashboard.png)

---

## Why use Signalbox

Signalbox solves two common problems for people who use MCP-compatible AI apps:

1. **Your client only supports URL-based MCP servers.**
   Many clients (including Claude Desktop custom connectors, web UIs, and hosted agents) connect only to an HTTP URL. Signalbox runs `stdio` Docker images, `npm` (`npx`) packages, and `PyPI` (`uvx`) packages in containers and serves them through `/mcp`. You do not need Node.js, Python, or MCP runtimes installed on each client device.

2. **You want one place to control and monitor your AI tools.**
   Instead of pasting API keys and server commands into Claude Code, Cursor, VS Code, and custom agents separately, you add each server once in Signalbox. Each client gets its own token and tool profile. The web UI shows live status, call counts, latency, errors, and full call logs.

---

## Key features

- **One `/mcp` endpoint for every client:** Aggregates tools, prompts, and resources from all connected servers. Tool names use a server prefix (for example, `github__list_issues`) to avoid name collisions.
- **Five server types:** Supports `Docker image (stdio)`, `Docker image (HTTP)`, `npm package` (`npx`), `PyPI package` (`uvx`), and `Remote server` (Streamable HTTP and legacy SSE).
- **Point-and-click setup wizard:** Paste an existing `docker run`, `npx`, `uvx` command, URL, or MCP JSON snippet into the `Add server` dialog. Signalbox fills the form fields and tests the connection before you save.
- **Per-client tokens and profiles:** Issue a separate bearer token for each app or agent. Assign a profile to choose which servers and tools that client can see.
- **Deferred tool loading:** Keep large tool catalogs out of your model's context window. Clients in deferred mode search and load tools on demand, while keeping selected pinned tools always visible.
- **Encrypted secrets vault and OAuth:** Store API keys and passwords encrypted in SQLite. Signalbox never returns secret values through the API. Remote servers that require OAuth sign-in are handled directly from the UI.
- **Modern and legacy MCP support:** Works with modern MCP (`2026-07-28`) and legacy MCP (`2025-11-25` and earlier). Bridges legacy servers to modern clients, and modern servers to legacy clients. Supports interactive input requests (elicitation) across eras.
- **Live dashboard, topology graph, and activity log:** Watch server health, CPU, memory, call rates, and p95 latency in real time. Stream individual tool calls over Server-Sent Events (SSE).
- **Built-in interactive tester:** Test tools, prompts, and resources directly from the web UI before connecting an AI client.
- **Portable configuration and telemetry:** Export or import your configuration from `Settings`. Expose Prometheus metrics and optional OpenTelemetry (OTLP) traces.

---

## How it works

```mermaid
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

Every client connects to Signalbox with a bearer token (or without a token if you turn off client authentication in `Settings`). Signalbox checks the client's profile, lists only the permitted tools, and forwards each tool call to the matching upstream server.

![Signalbox Topology](docs/assets/topology.png)

---

## Quick start and deployment

### Prerequisites

- Docker and Docker Compose (for Option 1 and Option 2).
- A reverse proxy with HTTPS (Caddy, Traefik, Nginx, or Cloudflare Tunnel) for remote access outside your local machine.

### Option 1: Docker Compose with the host Docker socket (fastest)

In this mode, Signalbox runs local MCP servers as sibling containers on your existing Docker daemon.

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

> **Security note:** Mounting `/var/run/docker.sock` gives the gateway permission to create containers on the host Docker daemon. If you want strict isolation from your host Docker daemon, use Option 2 instead.

### Option 2: Docker Compose with an isolated Docker daemon

In this mode, Signalbox runs MCP containers inside a private Docker-in-Docker (`dind`) sidecar container over TLS. Host paths and host containers are not visible to MCP servers.

1. Download [`deploy/compose.dind.yaml`](deploy/compose.dind.yaml) into an empty directory.
2. Start the stack:

   ```sh
   docker compose -f compose.dind.yaml up -d
   ```

3. Open `http://localhost:8080` in your browser.

### Option 3: Remote MCP servers only (no Docker access)

If you only want to aggregate and monitor remote HTTP or SSE MCP servers, run Signalbox without any Docker socket or `DOCKER_HOST`. Signalbox detects that Docker is unavailable and hides local container options in the UI.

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

### First-run setup

1. Open `http://localhost:8080` (or your configured `SIGNALBOX_PUBLIC_URL`).
2. Create your admin password on the setup screen.
   If you prefer to set the password automatically on first boot, pass `SIGNALBOX_ADMIN_PASSWORD` in your environment.
3. Sign in to reach the `Dashboard`.

Signalbox binds to `127.0.0.1:8080` by default in the supplied Compose files. To expose Signalbox on another hostname or over HTTPS, set `SIGNALBOX_PUBLIC_URL` to your external URL (for example, `https://mcp.example.com`). The built-in `Host` header check uses this value to accept requests.

### Environment variables

All servers, clients, profiles, and secrets are stored in SQLite inside `SIGNALBOX_DATA_DIR`. Only startup settings use environment variables:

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

---

## Common use cases

### Use case 1: Use stdio, npm, PyPI, or Docker servers in a URL-only client

Many MCP guides give you an `npx`, `uvx`, or `docker run` command that a URL-only client cannot execute. You can paste that command directly into Signalbox.

1. Open `Servers` in the sidebar and click `Add server`.
2. Paste an `npx`, `uvx`, or `docker run` command, a URL, or an MCP JSON snippet into the top box. You can also select one of the five source cards.

![Add server wizard](docs/assets/add-server-wizard.png)

3. Click `Next` to review the extracted package or image, arguments, and environment variables.
4. For any API key or token, select an existing secret or create a new encrypted secret directly in the field.
5. In `Identity and access`, set the server name and short slug (the slug prefixes all tools from this server).
6. In `Test and create`, click `Test connection`. Signalbox starts a temporary container, lists the discovered tools, and confirms the server responds.
7. Click `Create server`. The server is now reachable through your `/mcp` URL.

### Use case 2: Connect Claude Code, Cursor, VS Code, or Claude Desktop

1. Open `Clients` in the sidebar and click `New client`.
2. Enter a name (for example, `Claude Desktop` or `Cursor`) and choose a profile.
3. Click `Create client`. Signalbox displays the bearer token one time.
4. Open the `Connect` tab for that client and select your app:
   - **Claude Code (CLI):** Copy and run the `claude mcp add` command.
   - **Claude Code (`.mcp.json`), Cursor, or VS Code:** Copy the ready-to-paste JSON snippet.
   - **Claude Desktop:** Follow the custom connector steps with your `/mcp` URL and `Authorization: Bearer <token>` header.
   - **Generic HTTP client:** Copy the `/mcp` URL and `Authorization` header.

![Clients page](docs/assets/clients.png)

### Use case 3: Limit which tools an app or agent can access

You do not have to expose every tool to every AI app.

1. Open `Profiles` in the sidebar and click `New profile`.
2. Add rules to allow or block specific servers, individual tools, or tool name patterns.
3. Choose whether the profile includes built-in Signalbox management tools (`Off`, `Read`, `Operate`, or `Manage`).
4. Assign the profile to one or more clients on the `Clients` page.
5. If a client has many tools, set its exposure mode to `Deferred`. Pin only the tools it uses on every turn.

Each client sees only the tools permitted by its profile. Any attempt to call a blocked tool fails and appears as `Denied` in `Activity`.

### Use case 4: Monitor tool calls and troubleshoot errors

- Use **`Dashboard`** to see server health, attention alerts (such as expired OAuth sign-ins), and error rates. It also shows p95 latency and container CPU and memory use.
- Use **`Topology`** to inspect live traffic between clients and servers and see which calls are in flight or failing.
- Use **`Activity`** to search tool calls by client, server, tool name, or outcome, and inspect request timing and error details.

![Activity log](docs/assets/activity.png)

---

## Security model

- **Encrypted secrets:** Secret values are encrypted at rest with a 32-byte master key. Signalbox reads `SIGNALBOX_MASTER_KEY` or generates `master.key` in `/data`. The admin API never returns secret values.
- **Hashed client tokens:** Signalbox stores only SHA-256 hashes of client bearer tokens. Tokens can be rotated or revoked individually without affecting other clients.
- **Hardened server containers:** Local MCP server containers run with strict container policies and an install label. On startup, Signalbox cleans up orphaned containers from previous runs, and on shutdown (`SIGTERM`) it stops the containers it started.
- **Minimal runtime image:** The published container image holds one static Go binary with the embedded web UI. It runs as a non-root user (`UID 65532`) on Google Distroless without a shell.
- **Host and origin protection:** Signalbox checks the HTTP `Host` header against `SIGNALBOX_PUBLIC_URL` and any extra allowed hosts in `Settings`. It also blocks cross-origin requests.

---

## Building from source

### Prerequisites

- Go (version listed in [`go.mod`](go.mod))
- [Bun](https://bun.sh) (for the web UI)
- Docker (optional, for running local MCP server containers)

### Build and run

```sh
# Download Go modules and web dependencies
go mod download
cd web && bun install --frozen-lockfile && bun run build && cd ..

# Build the single binary (embeds web/dist/app)
go build -o signalbox ./cmd/signalbox

# Run locally
SIGNALBOX_DATA_DIR=./data ./signalbox serve
```

To run the full local validation suite (Go formatting, `go vet`, Go tests, OpenAPI and client generation drift checks, Biome lint, Vitest, and binary build):

```sh
scripts/check.sh
```

---

## Third-party acknowledgments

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

### Runtime and packaging

| Project | Role |
| --- | --- |
| [Bun](https://bun.sh) | JavaScript runtime and package manager for the web UI build |
| [Google Distroless](https://github.com/GoogleContainerTools/distroless) | Minimal non-root container base image |

---

## License

Signalbox is released under the [MIT License](LICENSE).
