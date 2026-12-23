// Contract: the wizard helpers turn form state into the API request that the server accepts
// (`buildSpec` sends `[]` for empty arrays and drops the fields of other kinds), propose a valid
// slug from the source (`slugFromSource`), import `.env` text (`parseDotEnv`), flag exposed tool
// names above 64 characters (`longToolNames`), and report step errors by form field
// (`validateStep`, including the CPU and memory bounds and the gateway rules of `spec.go` that the
// generated schema lacks: port, path, reserved and duplicate names, one value source, the bearer
// secret), split a pasted argument line as a shell does (`splitTokens`), derive a readable display
// name from a slug (`readableName`), read a stored timeout of 0 as an
// empty field (`formFromServer`), and keep a pre-registered OAuth client through the Settings
// round trip (`formFromServer` then `buildSpec`), and turn a parsed snippet into form values
// whose secret-named env rows and headers ask for a secret (`formFromSnippet`). `buildSpec`
// sends a package runtime version only for its own ecosystem, and the Settings round trip keeps it
// and the full image variant. A new server keeps the default Linux capabilities. A dropped full
// variant moves the package back to the slim image, which lacks the tools it needs to install.
// A dropped OAuth client makes the gateway sign the server out on the next Settings save. A
// runtime version of the other ecosystem makes the save fail with a 422; a dropped one moves the
// server back to the default runtime.
// Defect: a `null` or missing array, a leftover field of another kind, or a wrong slug rule makes
// the create request fail with a 422 or creates a server the user did not configure; a wrong
// `.env` parse stores wrong values; a wrong length check hides a name that clients reject; a
// missing gateway rule lets Next pass and the test fails later with a 422 (A2); a wrong split
// turns a pasted argument line into wrong arguments (A11).
// No stronger test covers it: the Go tests check the API rules, not the browser form mapping.
import { describe, expect, it } from "vitest";
import type { Server } from "@/api/gen/signalbox";
import type { VarRow } from "./server-form";
import {
  buildSpec,
  defaultFormValues,
  formFromServer,
  formFromSnippet,
  longToolNames,
  parseDotEnv,
  readableName,
  slugFromSource,
  splitTokens,
  validateStep,
} from "./server-form";

describe("slugFromSource", () => {
  it("derives the slug from the image, package, or host", () => {
    expect(slugFromSource("container-stdio", "ghcr.io/acme/github-mcp:1.2")).toBe("github-mcp");
    expect(slugFromSource("container-http", "localhost:5000/team/Fetch_Tool@sha256:abc")).toBe(
      "fetch-tool",
    );
    expect(slugFromSource("remote", "https://mcp.notion.com/mcp")).toBe("mcp-notion-com");
  });

  it("drops the generic server start of an image or package name, but not of a host", () => {
    expect(slugFromSource("package", "@scope/server-everything")).toBe("everything");
    expect(slugFromSource("package", "mcp-server-time")).toBe("time");
    expect(slugFromSource("container-stdio", "acme/MCP_Server_Notes:2")).toBe("notes");
    expect(slugFromSource("package", "mcp-x-server")).toBe("mcp-x-server");
    expect(slugFromSource("package", "server")).toBe("server");
    expect(slugFromSource("remote", "https://server-a.example.com/mcp")).toBe(
      "server-a-example-com",
    );
  });

  it("removes a leading dash and cuts the slug at 32 characters", () => {
    expect(slugFromSource("package", "__private")).toBe("private");
    expect(slugFromSource("package", "a".repeat(40))).toBe("a".repeat(32));
  });
});

describe("parseDotEnv", () => {
  it("reads quoted, exported, and commented lines and reports invalid names with the line number", () => {
    /** Text with every supported form and two invalid lines. */
    const text = [
      "# comment",
      "",
      "PLAIN=one",
      "export EXPORTED=two",
      'DOUBLE="three words"',
      "SINGLE='four'",
      "INLINE=five # trailing",
      "EMPTY=",
      "1BAD=six",
      "no equals sign",
    ].join("\n");
    expect(parseDotEnv(text)).toEqual({
      vars: [
        { name: "PLAIN", value: "one" },
        { name: "EXPORTED", value: "two" },
        { name: "DOUBLE", value: "three words" },
        { name: "SINGLE", value: "four" },
        { name: "INLINE", value: "five" },
        { name: "EMPTY", value: "" },
      ],
      invalid: [
        { line: 9, text: "1BAD=six" },
        { line: 10, text: "no equals sign" },
      ],
    });
  });
});

describe("buildSpec", () => {
  it("sends empty arrays and drops the fields of other kinds", () => {
    /** Form state of a remote server that also holds stale container values. */
    const values = defaultFormValues("remote");
    values.spec.container.image = "stale:1";
    values.spec.env = [{ name: "STALE", literal: "x", secret: false, secretId: "" }];
    values.spec.remote.url = " https://example.com/mcp ";
    expect(buildSpec(values.spec)).toEqual({
      kind: "remote",
      env: [],
      remote: {
        url: "https://example.com/mcp",
        transport: "auto",
        headers: [],
        auth: { type: "none" },
      },
    });
  });

  it("builds a container-http spec with literal and secret variables, numbers, and defaults", () => {
    /** Form state of an HTTP container. */
    const values = defaultFormValues("container-http");
    values.spec.container.image = " img:1 ";
    values.spec.container.port = "8080";
    values.spec.container.args = ["-transport", " ", "http"];
    values.spec.env = [
      { name: "A", literal: "1", secret: false, secretId: "" },
      { name: "B", literal: "ignored", secret: true, secretId: "sec-1" },
    ];
    values.spec.runtime.mounts = [{ type: "bind", source: "/data", target: "/in", readOnly: true }];
    values.spec.package.name = "stale";
    expect(buildSpec(values.spec)).toEqual({
      kind: "container-http",
      env: [
        { name: "A", literal: "1" },
        { name: "B", secretId: "sec-1" },
      ],
      container: { image: "img:1", args: ["-transport", "http"], port: 8080, path: "/mcp" },
      runtime: {
        cpus: 1,
        memoryMiB: 1024,
        network: "network",
        mounts: [{ type: "bind", source: "/data", target: "/in", readOnly: true }],
        readOnlyRootFs: false,
        keepDefaultCapabilities: true,
      },
    });
  });

  it("sends empty args and no command or port for a bare container-stdio spec", () => {
    /** Form state of a stdio container with only an image. */
    const values = defaultFormValues("container-stdio");
    values.spec.container.image = "img:1";
    values.spec.container.port = "9";
    expect(buildSpec(values.spec).container).toEqual({ image: "img:1", args: [] });
  });

  it("never turns a blank CPU or memory field into 0", () => {
    /** Container form state with blank limits. */
    const values = defaultFormValues("container-stdio");
    values.spec.runtime.cpus = "";
    values.spec.runtime.memoryMiB = " ";
    /** Runtime block that the request would send. */
    const runtime = buildSpec(values.spec).runtime;
    expect([runtime?.cpus, runtime?.memoryMiB].map(Number.isNaN)).toEqual([true, true]);
  });

  it("defaults the package version to latest and sends empty args", () => {
    /** Form state of a package server with a blank version. */
    const values = defaultFormValues("package");
    values.spec.package = {
      ecosystem: "pypi",
      name: "mcp-server-time",
      version: "",
      runtimeVersion: "",
      imageVariant: "slim",
      args: [],
    };
    expect(buildSpec(values.spec).package).toEqual({
      ecosystem: "pypi",
      name: "mcp-server-time",
      version: "latest",
      args: [],
    });
  });

  it("sends a runtime version only when it belongs to the ecosystem", () => {
    /** Form state of a PyPI package server. */
    const values = defaultFormValues("package");
    values.spec.package = {
      ecosystem: "pypi",
      name: "pkg",
      version: "1.0",
      runtimeVersion: "python3.12",
      imageVariant: "slim",
      args: [],
    };
    expect(buildSpec(values.spec).package?.runtimeVersion).toBe("python3.12");
    // A Node.js version left from the npm card is not sent for a PyPI package.
    values.spec.package.runtimeVersion = "node24";
    expect(buildSpec(values.spec).package).not.toHaveProperty("runtimeVersion");
  });
});

describe("formFromServer", () => {
  /** Stored remote server with the default timeout and no auth. */
  const remoteServer: Server = {
    id: "id1",
    slug: "s",
    displayName: "S",
    description: "",
    icon: "",
    enabled: true,
    revision: 1,
    callTimeoutMs: 0,
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
    capabilities: {
      prompts: 0,
      resources: 0,
      templates: 0,
      tools: 0,
      enabledTools: 0,
      serverInfo: { name: "", version: "" },
    },
    status: {
      state: "Ready",
      healthy: true,
      reason: "",
      era: "",
      protocolVersion: "",
      changedAt: "2026-01-01T00:00:00Z",
      containerName: "",
    },
    spec: {
      kind: "remote",
      env: [],
      remote: { url: "https://x.test", transport: "auto", headers: [], auth: { type: "none" } },
    },
  };

  it("maps a stored timeout of 0 to an empty field and a value to seconds", () => {
    expect(formFromServer(remoteServer).callTimeoutSec).toBe("");
    expect(formFromServer({ ...remoteServer, callTimeoutMs: 45000 }).callTimeoutSec).toBe("45");
  });

  it("keeps the pre-registered OAuth client when the Settings form saves the spec again", () => {
    /** Stored OAuth server with a pre-registered client and client secret. */
    const server: Server = {
      ...remoteServer,
      spec: {
        kind: "remote",
        env: [],
        remote: {
          url: "https://x.test",
          transport: "auto",
          headers: [],
          auth: { type: "oauth", clientId: "pre-client", clientSecretId: "sec_1" },
        },
      },
    };
    expect(buildSpec(formFromServer(server).spec).remote?.auth).toEqual({
      type: "oauth",
      clientId: "pre-client",
      clientSecretId: "sec_1",
    });
  });

  it("keeps the runtime version and image variant when the Settings form saves the spec again", () => {
    /** Stored npm server with a Node.js version and the full image. */
    const server: Server = {
      ...remoteServer,
      spec: {
        kind: "package",
        env: [],
        package: {
          ecosystem: "npm",
          name: "pkg",
          version: "1.0",
          runtimeVersion: "node22",
          imageVariant: "full",
          args: [],
        },
      },
    };
    /** Package source that the Settings save sends. */
    const sent = buildSpec(formFromServer(server).spec).package;
    expect([sent?.runtimeVersion, sent?.imageVariant]).toEqual(["node22", "full"]);
  });
});

describe("longToolNames", () => {
  it("returns the exposed names above 64 characters", () => {
    /** Tool name that makes `srv__<name>` exactly 64 characters. */
    const exact = "t".repeat(59);
    expect(
      longToolNames("srv", "__", [{ name: exact }, { name: `${exact}x` }, { name: "short" }]),
    ).toEqual([`srv__${exact}x`]);
    expect(longToolNames("srv", "-", [{ name: "t".repeat(61) }])).toEqual([
      `srv-${"t".repeat(61)}`,
    ]);
  });
});

/** Returns a variable row with a literal value. */
function row(name: string, literal: string): VarRow {
  return { name, literal, secret: false, secretId: "" };
}

describe("validateStep", () => {
  it("reports step 2 and step 3 errors by field and checks the slug against taken slugs", () => {
    /** Form state with an invalid URL, an invalid variable name, and a taken slug. */
    const values = defaultFormValues("remote");
    values.spec.remote.url = "not a url";
    values.spec.remote.headers = [{ name: "Bad Name", literal: "v", secret: false, secretId: "" }];
    values.slug = " taken ";
    values.displayName = "";
    expect(Object.keys(validateStep(values, 2, ["taken"])).sort()).toEqual([
      "spec.remote.headers[0].name",
      "spec.remote.url",
    ]);
    expect(Object.keys(validateStep(values, 3, ["taken"])).sort()).toEqual(["displayName", "slug"]);
    values.slug = "free";
    expect(Object.keys(validateStep(values, 3, ["taken"]))).toEqual(["displayName"]);
  });

  it("rejects a blank, low, high, or fractional CPU and memory limit and accepts the Go bounds", () => {
    /** Container form state with a valid image. */
    const values = defaultFormValues("container-stdio");
    values.spec.container.image = "img:1";
    /** Returns the runtime fields that step 2 reports for one CPU and memory pair. */
    const invalid = (cpus: string, memoryMiB: string): string[] => {
      values.spec.runtime.cpus = cpus;
      values.spec.runtime.memoryMiB = memoryMiB;
      return Object.keys(validateStep(values, 2, [])).sort();
    };
    expect(invalid("", "")).toEqual(["spec.runtime.cpus", "spec.runtime.memoryMiB"]);
    expect(invalid("0.2", "127")).toEqual(["spec.runtime.cpus", "spec.runtime.memoryMiB"]);
    expect(invalid("8.5", "16385")).toEqual(["spec.runtime.cpus", "spec.runtime.memoryMiB"]);
    expect(invalid("1", "200.5")).toEqual(["spec.runtime.memoryMiB"]);
    expect(invalid("0.25", "128")).toEqual([]);
    expect(invalid("8", "16384")).toEqual([]);
  });

  it("checks the gateway rules of port, path, variable rows, headers, and bearer auth", () => {
    /** HTTP container with a valid image and the given port, path, and variable rows. */
    const container = (port: string, path: string, env: VarRow[] = []) => {
      const values = defaultFormValues("container-http");
      values.spec.container = { ...values.spec.container, image: "img:1", port, path };
      values.spec.env = env;
      return Object.keys(validateStep(values, 2, [])).sort();
    };
    expect(container("70000", "/mcp")).toEqual(["spec.container.port"]);
    expect(container("0", "/mcp")).toEqual(["spec.container.port"]);
    expect(container("", "/mcp")).toEqual(["spec.container.port"]);
    expect(container("65535", "")).toEqual([]);
    expect(container("1", "mcp")).toEqual(["spec.container.path"]);
    expect(container("1", "/mcp?x=1")).toEqual(["spec.container.path"]);
    // An empty row has an invalid name and no value; a secret row needs a selected secret; the
    // second of two equal names is a duplicate.
    expect(
      container("8080", "/mcp", [
        row("", ""),
        { ...row("TOKEN", ""), secret: true },
        row("A", "1"),
        row("A", "2"),
        row("a", "3"),
      ]),
    ).toEqual(["spec.env[0]", "spec.env[0].name", "spec.env[1]", "spec.env[3].name"]);

    /** Remote server with the given headers and auth type. */
    const remote = (headers: VarRow[], auth: "none" | "bearer" = "none") => {
      const values = defaultFormValues("remote");
      values.spec.remote.url = "https://mcp.example.com/mcp";
      values.spec.remote.headers = headers;
      values.spec.remote.auth.type = auth;
      return Object.keys(validateStep(values, 2, [])).sort();
    };
    expect(
      remote([
        row("Authorization", "Bearer x"),
        row("host", "x"),
        row("Mcp-Session-Id", "x"),
        row("X-Api-Key", "1"),
        row("x-api-key", "2"),
      ]),
    ).toEqual([
      "spec.remote.headers[0].name",
      "spec.remote.headers[1].name",
      "spec.remote.headers[2].name",
      "spec.remote.headers[4].name",
    ]);
    expect(remote([row("X-Trace", "1")])).toEqual([]);
    expect(remote([], "bearer")).toEqual(["spec.remote.auth.secretId"]);
  });

  it("requires the image of a container server although the generated schema allows an empty one", () => {
    expect(Object.keys(validateStep(defaultFormValues("container-stdio"), 2, []))).toEqual([
      "spec.container.image",
    ]);
  });
});

describe("splitTokens", () => {
  it("splits a pasted line into arguments with shell quoting", () => {
    expect(splitTokens("--port 8080\t--verbose\n")).toEqual(["--port", "8080", "--verbose"]);
    expect(splitTokens(`--name "hello world" 'a b' c\\ d`)).toEqual([
      "--name",
      "hello world",
      "a b",
      "c d",
    ]);
    expect(splitTokens(`--x="1 2" "say \\"hi\\"" "C:\\dir" ""`)).toEqual([
      "--x=1 2",
      'say "hi"',
      "C:\\dir",
      "",
    ]);
    expect(splitTokens("run \\\n  --rm")).toEqual(["run", "--rm"]);
    expect(splitTokens("  ")).toEqual([]);
  });
});

describe("readableName", () => {
  it("turns a slug into a capitalized name with spaces", () => {
    expect(readableName("server-everything")).toEqual("Server everything");
    expect(readableName("my__cool-server")).toEqual("My cool server");
    expect(readableName("")).toEqual("");
  });
});

describe("formFromSnippet", () => {
  it("asks for a secret for each name in secretEnv and keeps the other values as literals", () => {
    /** Values of a parsed `npx` snippet with one secret and one literal variable. */
    const values = formFromSnippet({
      kind: "package",
      slug: "github",
      displayName: "github",
      secretEnv: ["GITHUB_TOKEN"],
      warnings: null,
      spec: {
        kind: "package",
        package: {
          ecosystem: "npm",
          name: "@modelcontextprotocol/server-github",
          version: "",
          args: [],
        },
        env: [{ name: "GITHUB_TOKEN" }, { name: "LOG_LEVEL", literal: "debug" }],
        runtime: {
          cpus: 1,
          memoryMiB: 1024,
          network: "network",
          mounts: [],
          readOnlyRootFs: false,
          keepDefaultCapabilities: false,
        },
      },
    });
    expect(values.slug).toBe("github");
    expect(values.spec.kind).toBe("package");
    expect(values.spec.package.name).toBe("@modelcontextprotocol/server-github");
    expect(values.spec.env).toEqual([
      { name: "GITHUB_TOKEN", literal: "", secret: true, secretId: "" },
      { name: "LOG_LEVEL", literal: "debug", secret: false, secretId: "" },
    ]);
  });

  it("marks a secret-named remote header as a secret row", () => {
    /** Values of a parsed URL snippet with one secret header. */
    const values = formFromSnippet({
      kind: "remote",
      slug: "example-com",
      displayName: "example-com",
      secretEnv: ["X-Api-Key"],
      warnings: [],
      spec: {
        kind: "remote",
        remote: {
          url: "https://example.com/mcp",
          transport: "auto",
          headers: [{ name: "X-Api-Key" }],
          auth: { type: "none" },
        },
        env: [],
      },
    });
    expect(values.spec.remote.url).toBe("https://example.com/mcp");
    expect(values.spec.remote.headers).toEqual([
      { name: "X-Api-Key", literal: "", secret: true, secretId: "" },
    ]);
  });
});
