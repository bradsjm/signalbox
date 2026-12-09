#!/usr/bin/env bash
# Runs the Go integration tests (build tag `integration`) against a real Docker engine.
#
# Usage: scripts/integration.sh [go test arguments]. Without arguments it tests ./internal/...;
# with arguments, name the packages too, for example
#   scripts/integration.sh ./internal/docker/ -run TestIntegrationDockerModes -v
#
# It starts a Docker socket proxy, as in socket-proxy mode, and runs `go test` in a golang
# container on the default bridge network. In a container, the runtime attaches its own container
# to each server network and dials container-http servers by name (TDS 5.4). A test process on the
# host would dial container IPs instead, which fails on hosts that do not route to Docker bridge
# networks, such as an OrbStack Linux machine or Docker Desktop.
#
# It touches only its own proxy and test container. The tests remove the Docker objects they
# create and fail when one is left behind.
#
# Requirements: go and a docker CLI that can reach the engine.
set -euo pipefail

# Run from the repository root, wherever the script starts.
cd "$(dirname "${BASH_SOURCE[0]}")/.."

# Fixed names of the proxy and the test container.
proxy_name="sb-it-proxy"
runner_name="sb-it-runner"
# Go version of the test image; it follows the go directive in go.mod.
go_version="$(awk '/^go /{print $2}' go.mod)"
# True after this run started the proxy or the test container; cleanup removes only what it started.
proxy_started=false
runner_started=false

# Removes the test container and the proxy, and keeps the exit status of the run.
cleanup() {
  local status=$?
  trap - EXIT
  set +e
  if [ "$runner_started" = true ]; then
    docker rm -f "$runner_name" >/dev/null 2>&1
  fi
  if [ "$proxy_started" = true ]; then
    docker rm -f "$proxy_name" >/dev/null 2>&1
  fi
  exit "$status"
}
trap cleanup EXIT

if docker container inspect "$proxy_name" >/dev/null 2>&1; then
  echo "integration: container $proxy_name already exists; another run may be active. Remove it and run again." >&2
  exit 1
fi

# The test container reads the module cache read-only, so download every module first.
go mod download

proxy_started=true
docker run -d --name "$proxy_name" \
  -e INFO=1 -e CONTAINERS=1 -e IMAGES=1 -e NETWORKS=1 -e VOLUMES=1 -e EVENTS=1 -e POST=1 -e EXEC=0 \
  -v /var/run/docker.sock:/var/run/docker.sock \
  tecnativa/docker-socket-proxy:3.4 >/dev/null
# Address of the proxy on the default bridge network, which the test container shares.
proxy_ip="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$proxy_name")"

# The test container runs as the current user, so the shared build cache keeps its owner.
runner_started=true
docker run --rm --name "$runner_name" \
  --user "$(id -u):$(id -g)" \
  -v "$PWD:/src" -w /src \
  -v "$(go env GOMODCACHE):/go/pkg/mod:ro" \
  -v "$(go env GOCACHE):/tmp/gocache" \
  -e HOME=/tmp -e GOCACHE=/tmp/gocache -e GOFLAGS=-mod=readonly -e GOTOOLCHAIN=local \
  -e SIGNALBOX_IT=1 -e DOCKER_HOST="tcp://$proxy_ip:2375" \
  "golang:$go_version" \
  go test -tags integration -count=1 "${@:-./internal/...}"
