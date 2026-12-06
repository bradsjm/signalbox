// Minimal MCP client for the end-to-end tests: the legacy flow over Streamable HTTP.
// It speaks JSON-RPC with fetch, keeps the session ID, and reads JSON or event-stream replies.

/** Protocol version that the legacy flow negotiates. */
const PROTOCOL_VERSION = "2025-11-25";

/** JSON-RPC response that the gateway returns for one request. */
export type RpcResponse = {
  id?: number;
  result?: Record<string, unknown>;
  error?: { code: number; message: string };
};

/** Reads the JSON-RPC message with the given ID from a JSON or event-stream body. */
function parseReply(contentType: string, body: string, id: number): RpcResponse {
  if (contentType.includes("text/event-stream")) {
    for (const line of body.split("\n")) {
      if (line.startsWith("data:")) {
        const message = JSON.parse(line.slice(5)) as RpcResponse;
        if (message.id === id) {
          return message;
        }
      }
    }
    throw new Error(`no reply with id ${id} in event stream: ${body}`);
  }
  return JSON.parse(body) as RpcResponse;
}

/** Legacy MCP session against one gateway endpoint with one bearer token. */
export class McpSession {
  /** Next JSON-RPC request ID. */
  private nextId = 1;

  /** Session ID that the initialize reply returns. */
  private sessionId = "";

  /** Creates a session; call `initialize` before any other method. */
  constructor(
    private readonly endpoint: string,
    private readonly token: string,
  ) {}

  /** Headers for every request after initialize. */
  private headers(): Record<string, string> {
    return {
      "Content-Type": "application/json",
      Accept: "application/json, text/event-stream",
      Authorization: `Bearer ${this.token}`,
      "MCP-Protocol-Version": PROTOCOL_VERSION,
      ...(this.sessionId ? { "Mcp-Session-Id": this.sessionId } : {}),
    };
  }

  /** Sends one JSON-RPC request and returns the matching reply. */
  async request(method: string, params: Record<string, unknown> = {}): Promise<RpcResponse> {
    const id = this.nextId++;
    const response = await fetch(this.endpoint, {
      method: "POST",
      headers: this.headers(),
      body: JSON.stringify({ jsonrpc: "2.0", id, method, params }),
    });
    const session = response.headers.get("Mcp-Session-Id");
    if (session) {
      this.sessionId = session;
    }
    return parseReply(response.headers.get("Content-Type") ?? "", await response.text(), id);
  }

  /** Sends one JSON-RPC notification, which has no reply. */
  async notify(method: string): Promise<void> {
    await fetch(this.endpoint, {
      method: "POST",
      headers: this.headers(),
      body: JSON.stringify({ jsonrpc: "2.0", method }),
    });
  }

  /** Runs `initialize` and `notifications/initialized`. */
  async initialize(): Promise<RpcResponse> {
    const reply = await this.request("initialize", {
      protocolVersion: PROTOCOL_VERSION,
      capabilities: {},
      clientInfo: { name: "e2e-client", version: "1.0.0" },
    });
    await this.notify("notifications/initialized");
    return reply;
  }

  /** Returns the names from `tools/list`. */
  async listToolNames(): Promise<string[]> {
    const reply = await this.request("tools/list");
    const tools = (reply.result?.tools ?? []) as { name: string }[];
    return tools.map((tool) => tool.name);
  }

  /** Calls one tool and returns the raw reply, which holds `error` or `result.isError` on failure. */
  callTool(name: string, args: Record<string, unknown>): Promise<RpcResponse> {
    return this.request("tools/call", { name, arguments: args });
  }
}
