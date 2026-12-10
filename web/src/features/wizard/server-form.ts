import type {
  CreateServerRequest,
  EnvVar,
  HeaderVar,
  Mount,
  RemoteAuth,
  Server,
  ServerSpec,
  SnippetResult,
  TestServerRequest,
  UpdateServerRequest,
} from "@/api/gen/signalbox";
import { CreateServerBody } from "@/api/gen/signalbox.zod";
import { issueText } from "@/lib/zod-check";

/** Server kinds in the order of the wizard cards. */
export const KINDS = ["container-stdio", "container-http", "package", "remote"] as const;

/** Source kind of a server. */
export type ServerKind = (typeof KINDS)[number];

/** Kind of a server as the UI shows it; the wizard has two card variants for npm and PyPI. */
export const KIND_LABELS: Record<ServerKind, string> = {
  "container-stdio": "Container stdio",
  "container-http": "Container HTTP",
  package: "Package",
  remote: "Remote",
};

/** Kind labels that the Servers grid filter offers, one for each kind that `kindLabel` returns. */
export const KIND_FILTERS = [
  "Container stdio",
  "Container HTTP",
  "npm package",
  "PyPI package",
  "Remote",
];

/** Label of a server kind for the Servers grid; a package shows its ecosystem. */
export function kindLabel(spec: Pick<ServerSpec, "kind" | "package">): string {
  if (spec.kind === "package") {
    return spec.package?.ecosystem === "pypi" ? "PyPI package" : "npm package";
  }
  return KIND_LABELS[spec.kind];
}

/** One environment variable or header row of the editor. */
export type VarRow = {
  /** Variable or header name. */
  name: string;
  /** Literal value; used while `secret` is false. */
  literal: string;
  /** True when the value comes from a secret. */
  secret: boolean;
  /** ID of the selected secret; used while `secret` is true. */
  secretId: string;
};

/** One mount row of the Advanced section. */
export type MountRow = {
  /** Bind mount or named volume. */
  type: "bind" | "volume";
  /** Host path or volume name. */
  source: string;
  /** Path inside the container. */
  target: string;
  /** True when the mount is read-only. */
  readOnly: boolean;
};

/** Spec fields of the form; numbers are strings while the user types. */
export type SpecValues = {
  /** Selected source kind. */
  kind: ServerKind;
  /** Image source of the container kinds. */
  container: {
    /** Image reference. */
    image: string;
    /** Command override tokens. */
    command: string[];
    /** Argument tokens. */
    args: string[];
    /** Container port as typed; used by the HTTP kind. */
    port: string;
    /** MCP path; used by the HTTP kind. */
    path: string;
  };
  /** Package source. */
  package: {
    /** Package ecosystem. */
    ecosystem: "npm" | "pypi";
    /** Package name. */
    name: string;
    /** Version or tag; blank means `latest`. */
    version: string;
    /** Argument tokens. */
    args: string[];
  };
  /** Remote source. */
  remote: {
    /** Endpoint URL. */
    url: string;
    /** Transport choice. */
    transport: "auto" | "streamable-http" | "sse";
    /**
     * Authentication type; for bearer, the secret ID; for OAuth, the
     * pre-registered client ID and the secret ID of its client secret
     * (blank without a pre-registered client).
     */
    auth: {
      type: "none" | "bearer" | "oauth";
      secretId: string;
      clientId: string;
      clientSecretId: string;
    };
    /** Custom header rows. */
    headers: VarRow[];
  };
  /** Environment variables of the container kinds. */
  env: VarRow[];
  /** Container limits and options. */
  runtime: {
    /** CPU limit as typed. */
    cpus: string;
    /** Memory limit in MiB as typed. */
    memoryMiB: string;
    /** Network access or none. */
    network: "network" | "none";
    /** Mount rows. */
    mounts: MountRow[];
    /** True for a read-only root filesystem. */
    readOnlyRootFs: boolean;
    /** User or UID:GID; blank uses the image default. */
    user: string;
    /** True to keep the default Linux capabilities. */
    keepDefaultCapabilities: boolean;
  };
};

/** All values of the wizard and the server Settings form. */
export type ServerFormValues = {
  /** Unique server identifier. */
  slug: string;
  /** Human-readable name. */
  displayName: string;
  /** Description. */
  description: string;
  /** Lucide icon name from the picker. */
  icon: string;
  /** Call timeout in seconds; empty means the default. */
  callTimeoutSec: string;
  /** IDs of the profiles that include the server. */
  profileIds: string[];
  /** Spec fields. */
  spec: SpecValues;
};

/** Returns the form values of a new server of one kind with the TDS defaults. */
export function defaultFormValues(kind: ServerKind = "container-stdio"): ServerFormValues {
  return {
    slug: "",
    displayName: "",
    description: "",
    icon: "server",
    callTimeoutSec: "",
    profileIds: [],
    spec: {
      kind,
      container: { image: "", command: [], args: [], port: "", path: "/mcp" },
      package: { ecosystem: "npm", name: "", version: "latest", args: [] },
      remote: {
        url: "",
        transport: "auto",
        auth: { type: "none", secretId: "", clientId: "", clientSecretId: "" },
        headers: [],
      },
      env: [],
      runtime: {
        cpus: "1",
        memoryMiB: "1024",
        network: "network",
        mounts: [],
        readOnlyRootFs: false,
        user: "",
        keepDefaultCapabilities: false,
      },
    },
  };
}

/** Returns the non-blank tokens of a token list, trimmed. */
function tokens(list: string[]): string[] {
  return list.map((token) => token.trim()).filter((token) => token !== "");
}

/** Converts variable rows to the API shape: a secret row sends `secretId`, a literal row `literal`. */
function varRows(rows: VarRow[]): (EnvVar & HeaderVar)[] {
  return rows.map((row) =>
    row.secret
      ? { name: row.name.trim(), ...(row.secretId ? { secretId: row.secretId } : {}) }
      : { name: row.name.trim(), ...(row.literal ? { literal: row.literal } : {}) },
  );
}

/**
 * Converts the remote auth form values to the API shape. Bearer sends its secret ID, OAuth its
 * pre-registered client ID and client secret ID; blank values are left out.
 */
function remoteAuth(auth: SpecValues["remote"]["auth"]): RemoteAuth {
  if (auth.type === "bearer") {
    return { type: "bearer", ...(auth.secretId ? { secretId: auth.secretId } : {}) };
  }
  if (auth.type === "oauth") {
    return {
      type: "oauth",
      ...(auth.clientId.trim() ? { clientId: auth.clientId.trim() } : {}),
      ...(auth.clientSecretId ? { clientSecretId: auth.clientSecretId } : {}),
    };
  }
  return { type: auth.type };
}

/** Converts a required number field to a number; a blank or non-numeric field becomes NaN, never 0. */
function numberField(text: string): number {
  return text.trim() === "" ? Number.NaN : Number(text);
}

/** Converts a number field to a number, or undefined for a blank field; text becomes NaN. */
function numberOrUndefined(text: string): number | undefined {
  return text.trim() === "" ? undefined : Number(text);
}

/**
 * Builds the API spec from the form state. It sends `[]` for every empty required array,
 * drops the source and runtime fields of the other kinds, and leaves blank optional fields out.
 */
export function buildSpec(values: SpecValues): ServerSpec {
  /** True for the kinds that run in a container. */
  const isContainer = values.kind !== "remote";
  /** Spec under construction with the fields every kind has. */
  const spec: ServerSpec = {
    kind: values.kind,
    env: isContainer ? varRows(values.env) : [],
  };
  if (values.kind === "container-stdio" || values.kind === "container-http") {
    /** Form values of the image source. */
    const c = values.container;
    spec.container = { image: c.image.trim(), args: tokens(c.args) };
    if (tokens(c.command).length > 0) {
      spec.container.command = tokens(c.command);
    }
    if (values.kind === "container-http") {
      spec.container.port = numberOrUndefined(c.port);
      spec.container.path = c.path.trim() === "" ? "/mcp" : c.path.trim();
    }
  }
  if (values.kind === "package") {
    /** Form values of the package source. */
    const p = values.package;
    spec.package = {
      ecosystem: p.ecosystem,
      name: p.name.trim(),
      version: p.version.trim() === "" ? "latest" : p.version.trim(),
      args: tokens(p.args),
    };
  }
  if (values.kind === "remote") {
    /** Form values of the remote source. */
    const r = values.remote;
    spec.remote = {
      url: r.url.trim(),
      transport: r.transport,
      headers: varRows(r.headers),
      auth: remoteAuth(r.auth),
    };
  }
  if (isContainer) {
    /** Form values of the container runtime. */
    const rt = values.runtime;
    spec.runtime = {
      cpus: numberField(rt.cpus),
      memoryMiB: numberField(rt.memoryMiB),
      network: rt.network,
      mounts: rt.mounts.map(
        (m): Mount => ({
          type: m.type,
          source: m.source.trim(),
          target: m.target.trim(),
          readOnly: m.readOnly,
        }),
      ),
      readOnlyRootFs: rt.readOnlyRootFs,
      keepDefaultCapabilities: rt.keepDefaultCapabilities,
      ...(rt.user.trim() === "" ? {} : { user: rt.user.trim() }),
    };
  }
  return spec;
}

/** Converts the timeout field in seconds to milliseconds, or undefined for the default. */
function timeoutMs(seconds: string): number | undefined {
  /** Seconds as a number, or undefined when blank. */
  const value = numberOrUndefined(seconds);
  return value === undefined ? undefined : Math.round(value * 1000);
}

/** Builds the create request from the form values. */
export function buildCreateBody(values: ServerFormValues, enabled: boolean): CreateServerRequest {
  return {
    slug: values.slug.trim(),
    displayName: values.displayName.trim(),
    description: values.description,
    icon: values.icon,
    enabled,
    callTimeoutMs: timeoutMs(values.callTimeoutSec),
    profileIds: values.profileIds,
    spec: buildSpec(values.spec),
  };
}

/** Builds the update request from the form values; the slug and the profile list do not change here. */
export function buildUpdateBody(values: ServerFormValues, enabled: boolean): UpdateServerRequest {
  return {
    displayName: values.displayName.trim(),
    description: values.description,
    icon: values.icon,
    enabled,
    callTimeoutMs: timeoutMs(values.callTimeoutSec),
    spec: buildSpec(values.spec),
  };
}

/** Builds the test request from the form values. */
export function buildTestBody(values: ServerFormValues): TestServerRequest {
  return {
    slug: values.slug.trim(),
    callTimeoutMs: timeoutMs(values.callTimeoutSec),
    spec: buildSpec(values.spec),
  };
}

/** Converts API variable rows to form rows. */
function rowsFromApi(vars: (EnvVar | HeaderVar)[] | null): VarRow[] {
  return (vars ?? []).map((v) => ({
    name: v.name,
    literal: v.literal ?? "",
    secret: Boolean(v.secretId),
    secretId: v.secretId ?? "",
  }));
}

/** Converts a stored server, or a server that a snippet describes, to form values. */
export function formFromServer(
  server: Pick<Server, "slug" | "displayName" | "description" | "icon" | "callTimeoutMs" | "spec">,
): ServerFormValues {
  /** Defaults that fill the fields of the kinds the server does not use. */
  const values = defaultFormValues(server.spec.kind);
  /** Stored spec. */
  const spec = server.spec;
  values.slug = server.slug;
  values.displayName = server.displayName;
  values.description = server.description;
  values.icon = server.icon || "server";
  values.callTimeoutSec = server.callTimeoutMs > 0 ? String(server.callTimeoutMs / 1000) : "";
  values.spec.env = rowsFromApi(spec.env);
  if (spec.container) {
    values.spec.container = {
      image: spec.container.image,
      command: spec.container.command ?? [],
      args: spec.container.args ?? [],
      port: spec.container.port ? String(spec.container.port) : "",
      path: spec.container.path || "/mcp",
    };
  }
  if (spec.package) {
    values.spec.package = {
      ecosystem: spec.package.ecosystem,
      name: spec.package.name,
      version: spec.package.version,
      args: spec.package.args ?? [],
    };
  }
  if (spec.remote) {
    values.spec.remote = {
      url: spec.remote.url,
      transport: spec.remote.transport,
      auth: {
        type: spec.remote.auth.type,
        secretId: spec.remote.auth.secretId ?? "",
        clientId: spec.remote.auth.clientId ?? "",
        clientSecretId: spec.remote.auth.clientSecretId ?? "",
      },
      headers: rowsFromApi(spec.remote.headers),
    };
  }
  if (spec.runtime) {
    values.spec.runtime = {
      cpus: String(spec.runtime.cpus),
      memoryMiB: String(spec.runtime.memoryMiB),
      network: spec.runtime.network,
      mounts: (spec.runtime.mounts ?? []).map((m) => ({ ...m })),
      readOnlyRootFs: spec.runtime.readOnlyRootFs,
      user: spec.runtime.user ?? "",
      keepDefaultCapabilities: spec.runtime.keepDefaultCapabilities,
    };
  }
  return values;
}

/**
 * Converts a parsed snippet to wizard form values. Each env variable and header that the snippet
 * names in `secretEnv` becomes a secret row without a selected secret, so step 2 asks for one.
 */
export function formFromSnippet(result: SnippetResult): ServerFormValues {
  /** Form values of the server that the snippet describes. */
  const values = formFromServer({
    slug: result.slug,
    displayName: result.displayName,
    description: "",
    icon: "",
    callTimeoutMs: 0,
    spec: result.spec,
  });
  /** Names whose values must come from a secret. */
  const secretNames = new Set(result.secretEnv ?? []);
  /** Marks the rows that need a secret. */
  const markSecrets = (rows: VarRow[]) =>
    rows.map((row) =>
      secretNames.has(row.name) ? { ...row, literal: "", secret: true, secretId: "" } : row,
    );
  values.spec.env = markSecrets(values.spec.env);
  values.spec.remote.headers = markSecrets(values.spec.remote.headers);
  return values;
}

/** Characters that a slug cannot contain. */
const SLUG_INVALID = /[^a-z0-9-]+/g;

/**
 * Proposes a slug from the source field: the image name without registry, namespace, tag, and
 * digest; the package name without scope; or the host of a remote URL with dots as dashes. The
 * result is lower case, has every run of invalid characters replaced by one `-`, has no leading
 * `-`, and has at most 32 characters.
 */
export function slugFromSource(kind: ServerKind, source: string): string {
  /** Trimmed source text. */
  const text = source.trim();
  /** Part of the source that names the server before sanitizing. */
  let name = text;
  if (kind === "remote") {
    try {
      name = new URL(text).hostname;
    } catch {
      name = text;
    }
  } else {
    name = text.slice(text.lastIndexOf("/") + 1);
    if (kind !== "package") {
      name = name.split("@")[0] ?? "";
      name = name.split(":")[0] ?? "";
    }
  }
  return name.toLowerCase().replace(SLUG_INVALID, "-").replace(/^-+/, "").slice(0, 32);
}

/** Result of reading `.env` text. */
export type DotEnvResult = {
  /** Valid variables in file order. */
  vars: { name: string; value: string }[];
  /** Lines whose name is not a valid variable name, with their 1-based line number. */
  invalid: { line: number; text: string }[];
};

/** Pattern of a valid environment variable name. */
const ENV_NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;

/**
 * Parses `.env` text. It ignores blank lines and lines that start with `#`, accepts an `export `
 * prefix, removes one pair of single or double quotes around a value, and cuts an unquoted value
 * at ` #`. A line with an invalid name or without `=` goes to `invalid` with its line number.
 */
export function parseDotEnv(text: string): DotEnvResult {
  /** Result under construction. */
  const result: DotEnvResult = { vars: [], invalid: [] };
  /** One line with its index. */
  for (const [index, raw] of text.split(/\r?\n/).entries()) {
    /** Line without surrounding space and the `export ` prefix. */
    const line = raw.trim().replace(/^export\s+/, "");
    if (line === "" || line.startsWith("#")) {
      continue;
    }
    /** Offset of the first `=`, or -1. */
    const eq = line.indexOf("=");
    /** Name before the `=`. */
    const name = (eq < 0 ? line : line.slice(0, eq)).trim();
    if (eq < 0 || !ENV_NAME.test(name)) {
      result.invalid.push({ line: index + 1, text: raw.trim() });
      continue;
    }
    /** Value after the `=`, trimmed. */
    let value = line.slice(eq + 1).trim();
    /** First character of the value, which opens a quoted value. */
    const quote = value[0];
    if ((quote === '"' || quote === "'") && value.length >= 2 && value.endsWith(quote)) {
      value = value.slice(1, -1);
    } else {
      /** Offset of an inline comment in an unquoted value. */
      const hash = value.search(/\s#/);
      value = (hash < 0 ? value : value.slice(0, hash)).trim();
    }
    result.vars.push({ name, value });
  }
  return result;
}

/** Longest tool name that every MCP client accepts. */
const MAX_TOOL_NAME = 64;

/** Returns the exposed names `<slug><separator><tool>` that are longer than 64 characters, in tool order. */
export function longToolNames(
  slug: string,
  separator: string,
  tools: { name: string }[],
): string[] {
  return tools
    .map((tool) => `${slug}${separator}${tool.name}`)
    .filter((name) => name.length > MAX_TOOL_NAME);
}

/** Wizard step number: 1 Source, 2 Configuration, 3 Identity and access, 4 Test and create. */
export type WizardStep = 1 | 2 | 3 | 4;

/** Returns the form field name for an API error location after `fieldErrors` removed `body.`. */
export function formFieldName(location: string): string {
  return location === "callTimeoutMs" ? "callTimeoutSec" : location;
}

/** Returns the form field name of a schema issue path, with array indexes in brackets. */
function fieldName(path: readonly PropertyKey[]): string {
  return formFieldName(
    path.reduce<string>(
      (acc, part) =>
        typeof part === "number"
          ? `${acc}[${part}]`
          : acc === ""
            ? String(part)
            : `${acc}.${String(part)}`,
      "",
    ),
  );
}

/** Returns the wizard step that owns a form field. */
export function stepOfField(field: string): WizardStep {
  if (field === "spec.kind") {
    return 1;
  }
  return field.startsWith("spec") ? 2 : 3;
}

/** Messages for formats that only the field can explain, by field name pattern. */
function formatMessage(field: string): string {
  if (field.endsWith("url")) {
    return "Enter a full URL, for example https://example.com/mcp.";
  }
  if (field === "slug") {
    return "Use lower-case letters, digits, and dashes, starting with a letter or digit, up to 32 characters.";
  }
  if (/^spec\.env\[\d+\]\.name$/.test(field)) {
    return "Use letters, digits, and underscores, without a leading digit.";
  }
  if (/^spec\.remote\.headers\[\d+\]\.name$/.test(field)) {
    return "Use letters, digits, and dashes only.";
  }
  return "Enter a valid value.";
}

/** Smallest CPU limit that the API accepts (`docker.MinCPUs`). */
const MIN_CPUS = 0.25;

/** Largest CPU limit that the API accepts (`docker.MaxCPUs`). */
const MAX_CPUS = 8;

/** Smallest memory limit in MiB that the API accepts (`docker.MinMemoryMiB`). */
const MIN_MEMORY_MIB = 128;

/** Largest memory limit in MiB that the API accepts (`docker.MaxMemoryMiB`). */
const MAX_MEMORY_MIB = 16384;

/**
 * Checks the CPU and memory limits of a container kind against the Go limits. The generated
 * schema has no bounds for them, and a blank field must not pass as 0.
 */
function runtimeErrors(values: ServerFormValues): Record<string, string> {
  /** Messages under construction. */
  const errors: Record<string, string> = {};
  if (values.spec.kind === "remote") {
    return errors;
  }
  /** Parsed CPU limit, NaN when blank or not a number. */
  const cpus = numberField(values.spec.runtime.cpus);
  if (!(cpus >= MIN_CPUS && cpus <= MAX_CPUS)) {
    errors["spec.runtime.cpus"] = `Enter ${MIN_CPUS} to ${MAX_CPUS}.`;
  }
  /** Parsed memory limit, NaN when blank or not a number. */
  const memory = numberField(values.spec.runtime.memoryMiB);
  if (!(Number.isInteger(memory) && memory >= MIN_MEMORY_MIB && memory <= MAX_MEMORY_MIB)) {
    errors["spec.runtime.memoryMiB"] =
      `Enter a whole number from ${MIN_MEMORY_MIB} to ${MAX_MEMORY_MIB}.`;
  }
  return errors;
}

/**
 * Checks the OAuth rules of a remote server that the generated schema cannot express, at the
 * field locations of the API: OAuth needs Auto or Streamable HTTP, and a client secret needs a
 * client ID.
 */
function oauthErrors(values: ServerFormValues): Record<string, string> {
  /** Messages under construction. */
  const errors: Record<string, string> = {};
  /** Remote source fields of the form. */
  const remote = values.spec.remote;
  if (values.spec.kind !== "remote" || remote.auth.type !== "oauth") {
    return errors;
  }
  if (remote.transport === "sse") {
    errors["spec.remote.transport"] = "OAuth requires Auto or Streamable HTTP.";
  }
  if (remote.auth.clientSecretId && remote.auth.clientId.trim() === "") {
    errors["spec.remote.auth.clientId"] = "Enter the client ID of the client secret.";
  }
  return errors;
}

/** Required text fields of the selected kind that the generated schema leaves optional. */
function requiredFields(values: ServerFormValues): [string, string][] {
  /** Spec fields of the form. */
  const spec = values.spec;
  switch (spec.kind) {
    case "container-stdio":
      return [["spec.container.image", spec.container.image]];
    case "container-http":
      return [
        ["spec.container.image", spec.container.image],
        ["spec.container.port", spec.container.port],
      ];
    case "package":
      return [["spec.package.name", spec.package.name]];
    case "remote":
      return [["spec.remote.url", spec.remote.url]];
  }
}

/**
 * Validates the fields of one wizard step with the generated create schema and returns the
 * message of each invalid field by field name. Step 2 covers `spec.*`; step 3 covers the rest and
 * checks the slug against `takenSlugs`.
 */
export function validateStep(
  values: ServerFormValues,
  step: 2 | 3,
  takenSlugs: readonly string[],
): Record<string, string> {
  /** Messages under construction. */
  const errors: Record<string, string> = {};
  /** Parse result of the request that the form would send. */
  const parsed = CreateServerBody.safeParse(buildCreateBody(values, false));
  if (!parsed.success) {
    /** One schema issue. */
    for (const issue of parsed.error.issues) {
      /** Form field of the issue. */
      const field = fieldName(issue.path);
      if (stepOfField(field) === step && !(field in errors)) {
        // The schema bound is in milliseconds, so the seconds field names its own unit.
        errors[field] =
          field === "callTimeoutSec"
            ? "Enter 1 or more seconds."
            : issueText(issue as Parameters<typeof issueText>[0], formatMessage(field));
      }
    }
  }
  if (step === 2) {
    Object.assign(errors, runtimeErrors(values), oauthErrors(values));
    /** Required field and its text. */
    for (const [field, text] of requiredFields(values)) {
      if (text.trim() === "" && !(field in errors)) {
        errors[field] = "Enter a value.";
      }
    }
  } else {
    if (takenSlugs.includes(values.slug.trim())) {
      errors.slug = "Slug is already in use. Choose another slug.";
    }
    if (values.slug.trim() === "" && !errors.slug) {
      errors.slug = "Enter a value.";
    }
  }
  return errors;
}
