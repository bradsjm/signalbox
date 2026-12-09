#!/usr/bin/env bash
# Runs the acceptance checks A1 to A9 against one Compose stack of the gateway.
#
# Usage: scripts/acceptance.sh <socket|dind>
#
# It builds the gateway image and the echo fixture image, starts deploy/compose.<mode>.yaml with
# the test override test/acceptance/compose.test.yaml as project sb-acc-<mode>, and runs these
# phases, one PASS or FAIL line each: Playwright suite (A3, A4, A5, A6, axe), Go acceptance suite
# (A1, A2, A4, A6, A9), gateway restart (A7), MCP Inspector, load smoke (socket only), and
# shutdown. The script stops at the first failed phase.
#
# It touches only its own Compose project, Docker objects with the install label of its own
# gateway, and the two images it builds. Unrelated containers on the host stay untouched.
# Settings go through `--env-file` because the docker CLI on some hosts (OrbStack) does not pass
# shell variables on to Compose.
#
# Requirements: docker with Compose, go, bun, jq, and curl. Set SB_ACC_HOST to the host name that
# reaches the published ports; the default is host.internal when it resolves, else localhost.
# Set E2E_CHROMIUM to a system Chromium binary when the bundled Playwright build cannot start.
set -euo pipefail

# Run from the repository root, wherever the script starts.
cd "$(dirname "${BASH_SOURCE[0]}")/.."

# Mode of this run; the Compose file and the inner-daemon commands depend on it.
mode="${1:-}"
case "$mode" in
  socket | dind) ;;
  *)
    echo "usage: scripts/acceptance.sh <socket|dind>" >&2
    exit 2
    ;;
esac

# Fixed project name, ports, passwords, and image tags of the acceptance stack.
project="sb-acc-$mode"
gateway_port=18280
echo_port=18299
admin_password="e2e-admin-password-1"
gateway_image="signalbox:dev"
echo_image="signalbox-echo-mcp:e2e"
label="dev.signalbox.install"

# Host name that the machine running this script uses for published ports.
if [ -n "${SB_ACC_HOST:-}" ]; then
  host="$SB_ACC_HOST"
elif getent hosts host.internal >/dev/null 2>&1; then
  host="host.internal"
else
  host="localhost"
fi
gateway_url="http://$host:$gateway_port"

# Temporary directory for the env file, the state file, and the database copies. It is under the
# home directory, not /tmp: the docker CLI of an OrbStack Linux machine runs on the macOS host and
# can read home paths of the machine, but not its /tmp, for `--env-file` and bind mounts.
cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}"
mkdir -p "$cache_dir"
work="$(mktemp -d "$cache_dir/sb-acc.XXXXXX")"
# Group ID of the Docker socket as the daemon sees it; socket mode adds the gateway user to it.
socket_gid=""
if [ "$mode" = socket ]; then
  socket_gid="$(docker run --rm -v /var/run/docker.sock:/s "golang:$(awk '/^go /{print $2}' go.mod)" stat -c %g /s)"
fi
printf 'SIGNALBOX_IMAGE=%s\nSIGNALBOX_HOST_PORT=%s\nSIGNALBOX_PUBLIC_URL=%s\nDOCKER_GID=%s\n' \
  "$gateway_image" "$gateway_port" "$gateway_url" "$socket_gid" >"$work/compose.env"
# Install ID of the gateway; empty until a phase reads it from the gateway log.
install=""
# True after this run started the project; cleanup then stops and removes it.
started=false

# Runs docker compose for this project with the settings file and both Compose files.
compose() {
  docker compose -p "$project" --env-file "$work/compose.env" \
    -f "deploy/compose.$mode.yaml" -f test/acceptance/compose.test.yaml "$@"
}

# Runs a docker command on the daemon that holds the MCP server containers: the outer daemon in
# socket mode, the private daemon of the dind service in dind mode.
engine() {
  if [ "$mode" = dind ]; then
    compose exec -T dind docker "$@"
  else
    docker "$@"
  fi
}

# Prints the install ID that the gateway logged at start; prints nothing before the first start.
read_install_id() {
  compose logs --no-log-prefix signalbox 2>/dev/null | grep -o '"install_id":"[^"]*"' | head -n 1 | cut -d '"' -f 4 || true
}

# Prints the IDs of the containers or networks (kind) that carry the install label.
labeled() {
  case "$1" in
    container) engine ps -a --filter "label=$label=$install" -q ;;
    network) engine network ls --filter "label=$label=$install" -q ;;
    volume) engine volume ls --filter "label=$label=$install" -q ;;
  esac
}

# Prints a line for each labeled container or network left behind; prints nothing when clean.
# A failed engine query prints a line too, so a check never passes without looking.
leftovers() {
  local kind ids
  for kind in container network; do
    if ! ids="$(labeled "$kind")"; then
      echo "$kind list failed: the Docker engine did not answer"
      continue
    fi
    if [ -n "$ids" ]; then
      echo "$kind left behind: $(echo "$ids" | tr '\n' ' ')"
    fi
  done
}

# Stops the project, checks for leftovers, removes everything the run created, and sets the exit
# status. It runs on every exit after the project started.
cleanup() {
  local status=$?
  trap - EXIT
  set +e
  if [ "$started" = true ]; then
    if [ "$status" -ne 0 ]; then
      echo "--- gateway log (last 40 lines) ---" >&2
      compose logs --no-log-prefix --tail 40 signalbox >&2
    fi
    # The gateway removes its containers on SIGTERM; give it the full grace period.
    compose stop -t 50 signalbox >/dev/null 2>&1
    [ -n "$install" ] || install="$(read_install_id)"
    if [ -n "$install" ]; then
      local found
      found="$(leftovers)"
      if [ -n "$found" ]; then
        echo "acceptance: $found" >&2
        status=1
        labeled container | xargs -r docker rm -f >/dev/null 2>&1
        labeled network | xargs -r docker network rm >/dev/null 2>&1
      fi
      # Cache volumes live on the outer daemon in socket mode; dind removes its own with `down -v`.
      if [ "$mode" = socket ]; then
        labeled volume | xargs -r docker volume rm >/dev/null 2>&1
      fi
    fi
    compose down -v --timeout 50 >/dev/null 2>&1
  fi
  rm -rf "$work"
  exit "$status"
}

# Prints PASS or FAIL for a phase; a failed phase ends the run with status 1.
phase() {
  local name="$1"
  shift
  echo "=== phase: $name"
  if "$@"; then
    echo "PASS $name"
  else
    echo "FAIL $name"
    exit 1
  fi
}

# Waits until a command succeeds, up to the given number of seconds.
wait_for() {
  local seconds="$1"
  shift
  local i
  for ((i = 0; i < seconds * 2; i++)); do
    if "$@" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.5
  done
  return 1
}

# Prints the body of an admin API path; the session cookie in $work/cookies comes from expected_containers.
admin_get() {
  curl -sf --max-time 30 -b "$work/cookies" "$gateway_url$1"
}

# Phase: runs the Playwright suite (A3, A4, A5, A6, axe) against the stack.
phase_playwright() {
  (
    cd web
    bun install --frozen-lockfile >/dev/null || exit 1
    E2E_BASE_URL="$gateway_url" E2E_REMOTE_URL="http://echo-remote:8080/mcp" bunx playwright test
  )
}

# Runs one acceptance Go test group with the SB_ACC_* settings; the argument is the -run pattern.
acceptance_tests() {
  SB_ACC_URL="$gateway_url" \
    SB_ACC_ADMIN_PASSWORD="$admin_password" \
    SB_ACC_REMOTE_URL="http://echo-remote:8080/mcp" \
    SB_ACC_ECHO_IMAGE="$echo_image" \
    SB_ACC_DB_DIR="$work/db" \
    SB_ACC_STATE="$work/state.json" \
    go test -tags acceptance ./test/acceptance/... -count=1 -v -run "$1"
}

# Phase: creates the acc- objects, copies the database files, and runs the A1, A2, A4, A6, and A9 tests.
phase_acceptance() {
  mkdir "$work/db"
  acceptance_tests 'TestAcceptanceSetup$' || return 1
  compose cp signalbox:/data/signalbox.db "$work/db/signalbox.db" || return 1
  compose cp signalbox:/data/signalbox.db-wal "$work/db/signalbox.db-wal" || return 1
  acceptance_tests 'TestAcceptance(A1A2|A4|A6|A9)$'
}

# Prints how many container servers the gateway should run: enabled servers that are not remote.
expected_containers() {
  curl -sf --max-time 30 -c "$work/cookies" -H 'Content-Type: application/json' \
    -d "{\"password\":\"$admin_password\"}" "$gateway_url/api/v1/auth/login" >/dev/null || return 1
  admin_get /api/v1/servers | jq '[.[] | select(.enabled and .spec.kind != "remote")] | length'
}

# Phase: kills the gateway, restarts it, and checks A7: servers Ready again and orphans removed.
phase_restart() {
  local before expected count
  before="$(labeled container)"
  [ -n "$before" ] || { echo "no labeled container before the kill"; return 1; }
  expected="$(expected_containers)" || return 1
  compose kill -s KILL signalbox || return 1
  # The killed gateway left its containers; without them the check below proves nothing.
  for id in $before; do
    engine container inspect "$id" >/dev/null 2>&1 || { echo "container $id vanished before the restart"; return 1; }
  done
  compose up -d --wait signalbox || return 1
  acceptance_tests 'TestAcceptanceA7$' || return 1
  # Servers of the other specs restart too; wait until the labeled containers match the enabled servers.
  local i
  for ((i = 0; i < 360; i++)); do
    count="$(labeled container | wc -l)"
    [ "$count" -eq "$expected" ] && break
    sleep 0.5
  done
  if [ "$count" -ne "$expected" ]; then
    echo "labeled containers = $count, want $expected"
    return 1
  fi
  local after
  after="$(labeled container)"
  for id in $before; do
    if grep -qx "$id" <<<"$after"; then
      echo "orphan container $id survived the restart"
      return 1
    fi
  done
}

# Phase: lists the tools through the MCP Inspector CLI with the acc-full token.
phase_inspector() {
  local token output
  token="$(jq -r .fullToken "$work/state.json")"
  # MCP_CATALOG_PATH keeps the Inspector's catalog file out of the home directory.
  output="$(MCP_CATALOG_PATH="$work/inspector.json" bunx @modelcontextprotocol/inspector@2.18.0 --cli "$gateway_url/mcp" \
    --transport http --method tools/list --header "Authorization: Bearer $token")" || return 1
  # A here-string avoids the SIGPIPE that `echo | grep -q` raises under pipefail on long output.
  grep -q 'acc-http__echo' <<<"$output" || { echo "$output"; echo "acc-http__echo not listed"; return 1; }
}

# Phase: runs the load smoke test with 100 sessions and 300 calls per batch. It runs in a
# container on the project network: the published ports of this host (OrbStack) add stalls of
# 200 ms and 1 s to both paths, which would hide the gateway overhead. The gateway host name
# resolves to the gateway container, so the public-URL host check passes.
phase_load() {
  local token gateway_ip
  token="$(jq -r .fullToken "$work/state.json")"
  gateway_ip="$(docker inspect -f "{{(index .NetworkSettings.Networks \"${project}_default\").IPAddress}}" "$(compose ps -q signalbox)")" || return 1
  CGO_ENABLED=0 go build -o "$work/load" ./test/load || return 1
  docker run --rm --network "${project}_default" --add-host "$host:$gateway_ip" \
    -v "$work/load:/load:ro" -e SB_ACC_ADMIN_PASSWORD="$admin_password" --entrypoint /load "$echo_image" \
    -url "http://$host:8080/mcp" -token "$token" -direct "http://echo-remote:8080/mcp" \
    -calls 300 -concurrency 100
}

# Phase: stops the gateway like `docker compose down` and checks that no labeled container or network remains.
phase_shutdown() {
  compose stop -t 50 signalbox || return 1
  local found
  found="$(leftovers)"
  if [ -n "$found" ]; then
    echo "$found"
    return 1
  fi
}

# Refuse to start on top of an existing project: its containers are not this run's to remove.
if [ -n "$(docker ps -a --filter "label=com.docker.compose.project=$project" -q)" ]; then
  echo "acceptance: project $project already has containers; remove it with 'docker compose -p $project down -v' and run again." >&2
  rm -rf "$work"
  exit 1
fi
trap cleanup EXIT

docker build -q -f deploy/Dockerfile -t "$gateway_image" . >/dev/null
docker build -q -f test/fixtures/echo-mcp/Dockerfile -t "$echo_image" . >/dev/null

started=true
compose up -d --wait
install="$(read_install_id)"
[ -n "$install" ] || { echo "acceptance: no install_id in the gateway log" >&2; exit 1; }
if [ "$mode" = dind ]; then
  # The inner daemon has no images; load the echo fixture that the container servers run.
  docker save "$echo_image" | compose exec -T dind docker load >/dev/null
fi
wait_for 60 curl -sf --max-time 2 "$gateway_url/healthz" || { echo "acceptance: gateway not reachable at $gateway_url" >&2; exit 1; }

phase "playwright (A3 A4 A5 A6 axe)" phase_playwright
phase "acceptance suite (A1 A2 A4 A6 A9)" phase_acceptance
phase "gateway restart (A7)" phase_restart
phase "mcp inspector" phase_inspector
if [ "$mode" = socket ]; then
  phase "load smoke" phase_load
fi
phase "shutdown" phase_shutdown
echo "acceptance $mode: all phases passed"
