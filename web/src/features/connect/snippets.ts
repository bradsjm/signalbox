/** Placeholder that stands for the token when the real token is not known. */
export const TOKEN_PLACEHOLDER = "<YOUR_TOKEN>";

/** IDs of the setup snippets, one per Connect tab. */
export type SnippetId =
  | "claude-code-cli"
  | "claude-code-json"
  | "cursor"
  | "vscode"
  | "generic"
  | "claude-desktop";

/** Input of `buildSnippets`. */
export type SnippetInput = {
  /** MCP endpoint URL of the gateway. */
  endpoint: string;
  /** Client token, or undefined when it is not known (the snippets then show `<YOUR_TOKEN>`). */
  token?: string | undefined;
  /** `token` writes the token into the snippet; `env` reads it from the `SIGNALBOX_TOKEN` variable. */
  mode: "token" | "env";
  /** `none` drops every header because the gateway accepts clients without a token. */
  auth: "token" | "none";
};

/**
 * Builds the setup snippets of every client from the endpoint and the token. Claude Code, Cursor,
 * and VS Code use the variable syntax of their own config in `env` mode. Claude Desktop and the
 * generic entry have no variable syntax, so they always show the token.
 */
export function buildSnippets({
  endpoint,
  token,
  mode,
  auth,
}: SnippetInput): Record<SnippetId, string> {
  /** Token text for entries without variable syntax. */
  const literal = token ?? TOKEN_PLACEHOLDER;
  /** Builds the bearer value of one client; `variable` is its environment syntax. */
  const bearer = (variable: string) => `Bearer ${mode === "env" ? variable : literal}`;
  /** True when the snippets carry an Authorization header. */
  const withHeader = auth === "token";

  /** Claude Code CLI command. */
  const cli = `claude mcp add --transport http signalbox ${endpoint}${
    withHeader ? ` --header "Authorization: ${bearer("$SIGNALBOX_TOKEN")}"` : ""
  }`;

  /** Claude Code `.mcp.json` content. */
  const claudeJson = JSON.stringify(
    {
      mcpServers: {
        signalbox: {
          type: "http",
          url: endpoint,
          ...(withHeader ? { headers: { Authorization: bearer(`\${SIGNALBOX_TOKEN}`) } } : {}),
        },
      },
    },
    null,
    2,
  );

  /** Cursor `.cursor/mcp.json` content. */
  const cursor = JSON.stringify(
    {
      mcpServers: {
        signalbox: {
          url: endpoint,
          ...(withHeader ? { headers: { Authorization: bearer(`\${env:SIGNALBOX_TOKEN}`) } } : {}),
        },
      },
    },
    null,
    2,
  );

  /** VS Code input prompt that holds the token in `env` mode. */
  const vscodeInputs =
    withHeader && mode === "env"
      ? {
          inputs: [
            {
              type: "promptString",
              id: "signalbox-token",
              description: "Signalbox client token",
              password: true,
            },
          ],
        }
      : {};
  /** VS Code `.vscode/mcp.json` content. */
  const vscode = JSON.stringify(
    {
      ...vscodeInputs,
      servers: {
        signalbox: {
          type: "http",
          url: endpoint,
          ...(withHeader
            ? { headers: { Authorization: bearer(`\${input:signalbox-token}`) } }
            : {}),
        },
      },
    },
    null,
    2,
  );

  /** Generic HTTP client lines. */
  const generic = [
    `URL: ${endpoint}`,
    ...(withHeader ? [`Header: Authorization: Bearer ${literal}`] : []),
  ].join("\n");

  /** Claude Desktop custom connector steps. */
  const desktop = [
    "Open Settings, then Connectors.",
    "Select Add custom connector.",
    `Enter the URL ${endpoint}.`,
    ...(withHeader
      ? [`Under Request headers, add Authorization with the value Bearer ${literal}.`]
      : []),
  ].join("\n");

  return {
    "claude-code-cli": cli,
    "claude-code-json": claudeJson,
    cursor,
    vscode,
    generic,
    "claude-desktop": desktop,
  };
}
