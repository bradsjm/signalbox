# Spike 1: stdio MCP over the Docker attach stream

Question: does the TDS 5.4.4 attach flow (create, attach, start, `stdcopy` demux, `mcp.IOTransport`) work through a direct socket, the Tecnativa socket proxy, and a `docker:dind` sidecar?

Method: `spikes/01-attach/main.go` runs `mcp/time:latest` (a Python stdio server, legacy era) with the TDS container policy (`Init`, `CapDrop ALL`, `no-new-privileges`). It connects the go-sdk `v1.9.0` client over the attach stream, lists tools, calls `get_current_time`, sends a 1 MiB request, closes the session, and waits for the container to exit. `DOCKER_HOST` selects the daemon.

Environment: OrbStack on arm64, host engine 29.8.2 (API 1.56). Docker Go client `github.com/moby/moby/client` v0.6.3 with `api` v1.57.0. Go 1.26.5.

## Results

| Mode | Daemon | Result |
| --- | --- | --- |
| Direct socket | host engine 29.8.2 | pass: connect 223 ms, 2 tools, call ok, 1 MiB frame ok |
| `socket-proxy` | `tecnativa/docker-socket-proxy:3.4` with `INFO CONTAINERS IMAGES NETWORKS VOLUMES EVENTS POST = 1`, `EXEC = 0` | pass: same results. The hijacked attach connection passes through HAProxy. |
| `dind` | `docker:29.10.1-dind` (API 1.57), TLS on `dind:2376`, `DOCKER_TLS_SAN=DNS:dind` | pass: run from a `distroless/static-debian13:nonroot` container on the same network, as the Compose file does |

Each run printed `PASS`. Mode B output:

```
daemon: engine 29.8.2, api 1.56, host tcp://192.168.215.3:2375
info: 19 containers, os OrbStack
mcp: connected in 225ms, protocol 2024-11-05, server mcp-time 1.0.0
tools: [get_current_time convert_time]
large frame: 1 MiB request passed
exit after stdin close: still running after 15 s (gateway must stop it)
```

## Findings

1. **Modern-first handshake hangs on older stdio servers.** With default options, go-sdk `Client.Connect` sends `server/discover` first. `mcp/time` (Python SDK, legacy) does not answer a request that arrives before `initialize`, so `Connect` waits until the context deadline. Over HTTP this does not happen, because the server returns an HTTP error at once. With `ClientSessionOptions.ProtocolVersion = "2025-11-25"`, the client sends `initialize` first and connects in about 220 ms. Design change: stdio kinds connect legacy-first.
2. **Some servers do not exit when stdin closes.** `mcp/time` kept running 15 s after the session closed. The gateway must stop and remove the container (TDS 5.4.4 already does this).
3. **Proxy tag.** Docker Hub has no `v0.6.0` tag. Current tags are `3.4`, `lts`, and `latest` (2026-11-17). Pin `3.4` by digest.
4. **Proxy idle timeout.** HAProxy in the proxy sets `timeout client 10m` and `timeout server 10m`, with no `timeout tunnel`. An attach stream with no traffic for 10 min is cut. The 30 s idle health check keeps streams active. The events backend has `timeout server 0`.
5. **Exec is blocked.** `POST /containers/{id}/exec` passes the proxy (`CONTAINERS=1`, `POST=1`), but `POST /exec/{id}/start` returns 403 with `EXEC=0`. `GET /secrets` and `POST /build` return 403.
6. **dind certificates.** The generated server certificate has `DNS:dind` from `DOCKER_TLS_SAN`. The client key in the shared volume is mode 0644, so the `nonroot` gateway user can read it.

## Verdict

Pass with changes: connect stdio upstreams legacy-first (finding 1), pin the proxy as `3.4` by digest, and document the 10 min proxy idle limit.
