import { siGithub } from "simple-icons";
import type {
  ActivityEvent,
  Client,
  DockerStatus,
  Profile,
  PromptInfo,
  ResourceInfo,
  Server,
  ServerCapabilities,
  ServerSpec,
  ServerStatus,
  Settings,
  ToolInfo,
  ToolPreset,
} from "@/api/gen/signalbox";

/** One mock server: the stored record, its cached definitions, and its simulated traffic profile. */
export type MockServer = {
  /** Server record as `GET /servers/{id}` returns it. */
  server: Server;
  /** Cached tools, prompts, resources, and templates. */
  caps: ServerCapabilities;
  /** Typical call duration in milliseconds. */
  latencyMs: number;
  /** Relative share of the calls that reach this server. */
  weight: number;
};

/** Simulated agent behind one client token. */
export type MockAgent = {
  /** Client ID that the agent uses. */
  clientId: string;
  /** Agent name that the MCP client sends. */
  agentName: string;
  /** Agent version that the MCP client sends. */
  agentVersion: string;
  /** Protocol era of the agent. */
  era: "modern" | "legacy";
  /** MCP protocol version that the agent negotiates. */
  protocolVersion: string;
  /** Remote address that the gateway sees for the agent. */
  sourceIp: string;
  /** Relative share of the calls that come from this agent. */
  weight: number;
  /** Time before now at which the agent stopped, in milliseconds; 0 for an agent that still runs. */
  quietForMs: number;
};

/** Secret record with its plain value, which the mock never returns. */
export type MockSecret = {
  /** Secret ID. */
  id: string;
  /** Secret name. */
  name: string;
  /** Plain value; kept only so that edits have a visible effect in the data model. */
  value: string;
  /** Creation time. */
  createdAt: string;
  /** Last change time. */
  updatedAt: string;
};

/** Registry credential record; the password lives in the referenced secret. */
export type MockRegistry = {
  /** Credential ID. */
  id: string;
  /** Registry host. */
  registry: string;
  /** Registry user name. */
  username: string;
  /** Secret that holds the password. */
  secretId: string;
  /** Last change time. */
  updatedAt: string;
};

/** Complete seed of the mock database. */
export type MockSeed = {
  /** Servers, ordered by slug. */
  servers: MockServer[];
  /** Profiles; the first is the built-in default profile. */
  profiles: Profile[];
  /** Clients; the first is the built-in anonymous client. */
  clients: Client[];
  /** Agents that generate the call history and the live traffic. */
  agents: MockAgent[];
  /** Stored secrets. */
  secrets: MockSecret[];
  /** Registry credentials, ordered by registry. */
  registries: MockRegistry[];
  /** Parameter presets by server ID. */
  presets: Record<string, ToolPreset[]>;
  /** Gateway settings. */
  settings: Settings;
  /** Docker engine status. */
  docker: DockerStatus;
  /** Admin activity events, newest first. */
  activity: ActivityEvent[];
};

/** Milliseconds in one minute. */
export const MINUTE = 60_000;
/** Milliseconds in one hour. */
export const HOUR = 60 * MINUTE;
/** Milliseconds in one day. */
export const DAY = 24 * HOUR;

/** Protocol version of the modern era. */
export const MODERN_VERSION = "2026-07-28";
/** Protocol version that legacy upstreams negotiate. */
export const LEGACY_VERSION = "2025-11-25";

/** Input parameter of a tool fixture: JSON Schema type, description, and whether it is required. */
type Param = [type: string, description: string, required?: boolean];

/** Builds a tool definition with an object input schema and the given annotation hints. */
function tool(
  name: string,
  description: string,
  params: Record<string, Param>,
  hints: {
    readOnly?: boolean;
    destructive?: boolean;
    idempotent?: boolean;
    openWorld?: boolean;
  } = {},
): ToolInfo {
  /** JSON Schema properties of the input. */
  const properties: Record<string, unknown> = {};
  /** Names of the required parameters. */
  const required: string[] = [];
  /** Name, type, description, and required flag of one parameter. */
  for (const [key, [type, text, isRequired]] of Object.entries(params)) {
    properties[key] = { type, description: text };
    if (isRequired) {
      required.push(key);
    }
  }
  return {
    name,
    description,
    enabled: true,
    alias: "",
    descriptionOverride: "",
    descriptionMode: "none",
    exposedName: "",
    readOnly: hints.readOnly ?? false,
    destructive: hints.destructive ?? false,
    idempotent: hints.idempotent ?? false,
    openWorld: hints.openWorld ?? false,
    inputSchema: { type: "object", properties, required },
  };
}

/** Builds a prompt definition. */
function prompt(name: string, description: string, args: [string, string, boolean][]): PromptInfo {
  return {
    name,
    description,
    arguments: args.map(([argName, text, isRequired]) => ({
      name: argName,
      description: text,
      required: isRequired,
    })),
  };
}

/** Builds a resource definition. */
function resource(uri: string, name: string, mimeType: string, description: string): ResourceInfo {
  return { uri, name, mimeType, description };
}

/** Container runtime of the seeded local servers, a hardened setup that differs from the wizard defaults. */
function runtime(network: "network" | "none", extra: Partial<ServerSpec["runtime"]> = {}) {
  return {
    cpus: 1,
    memoryMiB: 512,
    network,
    mounts: [],
    readOnlyRootFs: true,
    keepDefaultCapabilities: false,
    ...extra,
  };
}

/** Returns the ISO time `ms` milliseconds before `now`. */
export function isoAgo(now: number, ms: number): string {
  return new Date(now - ms).toISOString();
}

/** Builds the seed of a typical install with seven servers, four profiles, and five clients. */
// Every ID is a fixed ULID-shaped string, so links to mock pages stay valid across reloads.
export function typicalInstall(now: number): MockSeed {
  /** Returns the ISO time `ms` before now. */
  const ago = (ms: number) => isoAgo(now, ms);

  /** Builds a server record with the defaults that every fixture shares. */
  const server = (
    fields: Pick<Server, "id" | "slug" | "displayName" | "description" | "icon" | "spec"> & {
      enabled?: boolean;
      status: Partial<ServerStatus> & Pick<ServerStatus, "state">;
      /** Optional image returned by the simulated MCP server. */
      iconSrc?: string;
      info: [name: string, version: string, title?: string];
      createdDaysAgo: number;
    },
  ): Server => ({
    id: fields.id,
    slug: fields.slug,
    displayName: fields.displayName,
    description: fields.description,
    icon: fields.icon,
    enabled: fields.enabled ?? true,
    callTimeoutMs: 60_000,
    revision: 1,
    spec: fields.spec,
    status: {
      healthy: fields.status.state === "Ready",
      reason: "",
      era: "",
      protocolVersion: "",
      changedAt: ago(3 * HOUR),
      containerName: "",
      ...fields.status,
    },
    capabilities: {
      fetchedAt: ago(3 * HOUR),
      iconSrc: fields.iconSrc,
      serverInfo: { name: fields.info[0], version: fields.info[1], title: fields.info[2] },
      tools: 0,
      enabledTools: 0,
      prompts: 0,
      resources: 0,
      templates: 0,
    },
    createdAt: ago(fields.createdDaysAgo * DAY),
    updatedAt: ago(fields.createdDaysAgo * DAY - HOUR),
  });

  /** Seven servers that cover every server kind and the main states. */
  const servers: MockServer[] = [
    {
      server: server({
        id: "01JQ8M3S0GGITHUB000000000A",
        slug: "github",
        displayName: "GitHub",
        description: "Issues, pull requests, and code search for the team repositories.",
        icon: "",
        iconSrc: `data:image/svg+xml;base64,${btoa(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="${siGithub.path}"/></svg>`)}`,
        spec: {
          kind: "remote",
          env: [],
          remote: {
            url: "https://api.githubcopilot.com/mcp/",
            transport: "streamable-http",
            headers: [],
            auth: { type: "bearer", secretId: "01JQ8M3S0GSECRETGITHUB0000" },
          },
        },
        status: { state: "Ready", era: "modern", protocolVersion: MODERN_VERSION },
        info: ["github-mcp-server", "1.4.0", "GitHub MCP Server"],
        createdDaysAgo: 41,
      }),
      caps: {
        tools: [
          tool(
            "search_repositories",
            "Search GitHub repositories by name, topic, or language.",
            {
              query: ["string", "Search query in GitHub search syntax.", true],
              perPage: ["integer", "Results per page, 1 to 100."],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "get_file_contents",
            "Read a file or a directory listing from a repository.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              path: ["string", "Path in the repository.", true],
              ref: ["string", "Branch, tag, or commit SHA."],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "list_issues",
            "List the issues of a repository, newest first.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              state: ["string", "open, closed, or all."],
              labels: ["array", "Labels that every issue must have."],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "create_issue",
            "Open a new issue in a repository.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              title: ["string", "Issue title.", true],
              body: ["string", "Issue body in Markdown."],
              assignees: ["array", "Logins to assign."],
            },
            { openWorld: true },
          ),
          tool(
            "add_issue_comment",
            "Add a comment to an issue or a pull request.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              issueNumber: ["integer", "Issue or pull request number.", true],
              body: ["string", "Comment text in Markdown.", true],
            },
            { openWorld: true },
          ),
          tool(
            "get_pull_request",
            "Read a pull request with its review state.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              pullNumber: ["integer", "Pull request number.", true],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "list_pull_requests",
            "List the pull requests of a repository.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              state: ["string", "open, closed, or all."],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "create_pull_request",
            "Open a pull request from a branch.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              title: ["string", "Pull request title.", true],
              head: ["string", "Branch with the changes.", true],
              base: ["string", "Branch to merge into.", true],
              draft: ["boolean", "Open as a draft."],
            },
            { openWorld: true },
          ),
          tool(
            "merge_pull_request",
            "Merge a pull request.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              pullNumber: ["integer", "Pull request number.", true],
              method: ["string", "merge, squash, or rebase."],
            },
            { destructive: true, openWorld: true },
          ),
          {
            ...tool(
              "search_code",
              "Search code across repositories.",
              {
                query: ["string", "Search query in GitHub code search syntax.", true],
              },
              { readOnly: true, openWorld: true },
            ),
            alias: "code_search",
            descriptionOverride: "Prefer this tool over cloning a repository.",
            descriptionMode: "append",
          },
          tool(
            "delete_branch",
            "Delete a branch from a repository.",
            {
              owner: ["string", "Repository owner.", true],
              repo: ["string", "Repository name.", true],
              branch: ["string", "Branch name.", true],
            },
            { destructive: true, idempotent: true, openWorld: true },
          ),
        ],
        prompts: [],
        resources: [],
        templates: [
          {
            uriTemplate: "repo://{owner}/{repo}/contents{/path*}",
            name: "Repository contents",
            description: "Files of a repository at the default branch.",
          },
        ],
      },
      latencyMs: 420,
      weight: 9,
    },
    {
      server: server({
        id: "01JQ8M3S0GFILESYSTEM00000B",
        slug: "filesystem",
        displayName: "Filesystem",
        description: "Read and write files in the shared workspace volume.",
        icon: "folder",
        spec: {
          kind: "package",
          env: [],
          package: {
            ecosystem: "npm",
            name: "@modelcontextprotocol/server-filesystem",
            version: "2026.1.14",
            args: ["/workspace"],
          },
          runtime: runtime("none", {
            mounts: [
              { type: "bind", source: "/srv/workspace", target: "/workspace", readOnly: false },
            ],
          }),
        },
        status: {
          state: "Ready",
          era: "legacy",
          protocolVersion: LEGACY_VERSION,
          containerName: "sb-a3f9c1-filesystem-1",
        },
        info: ["secure-filesystem-server", "0.9.2"],
        createdDaysAgo: 38,
      }),
      caps: {
        tools: [
          tool(
            "read_text_file",
            "Read a text file from the allowed directories.",
            {
              path: ["string", "File path.", true],
              head: ["integer", "Return only the first N lines."],
            },
            { readOnly: true },
          ),
          tool(
            "write_file",
            "Create a file or replace its content.",
            {
              path: ["string", "File path.", true],
              content: ["string", "New file content.", true],
            },
            { destructive: true, idempotent: true },
          ),
          tool(
            "edit_file",
            "Replace exact text spans in a file and return a diff.",
            {
              path: ["string", "File path.", true],
              edits: ["array", "Pairs of old text and new text.", true],
              dryRun: ["boolean", "Return the diff without writing."],
            },
            { destructive: true },
          ),
          tool(
            "list_directory",
            "List the entries of a directory.",
            {
              path: ["string", "Directory path.", true],
            },
            { readOnly: true },
          ),
          tool(
            "directory_tree",
            "Return a recursive tree of a directory as JSON.",
            {
              path: ["string", "Directory path.", true],
            },
            { readOnly: true },
          ),
          tool(
            "search_files",
            "Find files whose names match a glob pattern.",
            {
              path: ["string", "Directory to search.", true],
              pattern: ["string", "Glob pattern.", true],
            },
            { readOnly: true },
          ),
          tool(
            "move_file",
            "Move or rename a file.",
            {
              source: ["string", "Current path.", true],
              destination: ["string", "New path.", true],
            },
            { destructive: true },
          ),
          tool(
            "get_file_info",
            "Return size, times, and permissions of a file.",
            {
              path: ["string", "File path.", true],
            },
            { readOnly: true },
          ),
        ],
        prompts: [],
        resources: [],
        templates: [],
      },
      latencyMs: 35,
      weight: 12,
    },
    {
      server: server({
        id: "01JQ8M3S0GPOSTGRES0000000C",
        slug: "postgres",
        displayName: "Analytics DB",
        description: "Read-only SQL access to the analytics replica.",
        icon: "database",
        spec: {
          kind: "container-stdio",
          env: [{ name: "DATABASE_URL", secretId: "01JQ8M3S0GSECRETDBURL00000" }],
          container: { image: "ghcr.io/example/postgres-mcp:0.6.1", args: ["--read-only"] },
          runtime: runtime("network"),
        },
        status: {
          state: "Ready",
          era: "legacy",
          protocolVersion: LEGACY_VERSION,
          containerName: "sb-a3f9c1-postgres-3",
        },
        info: ["postgres-mcp", "0.6.1", "Postgres"],
        createdDaysAgo: 30,
      }),
      caps: {
        tools: [
          tool(
            "query",
            "Run a read-only SQL query and return the rows.",
            {
              sql: ["string", "SQL statement.", true],
              limit: ["integer", "Maximum rows, default 500."],
            },
            { readOnly: true },
          ),
          tool(
            "list_tables",
            "List the tables of a schema.",
            {
              schema: ["string", "Schema name, default public."],
            },
            { readOnly: true, idempotent: true },
          ),
          tool(
            "describe_table",
            "Return the columns, indexes, and row estimate of a table.",
            {
              table: ["string", "Table name, optionally schema-qualified.", true],
            },
            { readOnly: true, idempotent: true },
          ),
          tool(
            "explain",
            "Return the query plan of a SQL statement.",
            {
              sql: ["string", "SQL statement.", true],
              analyze: ["boolean", "Run the query to get actual timings."],
            },
            { readOnly: true },
          ),
        ],
        prompts: [
          prompt("summarize_table", "Summarize the content and quality of one table.", [
            ["table", "Table name.", true],
          ]),
        ],
        resources: [
          resource(
            "postgres://analytics/public/events",
            "events",
            "application/json",
            "Schema of the events table.",
          ),
          resource(
            "postgres://analytics/public/sessions",
            "sessions",
            "application/json",
            "Schema of the sessions table.",
          ),
          resource(
            "postgres://analytics/public/accounts",
            "accounts",
            "application/json",
            "Schema of the accounts table.",
          ),
        ],
        templates: [
          {
            uriTemplate: "postgres://analytics/{schema}/{table}",
            name: "Table schema",
            description: "Schema of any table in the replica.",
          },
        ],
      },
      latencyMs: 180,
      weight: 6,
    },
    {
      server: server({
        id: "01JQ8M3S0GFETCH00000000000",
        slug: "fetch",
        displayName: "Web fetch",
        description: "Fetch web pages and convert them to Markdown.",
        icon: "globe",
        spec: {
          kind: "package",
          env: [],
          package: {
            ecosystem: "pypi",
            name: "mcp-server-fetch",
            version: "2026.2.3",
            runtimeVersion: "python3.12",
            args: [],
          },
          runtime: runtime("network"),
        },
        status: {
          state: "Ready",
          era: "modern",
          protocolVersion: MODERN_VERSION,
          containerName: "sb-a3f9c1-fetch-2",
        },
        info: ["mcp-fetch", "2026.2.3"],
        createdDaysAgo: 38,
      }),
      caps: {
        tools: [
          tool(
            "fetch",
            "Fetch a URL and return its content as Markdown.",
            {
              url: ["string", "URL to fetch.", true],
              maxLength: ["integer", "Maximum characters to return."],
              startIndex: ["integer", "Character offset for continued reads."],
              raw: ["boolean", "Return the raw HTML."],
            },
            { readOnly: true, openWorld: true },
          ),
        ],
        prompts: [
          prompt("fetch", "Fetch a URL and extract its content.", [["url", "URL to fetch.", true]]),
        ],
        resources: [],
        templates: [],
      },
      latencyMs: 900,
      weight: 5,
    },
    {
      server: server({
        id: "01JQ8M3S0GPLAYWRIGHT00000E",
        slug: "playwright",
        displayName: "Browser",
        description: "Headless Chromium for page checks and screenshots.",
        icon: "image",
        spec: {
          kind: "container-http",
          env: [],
          container: {
            image: "mcr.microsoft.com/playwright/mcp:0.0.58",
            args: ["--headless", "--port", "8931"],
            port: 8931,
            path: "/mcp",
          },
          runtime: runtime("network", { memoryMiB: 2048, cpus: 2, readOnlyRootFs: false }),
        },
        status: {
          state: "Ready",
          era: "modern",
          protocolVersion: MODERN_VERSION,
          containerName: "sb-a3f9c1-playwright-4",
        },
        info: ["Playwright", "0.0.58"],
        createdDaysAgo: 12,
      }),
      caps: {
        tools: [
          tool(
            "browser_navigate",
            "Open a URL in the current tab.",
            {
              url: ["string", "URL to open.", true],
            },
            { openWorld: true },
          ),
          tool(
            "browser_snapshot",
            "Return the accessibility tree of the current page.",
            {},
            { readOnly: true },
          ),
          tool("browser_click", "Click an element of the page.", {
            element: ["string", "Description of the element.", true],
            ref: ["string", "Element reference from the snapshot.", true],
          }),
          tool("browser_type", "Type text into an editable element.", {
            element: ["string", "Description of the element.", true],
            ref: ["string", "Element reference from the snapshot.", true],
            text: ["string", "Text to type.", true],
            submit: ["boolean", "Press Enter after the text."],
          }),
          tool(
            "browser_take_screenshot",
            "Take a PNG screenshot of the page or an element.",
            {
              fullPage: ["boolean", "Capture the full scrollable page."],
            },
            { readOnly: true },
          ),
          tool(
            "browser_wait_for",
            "Wait for text to appear or for a time.",
            {
              text: ["string", "Text to wait for."],
              time: ["number", "Seconds to wait."],
            },
            { readOnly: true },
          ),
          tool(
            "browser_close",
            "Close the browser page.",
            {},
            { destructive: true, idempotent: true },
          ),
        ],
        prompts: [],
        resources: [],
        templates: [],
      },
      latencyMs: 1400,
      weight: 3,
    },
    {
      server: server({
        id: "01JQ8M3S0GLINEAR000000000F",
        slug: "linear",
        displayName: "Linear",
        description: "Issue tracking for the product team.",
        icon: "calendar",
        spec: {
          kind: "remote",
          env: [],
          remote: {
            url: "https://mcp.linear.app/mcp",
            transport: "streamable-http",
            headers: [],
            // A pre-registered OAuth client; the server waits for an admin sign-in.
            auth: {
              type: "oauth",
              clientId: "signalbox-linear",
              clientSecretId: "01JQ8M3S0GSECRETLINEAR0000",
            },
          },
        },
        status: {
          state: "NeedsAuth",
          reason: "Sign in required.",
          era: "modern",
          protocolVersion: MODERN_VERSION,
          changedAt: ago(42 * MINUTE),
          oauth: { signedIn: false },
        },
        info: ["linear-mcp", "2.1.0", "Linear"],
        createdDaysAgo: 20,
      }),
      caps: {
        tools: [
          tool(
            "list_my_issues",
            "List the issues assigned to the token owner.",
            {
              limit: ["integer", "Maximum issues."],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "get_issue",
            "Read one issue with its comments.",
            {
              id: ["string", "Issue ID or key, for example ENG-123.", true],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "create_issue",
            "Create an issue in a team.",
            {
              teamId: ["string", "Team ID.", true],
              title: ["string", "Issue title.", true],
              description: ["string", "Description in Markdown."],
              priority: ["integer", "0 none to 4 low."],
            },
            { openWorld: true },
          ),
          tool(
            "update_issue",
            "Change the state, assignee, or fields of an issue.",
            {
              id: ["string", "Issue ID.", true],
              stateId: ["string", "New workflow state."],
              assigneeId: ["string", "New assignee."],
            },
            { openWorld: true },
          ),
          tool(
            "search_issues",
            "Search issues by text.",
            {
              query: ["string", "Search text.", true],
            },
            { readOnly: true, openWorld: true },
          ),
        ],
        prompts: [],
        resources: [],
        templates: [],
      },
      latencyMs: 350,
      weight: 3,
    },
    {
      server: server({
        id: "01JQ8M3S0GSENTRY000000000G",
        slug: "sentry",
        displayName: "Sentry",
        description: "Error reports of the production apps. Stopped until the trial ends.",
        icon: "shield",
        enabled: false,
        spec: {
          kind: "remote",
          env: [],
          remote: {
            url: "https://mcp.sentry.dev/mcp",
            transport: "auto",
            headers: [{ name: "X-Sentry-Org", literal: "example" }],
            auth: { type: "bearer", secretId: "01JQ8M3S0GSECRETSENTRY0000" },
          },
        },
        status: { state: "Disabled", changedAt: ago(4 * DAY) },
        info: ["sentry-mcp", "0.21.0", "Sentry"],
        createdDaysAgo: 9,
      }),
      caps: {
        tools: [
          tool(
            "find_issues",
            "Find error issues by query.",
            {
              organization: ["string", "Organization slug.", true],
              query: ["string", "Sentry search query."],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "get_issue_details",
            "Read an issue with its latest event.",
            {
              issueId: ["string", "Issue ID.", true],
            },
            { readOnly: true, openWorld: true },
          ),
          tool(
            "resolve_issue",
            "Mark an issue as resolved.",
            {
              issueId: ["string", "Issue ID.", true],
            },
            { idempotent: true, openWorld: true },
          ),
        ],
        prompts: [],
        resources: [],
        templates: [],
      },
      latencyMs: 500,
      weight: 2,
    },
  ];
  // The filesystem server has one tool switched off, so the tools tab shows both states.
  /** The move tool of the filesystem server. */
  const moveTool = servers[1]?.caps.tools?.find((t) => t.name === "move_file");
  if (moveTool) {
    moveTool.enabled = false;
  }
  /** One server whose capability counts come from its cached definitions. */
  for (const entry of servers) {
    entry.server.capabilities.tools = entry.caps.tools?.length ?? 0;
    entry.server.capabilities.enabledTools = entry.caps.tools?.filter((t) => t.enabled).length ?? 0;
    entry.server.capabilities.prompts = entry.caps.prompts?.length ?? 0;
    entry.server.capabilities.resources = entry.caps.resources?.length ?? 0;
    entry.server.capabilities.templates = entry.caps.templates?.length ?? 0;
  }

  /** Profiles: the built-in default and three custom ones. */
  const profiles: Profile[] = [
    {
      id: "default",
      name: "Default",
      description: "",
      builtIn: true,
      rules: [{ kind: "all" }],
      signalboxTools: "off",
      createdAt: ago(45 * DAY),
      updatedAt: ago(45 * DAY),
    },
    {
      id: "01JQ8M3S0GPROFILECODING000",
      name: "Coding",
      description: "Repositories, the workspace, and the web for coding agents.",
      builtIn: false,
      rules: [
        { kind: "server", serverId: "01JQ8M3S0GGITHUB000000000A" },
        { kind: "server", serverId: "01JQ8M3S0GFILESYSTEM00000B" },
        { kind: "server", serverId: "01JQ8M3S0GFETCH00000000000" },
        { kind: "server", serverId: "01JQ8M3S0GLINEAR000000000F" },
      ],
      signalboxTools: "read",
      createdAt: ago(37 * DAY),
      updatedAt: ago(6 * DAY),
    },
    {
      id: "01JQ8M3S0GPROFILEDATA00000",
      name: "Data analysis",
      description: "Read-only database access and page fetches for notebooks.",
      builtIn: false,
      rules: [
        { kind: "server", serverId: "01JQ8M3S0GPOSTGRES0000000C" },
        { kind: "tool", serverId: "01JQ8M3S0GFETCH00000000000", toolName: "fetch" },
      ],
      signalboxTools: "off",
      createdAt: ago(29 * DAY),
      updatedAt: ago(29 * DAY),
    },
    {
      id: "01JQ8M3S0GPROFILEBROWSER00",
      name: "Browser checks",
      description: "Page checks in CI with read access to GitHub.",
      builtIn: false,
      rules: [
        { kind: "server", serverId: "01JQ8M3S0GPLAYWRIGHT00000E" },
        { kind: "tool", serverId: "01JQ8M3S0GGITHUB000000000A", toolName: "get_pull_request" },
        { kind: "tool", serverId: "01JQ8M3S0GGITHUB000000000A", toolName: "add_issue_comment" },
      ],
      signalboxTools: "off",
      createdAt: ago(11 * DAY),
      updatedAt: ago(11 * DAY),
    },
  ];

  /**
   * Clients: the built-in anonymous client, four agents, and one client that a Signalbox tool
   * created without a token.
   */
  const clients: Client[] = [
    {
      id: "anonymous",
      name: "Anonymous",
      description: "",
      profileId: "default",
      exposure: "direct",
      pinnedTools: [],
      tokenPrefix: "",
      createdAt: ago(45 * DAY),
    },
    {
      id: "01JQ8M3S0GCLIENTLAPTOP000",
      name: "Claude Code (laptop)",
      description: "Daily coding agent on the work laptop.",
      profileId: "01JQ8M3S0GPROFILECODING000",
      exposure: "direct",
      pinnedTools: [],
      tokenPrefix: "sb_Q7fK2",
      createdAt: ago(37 * DAY),
    },
    {
      id: "01JQ8M3S0GCLIENTCURSOR000",
      name: "Cursor",
      description: "",
      profileId: "01JQ8M3S0GPROFILECODING000",
      exposure: "direct",
      pinnedTools: [],
      tokenPrefix: "sb_mX93a",
      createdAt: ago(21 * DAY),
    },
    {
      id: "01JQ8M3S0GCLIENTNOTEBOOK0",
      name: "Analytics notebook",
      description: "Jupyter kernel on the analytics host.",
      profileId: "01JQ8M3S0GPROFILEDATA00000",
      exposure: "direct",
      pinnedTools: [],
      tokenPrefix: "sb_c0Lp8",
      createdAt: ago(28 * DAY),
    },
    {
      id: "01JQ8M3S0GCLIENTCI0000000",
      name: "CI page checks",
      description: "Nightly browser checks in the CI pipeline.",
      profileId: "01JQ8M3S0GPROFILEBROWSER00",
      exposure: "direct",
      pinnedTools: [],
      tokenPrefix: "sb_Zt4wE",
      createdAt: ago(11 * DAY),
    },
    {
      id: "01JQ8M3S0GCLIENTRELEASE00",
      name: "Release bot",
      description: "Created by Claude Code through the Signalbox tools; waits for a token.",
      profileId: "01JQ8M3S0GPROFILEBROWSER00",
      exposure: "direct",
      pinnedTools: [],
      tokenPrefix: "",
      createdAt: ago(2 * DAY),
    },
  ];

  /** Agents: two that still run, one idle for hours, and one offline for more than a day. */
  const agents: MockAgent[] = [
    {
      clientId: "01JQ8M3S0GCLIENTLAPTOP000",
      agentName: "claude-code",
      agentVersion: "2.4.1",
      era: "modern",
      protocolVersion: "2026-07-28",
      sourceIp: "192.168.1.20",
      weight: 6,
      quietForMs: 0,
    },
    {
      clientId: "01JQ8M3S0GCLIENTCURSOR000",
      agentName: "cursor",
      agentVersion: "1.9.3",
      era: "legacy",
      protocolVersion: "2025-11-25",
      sourceIp: "192.168.1.34",
      weight: 3,
      quietForMs: 0,
    },
    {
      clientId: "01JQ8M3S0GCLIENTNOTEBOOK0",
      agentName: "jupyter-mcp",
      agentVersion: "0.8.0",
      era: "legacy",
      protocolVersion: "2025-11-25",
      sourceIp: "10.0.4.12",
      weight: 2,
      quietForMs: 2 * HOUR + 14 * MINUTE,
    },
    {
      clientId: "01JQ8M3S0GCLIENTCI0000000",
      agentName: "ci-runner",
      agentVersion: "1.0.0",
      era: "modern",
      protocolVersion: "2026-07-28",
      sourceIp: "10.0.8.3",
      weight: 2,
      quietForMs: 30 * HOUR,
    },
  ];

  /** Secrets; OPENAI_API_KEY is unused, so its delete is allowed. */
  const secrets: MockSecret[] = [
    ["01JQ8M3S0GSECRETGITHUB0000", "GITHUB_TOKEN", 41],
    ["01JQ8M3S0GSECRETDBURL00000", "ANALYTICS_DATABASE_URL", 30],
    ["01JQ8M3S0GSECRETLINEAR0000", "LINEAR_CLIENT_SECRET", 20],
    ["01JQ8M3S0GSECRETSENTRY0000", "SENTRY_TOKEN", 9],
    ["01JQ8M3S0GSECRETOPENAI0000", "OPENAI_API_KEY", 3],
  ].map(([id, name, days]) => ({
    id: String(id),
    name: String(name),
    value: "mock-secret-value",
    createdAt: ago(Number(days) * DAY),
    updatedAt: ago(Number(days) * DAY),
  }));

  /** Admin activity of the last days, newest first. */
  const activity: ActivityEvent[] = (
    [
      [
        42 * MINUTE,
        "server.tool_updated",
        "server",
        "01JQ8M3S0GFILESYSTEM00000B",
        "Changed settings of move_file on Filesystem",
      ],
      [
        3 * HOUR,
        "server.restarted",
        "server",
        "01JQ8M3S0GPOSTGRES0000000C",
        "Server postgres restarted",
      ],
      [
        6 * DAY,
        "profile.updated",
        "profile",
        "01JQ8M3S0GPROFILECODING000",
        "Profile Coding updated",
      ],
      [4 * DAY, "server.stopped", "server", "01JQ8M3S0GSENTRY000000000G", "Server stopped"],
      [
        11 * DAY,
        "client.deleted",
        "client",
        "01JQ8M3S0GCLIENTOLDCI0000",
        "Client Old CI token deleted",
      ],
      [
        11 * DAY + HOUR,
        "client.created",
        "client",
        "01JQ8M3S0GCLIENTCI0000000",
        "Client CI page checks created",
      ],
      [
        11 * DAY + 2 * HOUR,
        "profile.created",
        "profile",
        "01JQ8M3S0GPROFILEBROWSER00",
        "Profile Browser checks created",
      ],
      [
        12 * DAY,
        "server.created",
        "server",
        "01JQ8M3S0GPLAYWRIGHT00000E",
        "Server playwright created",
      ],
      [20 * DAY, "server.created", "server", "01JQ8M3S0GLINEAR000000000F", "Server linear created"],
      [21 * DAY, "client.created", "client", "01JQ8M3S0GCLIENTCURSOR000", "Client Cursor created"],
    ] as const
  )
    .toSorted((a, b) => a[0] - b[0])
    .map(
      ([age, type, subjectType, subjectId, summary], index): ActivityEvent => ({
        id: `01JQ8M3S0GACTIVITY${String(index).padStart(8, "0")}`,
        at: ago(age),
        actor: "admin",
        type,
        subjectType,
        subjectId,
        summary,
      }),
    )
    .concat({
      // A client created the Release bot through the Signalbox tools, so the event has actor
      // `client` and the gateway names the client at the end of the summary.
      id: "01JQ8M3S0GACTIVITYSYSTOOL1",
      at: ago(2 * DAY),
      actor: "client",
      type: "client.created",
      subjectType: "client",
      subjectId: "01JQ8M3S0GCLIENTRELEASE00",
      summary: "Client Release bot created (by Claude Code (laptop))",
    })
    .toSorted((a, b) => b.at.localeCompare(a.at));

  return {
    servers,
    profiles,
    clients,
    agents,
    secrets,
    presets: {
      "01JQ8M3S0GGITHUB000000000A": [
        {
          id: "01JQ8M3S0GPRESETOPENISSUES",
          toolName: "list_issues",
          name: "list_open_issues",
          description: "List the open issues of a repository, newest first.",
          arguments: { state: "open" },
          createdAt: ago(9 * DAY),
          updatedAt: ago(9 * DAY),
        },
      ],
    },
    registries: [
      {
        id: "01JQ8M3S0GREGISTRYGHCR0000",
        registry: "ghcr.io",
        username: "octocat",
        secretId: "01JQ8M3S0GSECRETGITHUB0000",
        updatedAt: ago(12 * DAY),
      },
    ],
    settings: {
      clientAuthMode: "token",
      toolSeparator: "__",
      publicURL: "http://localhost:8080",
      extraAllowedHosts: [],
      payloadCapture: false,
      metricsEnabled: false,
      defaultCallTimeoutMs: 60_000,
    },
    docker: {
      mode: "socket",
      connected: true,
      engineVersion: "29.1.2",
      apiVersion: "1.52",
      lastError: "",
    },
    activity,
  };
}
