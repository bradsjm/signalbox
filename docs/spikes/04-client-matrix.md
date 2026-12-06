# Spike 4: MCP client matrix

Question: which MCP era do the main clients use today, can they send a static bearer header, and do modern clients send `MCP-Protocol-Version` on every request?

Method: research from release notes, official docs, SDK source, and issue trackers on 2026-12-05. No packet captures. Third-party probe sites are marked.

## Results

| Client | Version | Era over Streamable HTTP | Static bearer header | OAuth required |
| --- | --- | --- | --- | --- |
| Claude Code | 2.1.337 (2026-12-04) | modern `2026-07-28` (docs; third-party probe) | yes: `.mcp.json` `"headers": {"Authorization": "Bearer ${TOKEN}"}`, or `claude mcp add --transport http <name> <url> --header "Authorization: Bearer <token>"` | no |
| Claude Desktop (custom connector) | 18.35363.2 (2026-12-04) | not verified (third-party signal: legacy `2025-11-25`) | yes: "Request headers" section when adding a connector by URL | no |
| Cursor | 3.33 (2026-12-04) | legacy `2025-11-25` (forum report; bundled TS SDK with latest `2025-11-25`) | yes: `.cursor/mcp.json` `"headers": {"Authorization": "Bearer ${env:TOKEN}"}` | no |
| VS Code (Copilot) | 1.149.0 (2026-12-02) | legacy (issue microsoft/vscode#329848 asks for dual-era support; open) | yes: `.vscode/mcp.json` `{"servers": {"id": {"type": "http", "url": "...", "headers": {"Authorization": "Bearer ${input:token}"}}}}` | no |
| MCP Inspector | 2.18.0 (2026-12-05) | both; `--protocol-era legacy/auto/modern` | yes: `--header "Authorization: Bearer <token>"` | no |

Sources: <https://code.claude.com/docs/en/mcp>, <https://claude.com/docs/connectors/building/authentication>, <https://cursor.com/docs/mcp>, <https://forum.cursor.com/t/mcp-client-cannot-connect-to-modern-only-2026-07-28-streamable-http-servers-legacy-initialize-rejected/172536>, <https://code.visualstudio.com/docs/agents/reference/mcp-configuration>, <https://github.com/microsoft/vscode/issues/329848>, <https://github.com/modelcontextprotocol/inspector/releases>.

## Header rule

The Streamable HTTP spec (`2026-07-28`, "Protocol Version Header"): "Every POST request to the MCP endpoint **MUST** include an `MCP-Protocol-Version` header." The value must match `_meta["io.modelcontextprotocol/protocolVersion"]`. A server "MAY treat a request that omits the header as protocol version `2025-03-26`". The TypeScript client 2.4.0 (`_applyBodyDerivedHeaders`) and go-sdk v1.9.0 (`setMCPHeaders`) set the header from each modern request.

## Findings

1. Two of the most common IDE clients (Cursor, VS Code) use only the legacy era. The legacy handler carries much of the real traffic. Sessionful legacy serving in M1 is required.
2. All five clients can send a static bearer header. Downstream OAuth can stay in M3.
3. The router rule "header `>= 2026-07-28` goes to the modern handler, all else to the legacy handler" matches the spec.
4. The Connect panel snippets (TDS 6.4.6) can use the syntax above. Claude Desktop needs instructions, not a file snippet.

## Verdict

Pass. Claude Desktop's era is not verified. Check it with a request log in M1.
