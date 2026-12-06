/**
 * Contract: `buildSnippets` produces the exact config text that each MCP client reads (spike 4,
 * client matrix), so a user can paste it without editing. The text is a data contract, not product copy.
 * Defect caught: a wrong key, header syntax, or variable syntax makes the client reject the
 * config or send no token; an `auth: "none"` snippet that keeps the header sends a bogus token.
 * No stronger test exists: the gateway tests cover the bearer check, not the client config text.
 */
import { describe, expect, it } from "vitest";
import { buildSnippets } from "./snippets";

/** Endpoint that every case uses. */
const endpoint = "http://localhost:18180/mcp";

describe("buildSnippets", () => {
  it("writes the token into every entry in token mode", () => {
    /** Snippets with a known token. */
    const s = buildSnippets({ endpoint, token: "sb_abc", mode: "token", auth: "token" });
    expect(s["claude-code-cli"]).toBe(
      'claude mcp add --transport http signalbox http://localhost:18180/mcp --header "Authorization: Bearer sb_abc"',
    );
    expect(s["claude-code-json"]).toBe(`{
  "mcpServers": {
    "signalbox": {
      "type": "http",
      "url": "http://localhost:18180/mcp",
      "headers": {
        "Authorization": "Bearer sb_abc"
      }
    }
  }
}`);
    expect(s.cursor).toBe(`{
  "mcpServers": {
    "signalbox": {
      "url": "http://localhost:18180/mcp",
      "headers": {
        "Authorization": "Bearer sb_abc"
      }
    }
  }
}`);
    expect(s.vscode).toBe(`{
  "servers": {
    "signalbox": {
      "type": "http",
      "url": "http://localhost:18180/mcp",
      "headers": {
        "Authorization": "Bearer sb_abc"
      }
    }
  }
}`);
    expect(s.generic).toBe("URL: http://localhost:18180/mcp\nHeader: Authorization: Bearer sb_abc");
    expect(s["claude-desktop"]).toBe(
      [
        "Open Settings, then Connectors.",
        "Select Add custom connector.",
        "Enter the URL http://localhost:18180/mcp.",
        "Under Request headers, add Authorization with the value Bearer sb_abc.",
      ].join("\n"),
    );
  });

  it("shows the placeholder when the token is unknown", () => {
    /** Snippets without a token. */
    const s = buildSnippets({ endpoint, mode: "token", auth: "token" });
    expect(s["claude-code-cli"]).toBe(
      'claude mcp add --transport http signalbox http://localhost:18180/mcp --header "Authorization: Bearer <YOUR_TOKEN>"',
    );
    expect(s.generic).toBe(
      "URL: http://localhost:18180/mcp\nHeader: Authorization: Bearer <YOUR_TOKEN>",
    );
  });

  it("uses the variable syntax of each client in env mode", () => {
    /** Snippets in env mode; the known token must not appear. */
    const s = buildSnippets({ endpoint, token: "sb_abc", mode: "env", auth: "token" });
    expect(s["claude-code-cli"]).toBe(
      'claude mcp add --transport http signalbox http://localhost:18180/mcp --header "Authorization: Bearer $SIGNALBOX_TOKEN"',
    );
    expect(s["claude-code-json"]).toBe(`{
  "mcpServers": {
    "signalbox": {
      "type": "http",
      "url": "http://localhost:18180/mcp",
      "headers": {
        "Authorization": "Bearer \${SIGNALBOX_TOKEN}"
      }
    }
  }
}`);
    expect(s.cursor).toBe(`{
  "mcpServers": {
    "signalbox": {
      "url": "http://localhost:18180/mcp",
      "headers": {
        "Authorization": "Bearer \${env:SIGNALBOX_TOKEN}"
      }
    }
  }
}`);
    expect(s.vscode).toBe(`{
  "inputs": [
    {
      "type": "promptString",
      "id": "signalbox-token",
      "description": "Signalbox client token",
      "password": true
    }
  ],
  "servers": {
    "signalbox": {
      "type": "http",
      "url": "http://localhost:18180/mcp",
      "headers": {
        "Authorization": "Bearer \${input:signalbox-token}"
      }
    }
  }
}`);
    expect(
      [s["claude-code-cli"], s["claude-code-json"], s.cursor, s.vscode].join("\n"),
    ).not.toContain("sb_abc");
    // Claude Desktop and the generic entry have no variable syntax, so they keep the token.
    expect(s.generic).toBe("URL: http://localhost:18180/mcp\nHeader: Authorization: Bearer sb_abc");
    expect(s["claude-desktop"]).toBe(
      [
        "Open Settings, then Connectors.",
        "Select Add custom connector.",
        "Enter the URL http://localhost:18180/mcp.",
        "Under Request headers, add Authorization with the value Bearer sb_abc.",
      ].join("\n"),
    );
  });

  it("drops every header when the gateway needs no token", () => {
    /** Snippets for auth mode none. */
    const s = buildSnippets({ endpoint, token: "sb_abc", mode: "env", auth: "none" });
    expect(s["claude-code-cli"]).toBe(
      "claude mcp add --transport http signalbox http://localhost:18180/mcp",
    );
    expect(s["claude-code-json"]).toBe(`{
  "mcpServers": {
    "signalbox": {
      "type": "http",
      "url": "http://localhost:18180/mcp"
    }
  }
}`);
    expect(s.cursor).toBe(`{
  "mcpServers": {
    "signalbox": {
      "url": "http://localhost:18180/mcp"
    }
  }
}`);
    expect(s.vscode).toBe(`{
  "servers": {
    "signalbox": {
      "type": "http",
      "url": "http://localhost:18180/mcp"
    }
  }
}`);
    expect(s.generic).toBe("URL: http://localhost:18180/mcp");
    expect(s["claude-desktop"]).toBe(
      [
        "Open Settings, then Connectors.",
        "Select Add custom connector.",
        "Enter the URL http://localhost:18180/mcp.",
      ].join("\n"),
    );
  });
});
