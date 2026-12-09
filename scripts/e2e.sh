#!/usr/bin/env bash
# Runs the Playwright end-to-end suite against a real gateway.
#
# It builds the web app, the gateway, and the echo fixture image, starts a
# TCP relay to the Docker socket, a remote echo MCP server, and the gateway on a
# fresh data directory, runs `bunx playwright test` in web/, and removes
# everything it started. It touches only its own processes, its own relay, and Docker
# objects labeled with the install ID of its own gateway. Other Signalbox
# installs on the same host and unrelated containers stay untouched.
#
# Requirements: bun, go, and a docker CLI that can reach the engine.
# Chromium comes from `bunx playwright install chromium` (run once). If that
# build cannot start on this machine, set E2E_CHROMIUM to the path of a system
# Chromium binary; web/playwright.config.ts then launches that binary.
# Set E2E_ARGS to pass extra arguments to `playwright test`, for example
# E2E_ARGS="a6-profiles.spec.ts".
set -euo pipefail

# Run from the repository root, wherever the script starts.
cd "$(dirname "${BASH_SOURCE[0]}")/.."
repo_root="$(pwd)"

# Fixed names and ports from the e2e plan; the suite reads the two URLs below.
relay_name="sb-e2e-relay"
gateway_port=18180
echo_port=18199
label="dev.signalbox.install"

# Temporary directory for binaries, the data directory, and logs.
work="$(mktemp -d)"
# PIDs of the background processes; empty until started.
gateway_pid=""
echo_pid=""
# True after this run started the relay container; cleanup removes only a relay it started.
relay_started=false

# Stops a background process by PID and waits for it; does nothing for an empty PID.
stop_process() {
  local pid="$1"
  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
}

# Prints the install ID that the gateway logged at start, or nothing before the gateway opened its store.
install_id() {
  grep -o '"install_id":"[^"]*"' "$work/gateway.log" 2>/dev/null | head -n 1 | cut -d '"' -f 4
}

# Prints the IDs of Docker objects of one kind (container, network, volume) that carry the install label.
labeled() {
  local filter="label=$label=$2"
  case "$1" in
    container) docker ps -a --filter "$filter" -q ;;
    network) docker network ls --filter "$filter" -q ;;
    volume) docker volume ls --filter "$filter" -q ;;
  esac
}

# Removes everything the script started, then verifies that no labeled container or network
# remains. It runs on every exit; a leftover container or network turns a passing run into a
# failure. Cache volumes are removed too, but the gateway keeps them across restarts by design,
# so they do not fail the run.
cleanup() {
  local status=$?
  trap - EXIT
  set +e
  # The gateway stops its containers on SIGTERM; wait so that it can finish.
  stop_process "$gateway_pid"
  stop_process "$echo_pid"
  if [ "$relay_started" = true ]; then
    docker rm -f "$relay_name" >/dev/null 2>&1
  fi
  if [ "$status" -ne 0 ] && [ -f "$work/gateway.log" ]; then
    echo "--- gateway log (last 40 lines) ---" >&2
    tail -n 40 "$work/gateway.log" >&2
  fi
  local leftovers=0 kind ids id
  # id is the install ID of this run's gateway; without it no labeled object can be this run's.
  id="$(install_id)"
  for kind in container network volume; do
    [ -n "$id" ] || break
    ids="$(labeled "$kind" "$id")"
    if [ "$kind" = volume ]; then
      [ -z "$ids" ] || echo "$ids" | xargs docker volume rm >/dev/null 2>&1
      continue
    fi
    if [ -n "$ids" ]; then
      echo "e2e: labeled $kind left behind: $ids" >&2
      leftovers=1
      case "$kind" in
        container) echo "$ids" | xargs docker rm -f >/dev/null 2>&1 ;;
        network) echo "$ids" | xargs docker network rm >/dev/null 2>&1 ;;
      esac
    fi
  done
  rm -rf "$work"
  if [ "$status" -eq 0 ] && [ "$leftovers" -ne 0 ]; then
    status=1
  fi
  exit "$status"
}
trap cleanup EXIT

# Waits until a command succeeds, up to the given number of seconds; fails with the message.
wait_for() {
  local seconds="$1" message="$2"
  shift 2
  local i
  for ((i = 0; i < seconds * 2; i++)); do
    if "$@" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.5
  done
  echo "e2e: timed out waiting for $message" >&2
  return 1
}

# Build the web app (embedded in the gateway), then the gateway and the remote echo server.
(cd web && bun install --frozen-lockfile && bun run build)
go build -o "$work/signalbox" ./cmd/signalbox
go build -o "$work/echo-mcp" ./test/fixtures/echo-mcp

# Fixture image that the container kinds run.
docker build -q -f test/fixtures/echo-mcp/Dockerfile -t signalbox-echo-mcp:e2e . >/dev/null

# TCP relay to the Docker socket: the gateway runs on the host in tcp mode. A host process cannot
# always connect to the daemon socket (on an OrbStack Linux machine it is a macOS socket), but it
# can reach the default bridge network.
if docker container inspect "$relay_name" >/dev/null 2>&1; then
  echo "e2e: container $relay_name already exists; another e2e run may be active. Remove it and run again." >&2
  exit 1
fi
relay_started=true
docker run -d --name "$relay_name" \
  -v /var/run/docker.sock:/var/run/docker.sock \
  alpine/socat:1.8.1.3 TCP-LISTEN:2375,fork,reuseaddr UNIX-CONNECT:/var/run/docker.sock >/dev/null
relay_ip="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$relay_name")"
# Only the gateway uses the relay; this script keeps the default engine for its own checks and cleanup.
relay_host="tcp://$relay_ip:2375"
wait_for 60 "the Docker relay" env DOCKER_HOST="$relay_host" docker version

# Remote echo server on the host.
"$work/echo-mcp" -transport http -addr "127.0.0.1:$echo_port" >"$work/echo.log" 2>&1 &
echo_pid=$!
wait_for 20 "the echo server" curl -s --max-time 2 -o /dev/null "http://127.0.0.1:$echo_port/"

# Gateway on a new data directory; no admin password, so the suite runs the setup page.
mkdir "$work/data"
SIGNALBOX_DATA_DIR="$work/data" \
  SIGNALBOX_PORT="$gateway_port" \
  SIGNALBOX_PUBLIC_URL="http://localhost:$gateway_port" \
  DOCKER_HOST="$relay_host" \
  "$work/signalbox" >"$work/gateway.log" 2>&1 &
gateway_pid=$!
wait_for 30 "the gateway" curl -sf --max-time 2 "http://localhost:$gateway_port/healthz"

# Run the suite; `set -e` stops here on failure and the trap cleans up.
cd "$repo_root/web"
E2E_BASE_URL="http://localhost:$gateway_port" \
  E2E_REMOTE_URL="http://127.0.0.1:$echo_port/mcp" \
  bunx playwright test ${E2E_ARGS:-}
