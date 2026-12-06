# Spike 3: MRTR pass-through with go-sdk

Question: can the gateway pass Multi Round-Trip Requests from a modern upstream to modern and legacy downstream clients with go-sdk `v1.9.0`, using `MultiRoundTrip.Disabled`, a wrapped HMAC `requestState`, and a per-request `clientCapabilities` override?

Method: `spikes/gosdk/mrtr/main.go`. A modern upstream tool asks for a name with `ElicitParams` and returns `RequestState: "upstream-step-1"`. It uses a fallback when the request has no elicitation capability. The gateway profile server forwards the call through a client with `MultiRoundTrip.Disabled = true`. It sets `_meta[io.modelcontextprotocol/clientCapabilities]` from `req.ClientCapabilities()` and wraps the upstream state as `base64url(JSON) + "." + HMAC-SHA256`, bound to client, method, name, and expiry.

## Results

All 9 checks passed (`go run ./mrtr`).

| Check | Result |
| --- | --- |
| Modern downstream with an elicitation handler completes the call ("Hello Ada") | pass |
| Legacy downstream (`2025-11-25`) completes the call. The SDK server middleware sends `elicitation/create` to the client and runs the gateway handler again. | pass |
| Modern downstream without elicitation: the upstream sees no elicitation capability and returns its fallback | pass |
| Upstream saw the capabilities of each client: `[true true false]` | pass |
| A manual client (`MultiRoundTrip.Disabled`) receives the wrapped state | pass |
| A state with a changed tag is rejected ("bad requestState tag") | pass |
| A valid manual retry completes ("Hello Eve") | pass |

## Findings

1. The design in TDS 5.2.5 works as written. The caller `_meta` override of `clientCapabilities` works.
2. Limit: the "state replay on another tool" check sent an unknown tool name, so the SDK rejected it before the gateway checked the binding. The name binding is in the code but this spike does not prove it. M1 unit tests must cover it.
3. The legacy-client path never shows the wrapped state to the client, because the SDK middleware completes the rounds inside one HTTP request.

## Verdict

Pass. No design change.
