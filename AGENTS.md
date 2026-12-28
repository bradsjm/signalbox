# AGENTS.md

## Project overview

Signalbox is a self-hosted MCP (Model Context Protocol) aggregation gateway. One Go binary exposes one MCP endpoint, `/mcp`. It connects to many upstream MCP servers, aggregates their tools, prompts, and resources, and starts local MCP servers as Docker containers. An embedded React web UI configures everything and shows live usage.

- **Design source of truth:** `docs/TDS.md` (Technical Design Specification). Read the relevant section before you change behavior. Acceptance criteria A1 to A9 are in TDS section 2.3.
- **Visual system:** `DESIGN.md` holds the tokens, the themes, and the look of each component. For a visual decision, it wins over TDS section 6.2. Read it before you change UI styles.
- **Browser support:** current stable Chrome, Edge, Firefox, and Safari (desktop and mobile). Use any feature that they support. Do not add polyfills, prefixes, or fallbacks for older browsers. `DESIGN.md` section "Platform" holds the full policy.
- **Terms:** "upstream" is an MCP server the gateway connects to. "Downstream" is an MCP client that connects to the gateway. "Modern" is MCP `2026-07-28`. "Legacy" is MCP `2025-11-25` and earlier (with the `initialize` handshake). MRTR is the modern elicitation flow (TDS 5.2).
- **Gateway:** Go (module `signalbox`), `modelcontextprotocol/go-sdk`, `moby/moby/client`, Huma v2 (admin API and OpenAPI 3.1), `modernc.org/sqlite` (no cgo), goose migrations, sqlc queries.
- **Web UI:** `web/`, Bun, React 19, Vite, TanStack Router/Query/Form/Table, Tailwind 4, shadcn/Radix, Orval-generated client and Zod schemas, Biome, Vitest, Playwright.
- `spikes/` and `docs/spikes/` hold M0 experiments. They are not part of the product. Do not change them.

## Repository layout

```text
cmd/signalbox/        main.go: wiring and shutdown; subcommands serve, healthcheck, openapi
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
test/fixtures/        echo-mcp test MCP server (both eras, stdio and HTTP)
test/acceptance/      Compose stack suite (build tag `acceptance`)
test/load/            Load smoke tool
scripts/              check.sh, e2e.sh, acceptance.sh
deploy/               Dockerfile, compose.socket.yaml, compose.dind.yaml
```

**Package imports must stay acyclic** (TDS section 8):

| Package | May import |
| --- | --- |
| `store`, `docker`, `lookup`, `tracing` | no internal package |
| `telemetry`, `policy` | `store` |
| `upstream` | `store`, `docker`, `telemetry`, `tracing` |
| `gateway` | `policy`, `upstream`, `telemetry`, `tracing` |
| `api` | all of the above |
| `httpserver` | `gateway`, `api` |

## Setup

Requirements: Go (version in `go.mod`), Bun, Docker with Compose. The e2e and acceptance scripts also need `jq` and `curl`.

```sh
go mod download
cd web && bun install --frozen-lockfile
```

Use `bun` for all web package work. Do not use npm, pnpm, or yarn.

## Development workflow

- Run the gateway on the host (default port 8080):

  ```sh
  SIGNALBOX_DATA_DIR=./data SIGNALBOX_ADMIN_PASSWORD=<password> go run ./cmd/signalbox serve
  ```

  `/data`, `*.db*`, and the `signalbox` binary are gitignored. Without `DOCKER_HOST` and without a local socket, the Docker mode is `none`, and only remote servers work.
- Run the UI dev server with hot reload: `cd web && bun run dev`. Vite proxies `/api` and `/mcp` to `http://localhost:8080`.
- Run the UI without a gateway (mock mode, for UI refinement): `cd web && bun run dev:mock`. `src/mock/` replaces `fetch` for `/api/v1` with an in-browser gateway: a typical install with seven servers, simulated live traffic and logs, and in-memory changes that a reload resets. `src/main.tsx` loads it only in the `mock` Vite mode, so production builds do not contain it. When you add or change an API operation, update the route in `src/mock/install.ts` and the data in `src/mock/db.ts`.
- The binary embeds `web/dist/app`. After UI changes, run `cd web && bun run build` before you build or run the Go binary, or the binary serves an old UI.

Environment variables (TDS 9.4):

| Variable | Default | Use |
| --- | --- | --- |
| `SIGNALBOX_PUBLIC_URL` | `http://localhost:8080` | Origin and Host allow list, snippet links |
| `SIGNALBOX_PORT` | `8080` | Listen port |
| `SIGNALBOX_DATA_DIR` | `/data` | Database and `master.key` |
| `SIGNALBOX_MASTER_KEY` | not set | Secret encryption key (base64, 32 bytes) |
| `SIGNALBOX_ADMIN_PASSWORD` | not set | First-run admin password; without it the UI shows the setup page |
| `SIGNALBOX_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `DOCKER_HOST`, `DOCKER_TLS_VERIFY`, `DOCKER_CERT_PATH` | not set | Docker connection |
| `OTEL_EXPORTER_OTLP_ENDPOINT` (or `..._TRACES_ENDPOINT`) | not set | Turns on OTLP trace export (TDS 5.6.5); other standard `OTEL_*` variables apply |

All other settings live in the database and the UI.

## Code generation

Generated files are committed. Never edit them by hand. Regenerate them after you change their source.

| Change | Command | Output |
| --- | --- | --- |
| SQL in `internal/store/queries/` or `internal/store/migrations/` | `go tool sqlc generate` | `internal/store/db/` |
| Go API types or Huma operations in `internal/api/` | `cd web && bun run gen` | `web/openapi.json`, `web/src/api/gen/` |
| Files in `web/src/routes/` | `cd web && bun run build` (router Vite plugin) | `web/src/routeTree.gen.ts` |

- Schema changes need a new goose migration file (`000NN_<name>.sql`). Do not edit an existing migration.
- Orval excludes the SSE operations `stream-live`, `stream-server-logs`, and `test-server`. `web/src/live/sse.ts` reads them.
- `scripts/check.sh` fails when generation changes a committed file.

## Testing

Run all local checks before you commit:

```sh
scripts/check.sh
```

It runs `gofmt -l`, `go vet ./...`, `go test ./... -count=1`, then in `web/`: `bun run gen`, `lint`, `test`, `build`, then the generated-file drift check, then a binary build.

Focused commands:

- One Go package: `go test ./internal/policy/ -count=1`
- One Go test: `go test ./internal/gateway/ -run 'TestName$' -count=1 -v`
- Go integration tests with a real Docker engine (build tag `integration`): `scripts/integration.sh`. Run a subset: `scripts/integration.sh ./internal/docker/ -run TestIntegrationDockerModes -v`. The script runs `go test` in a `golang` container (version from `go.mod`) with the Docker socket mounted. Do not run `go test -tags integration` on the host: the tests skip without `SIGNALBOX_IT=1`, and when the host cannot route to Docker bridge networks (OrbStack Linux machine, Docker Desktop) the container-http tests time out.
- Web unit tests (Vitest, files `web/src/**/*.test.ts`): `cd web && bun run test`, one file: `bunx vitest run src/lib/format.test.ts`
- Web type check: `cd web && bun run typecheck`
- Playwright e2e against a real gateway binary: `scripts/e2e.sh`. Run one spec: `E2E_ARGS="a6-profiles.spec.ts" scripts/e2e.sh`. The specs depend on each other's data and run in the fixed order in `web/playwright.config.ts`. Run `cd web && bunx playwright install chromium` once, or set `E2E_CHROMIUM` to a system Chromium.
- Full acceptance (A1 to A9, Inspector, load, shutdown) against a Compose stack: `scripts/acceptance.sh socket` or `scripts/acceptance.sh dind`. Set `SB_ACC_HOST` if `host.internal` does not reach published ports.

Test conventions:

- Go tests sit next to the code as `*_test.go`. Use table-driven cases with boundary and invalid inputs. The MRTR state decoder has fuzz tests (`testing.F`).
- Tests that need a Docker daemon use the `integration` tag and skip without `SIGNALBOX_IT=1`.
- Tests that need fixture MCP servers use `test/fixtures/echo-mcp` (both eras, both transports, MRTR, slow and failing tools).
- The e2e and acceptance scripts remove only the Docker objects with their own install label (`dev.signalbox.install=<id>`). Keep that rule in new scripts: never remove unrelated containers.
- Playwright has no retries. A flaky test is a defect to fix.

## Code style

Go:

- `gofmt` formatting; `go vet` must pass.
- Each package has a package comment that states what it owns. Each declaration has a comment that starts with a summary sentence.
- Use `log/slog` JSON logs. Use the standard library (`net/http` routing, `embed`, `crypto/*`) before you add a dependency.
- Admin API types and validation live in Go types for Huma. The OpenAPI document comes from them.

Web (`web/`):

- Biome: 2-space indent, 100-column lines, recommended rules, organized imports. Check with `bun run lint`; fix with `bunx biome check --write .`.
- Biome ignores `src/api/gen`, `src/routeTree.gen.ts`, `src/components/ui` (copied shadcn components), and `dist`.
- Put routes in `src/routes/` (TanStack file routes), screens in `src/features/<area>/`, shared widgets in `src/components/`, live SSE code in `src/live/`, API helpers in `src/api/`, and the mock gateway in `src/mock/`.
- Build components on Base UI (`@base-ui/react`), not Radix. Use the `render` prop to change the rendered element. Do not use `asChild`.
- Style component states with the custom variants in `src/styles.css`, for example `data-open:`, `data-checked:`, and `data-disabled:`. Do not use `data-[state=open]:`.
- Use the design tokens in `src/styles.css`. Each themed token is a `light-dark()` pair, so do not add `dark:` classes or raw palette colors such as `gray-900`.
- Call the API through the generated hooks; they route requests through `src/api/fetcher.ts` (`apiFetch`).
- Write JSDoc comments on declarations and config properties, as the existing files do.
- The UI never asks the user to edit JSON (TDS 6). Use forms, wizards, and editors.

## Build and deployment

- Binary: `cd web && bun run build && cd .. && go build -o signalbox ./cmd/signalbox`
- Image: `docker build -f deploy/Dockerfile -t signalbox:dev .` (multi-stage: Bun web build, static Go build with `CGO_ENABLED=0`, distroless `nonroot` runtime). The binary checks its own health with `signalbox healthcheck`.
- OpenAPI document only: `go run ./cmd/signalbox openapi`
- Docker modes (TDS 4.2): `socket` (mounted unix socket), `tcp` (`DOCKER_HOST=tcp://...` without TLS), `dind` (TCP with TLS to a sidecar daemon), and `none` (no socket and no `DOCKER_HOST`; remote servers only).
- Compose files: `deploy/compose.socket.yaml` (host socket mounted into the gateway; needs `DOCKER_GID`, the group ID of the socket) and `deploy/compose.dind.yaml` (private Docker daemon over TLS). Both read `SIGNALBOX_IMAGE`, `SIGNALBOX_HOST_PORT`, and `SIGNALBOX_PUBLIC_URL`.
- Base images are pinned by digest. Keep them pinned when you change a version.
- CI (`.github/workflows/ci.yml`) runs `scripts/check.sh`, `go test -race ./...`, and native image builds for `linux/amd64` and `linux/arm64` on pushes to `main` and on pull requests. The required `gate` job passes only if the checks and both builds succeed.
- CI and Release build the image with the reusable `docker/github-builder` workflow, which builds each platform on a native GitHub runner and merges the results.
- Release (`.github/workflows/release.yml`) builds the image for `linux/amd64` and `linux/arm64` and pushes it to `ghcr.io/<owner>/<repo>`. Pushes to `main` and the weekly Sunday rebuild publish `latest`; `vX.Y.Z` tags publish `X.Y.Z` and `X.Y` (`X.Y` tracks patch releases in that series).
- Release Please (`.github/workflows/release-please.yml`) uses the release GitHub App on `main`. It opens or updates a PR with the changelog and version and enables squash auto-merge so GitHub merges it after required checks pass. On merge, it creates the `vX.Y.Z` tag and GitHub release.
- Renovate (`renovate.json`) groups minor, patch, and digest updates at least 7 days old into weekly `fix(deps):` PRs on Mondays (UTC). Security fixes open separate PRs immediately. Minor and patch updates merge automatically after checks pass. Major updates require a manual merge and, except for security fixes, approval on the Dependency Dashboard.
- Workflow actions use annotated commit SHA pins for the GitHub App token action and Release Please, and full release versions for all other actions. Preserve the SHA pins, and use the latest stable release when you update an action.

## Security notes

- The API must never return secret values. The store encrypts secret values with the master key (`internal/store/vault.go`). Acceptance criterion A4 checks both.
- Clients authenticate with bearer tokens; the gateway keeps only SHA-256 hashes. Each client sees only the tools in its profile (A6).
- The HTTP server checks the `Host` header and blocks cross-origin requests. Changes to the public URL or allowed hosts must not lock out the admin.
- MCP server containers are hardened and labeled with the install ID. The gateway removes orphaned labeled containers at start and removes its containers on `SIGTERM`.

## Commits

- Use Conventional Commits for commits on `main` and for PR titles, because squash merges use the PR title as the commit subject. Optional scopes may name the area, for example `feat(gateway): ...` or `fix(web): ...`.
- Release Please reads merged commit subjects to version releases: `fix:` (including `fix(deps):`) creates a patch release, `feat:` creates a minor release, and `!` (for example `feat!:`) or a `BREAKING CHANGE:` footer creates a major release. `docs:` and `chore:` do not trigger a release.
- Commit regenerated files (`internal/store/db`, `web/openapi.json`, `web/src/api/gen`, `web/src/routeTree.gen.ts`) together with their source change.
- Run `scripts/check.sh` before each commit.

## Project management

This workspace uses Pad (`.pad.toml`, workspace `signalbox`). See `.agents/skills/pad/SKILL.md` before you create or update project items.
