#!/usr/bin/env bash
# Runs the Go integration tests (build tag `integration`) against a real Docker engine.
#
# Usage: scripts/integration.sh [go test arguments]. Without arguments it tests ./internal/...;
# with arguments, name the packages too, for example
#   scripts/integration.sh ./internal/docker/ -run TestIntegrationDockerModes -v
#
# It runs `go test` in a golang container on the default bridge network with the Docker socket
# mounted, as in socket mode. In a container, the runtime attaches its own container
# to each server network and dials container-http servers by name (TDS 5.4). A test process on the
# host would dial container IPs instead, which fails on hosts that do not route to Docker bridge
# networks, such as an OrbStack Linux machine or Docker Desktop.
#
# It touches only its own test container. The tests remove the Docker objects they
# create and fail when one is left behind.
#
# Requirements: go and a docker CLI that can reach the engine.
set -euo pipefail

# Run from the repository root, wherever the script starts.
cd "$(dirname "${BASH_SOURCE[0]}")/.."

# Fixed name of the test container.
runner_name="sb-it-runner"
# Go version of the test image; it follows the go directive in go.mod.
go_version="$(awk '/^go /{print $2}' go.mod)"
# True after this run started the test container; cleanup removes only a container it started.
runner_started=false

# Removes the test container and keeps the exit status of the run.
cleanup() {
  local status=$?
  trap - EXIT
  set +e
  if [ "$runner_started" = true ]; then
    docker rm -f "$runner_name" >/dev/null 2>&1
  fi
  exit "$status"
}
trap cleanup EXIT

if docker container inspect "$runner_name" >/dev/null 2>&1; then
  echo "integration: container $runner_name already exists; another run may be active. Remove it and run again." >&2
  exit 1
fi

# The test container reads the module cache read-only, so download every module first.
go mod download

# Group ID of the Docker socket as the daemon sees it; the test user joins this group.
socket_gid="$(docker run --rm -v /var/run/docker.sock:/s "golang:$go_version" stat -c %g /s)"

# The test container runs as the current user, so the shared build cache keeps its owner.
runner_started=true
docker run --rm --name "$runner_name" \
  --user "$(id -u):$(id -g)" --group-add "$socket_gid" \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -v "$PWD:/src" -w /src \
  -v "$(go env GOMODCACHE):/go/pkg/mod:ro" \
  -v "$(go env GOCACHE):/tmp/gocache" \
  -e HOME=/tmp -e GOCACHE=/tmp/gocache -e GOFLAGS=-mod=readonly -e GOTOOLCHAIN=local \
  -e SIGNALBOX_IT=1 -e DOCKER_HOST=unix:///var/run/docker.sock \
  "golang:$go_version" \
  go test -tags integration -count=1 "${@:-./internal/...}"
