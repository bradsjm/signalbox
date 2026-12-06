# Spike 2: go-sdk dual-era serving with profile servers

Question: does the TDS 5.2 downstream design work with go-sdk `v1.9.0`: one header-based era router, a stateless handler and a stateful handler with one `getServer`, one `mcp.Server` per profile, `list_changed` delivery, session binding, cancellation, and sync cost with 500 tools?

Method: `spikes/gosdk/serving/main.go` builds the gateway on `httptest` with `auth.RequireBearerToken` and two profiles. It connects real go-sdk clients: modern (default, `server/discover`) and legacy (`ProtocolVersion: "2025-11-25"`) for each profile. Go 1.26.5.

## Results

All 26 checks passed (`go run ./serving`).

| Check | Result |
| --- | --- |
| Modern client negotiates `2026-07-28` through the stateless handler | pass |
| Legacy client negotiates `2025-11-25` through the stateful handler | pass |
| Each client sees only its profile tools. A call to another profile tool fails with "unknown tool". | pass |
| `AddTool` on profile A notifies modern A (listen stream) and legacy A (GET stream), and does not notify profile B sessions | pass |
| A request on client A's legacy session with client B's token | HTTP 403 |
| Profile move: closing client A's legacy session (found with `Server.Sessions()` and a receiving-middleware map) makes its next call fail. A reconnect gets the new profile. Modern requests use the new profile at once. | pass |
| Modern cancel with `PropagateRequestCancellation: true` cancels the handler context | pass |
| Modern cancel with the default (false) does not cancel the handler | confirmed |
| Static token with `AllowMissingExpiration: false` | HTTP 401 `Bearer error="invalid_token"` (all clients blocked) |
| Missing token | HTTP 401 with an empty `WWW-Authenticate` header |
| Unknown token | HTTP 401 `Bearer error="invalid_token"` |
| `AddTool` for 500 tools | 17 ms |
| `tools/list` with 500 tools (modern, one page, no cursor) | 17 ms |
| `AddTool` with `{"type":"string"}` or malformed schema JSON | panics; `recover` catches it |

## Findings

1. The design works as written in TDS 5.2.1 to 5.2.6.
2. The SDK sends no `WWW-Authenticate` header for a missing token. The wrapper in TDS 5.2.2 is needed.
3. Sync cost is not a risk at this scale.

## Verdict

Pass. No design change.
