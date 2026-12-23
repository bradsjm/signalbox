/**
 * Mock of `POST /servers/parse-snippet` for `dev:mock`. It reads the simple forms of a snippet (a
 * URL, `npx`, `uvx`, and `docker run` with `-e` options) and gives no other behavior of the real
 * parser, so the mock stays small.
 */
import type { ContainerRuntime, ServerSpec, SnippetResult } from "@/api/gen/signalbox";
import { HttpError } from "./db";

/** Message of the 422 problem that the gateway returns for text it cannot read. */
const UNRECOGNIZED =
  "Signalbox did not recognize the snippet. Paste a docker run, npx, or uvx command, a URL, or an MCP JSON config.";

/** Pattern of env names whose values are secrets. */
const SECRET_NAME = /token|key|secret|password|(^|[^a-z])pat($|[^a-z])/i;

/** Returns the default container runtime of a parsed container spec. */
function runtime(): ContainerRuntime {
  return {
    cpus: 1,
    memoryMiB: 1024,
    network: "network",
    mounts: [],
    readOnlyRootFs: false,
    keepDefaultCapabilities: true,
  };
}

/** Splits text into words with single and double quotes. */
function words(text: string): string[] {
  return (text.match(/"[^"]*"|'[^']*'|\S+/g) ?? []).map((w) => w.replace(/^(["'])(.*)\1$/, "$2"));
}

/** Turns a source name into a slug, as the gateway does. */
function slug(name: string): string {
  return (
    name
      .toLowerCase()
      .replace(/[^a-z0-9-]+/g, "-")
      .replace(/^-+/, "")
      .slice(0, 32) || "server"
  );
}

/** Reads the pasted text into a server definition, or throws the 422 problem. */
export function parseSnippet(text: string): SnippetResult {
  /** Trimmed text. */
  const trimmed = text.trim();
  /** Words of the command. */
  const argv = words(trimmed);
  /** Env names that need a secret. */
  const secretEnv: string[] = [];
  /** Spec under construction. */
  let spec: ServerSpec;
  /** Source name for the slug. */
  let name: string;
  if (/^https?:\/\/\S+$/.test(trimmed)) {
    name = new URL(trimmed).hostname;
    spec = {
      kind: "remote",
      env: [],
      remote: { url: trimmed, transport: "auto", headers: [], auth: { type: "none" } },
    };
  } else if (argv[0] === "npx" || argv[0] === "uvx") {
    /** Package argument and the words after it. */
    const rest = argv
      .slice(1)
      .filter(
        (w, i, all) => !(w.startsWith("-") && all.slice(0, i).every((v) => v.startsWith("-"))),
      );
    /** Package with its version. */
    const [pkg = "", ...args] = rest;
    /** Position of the version separator. */
    const at = pkg.lastIndexOf("@");
    name = (at > 0 ? pkg.slice(0, at) : pkg).split("/").pop() ?? "";
    spec = {
      kind: "package",
      env: [],
      package: {
        ecosystem: argv[0] === "npx" ? "npm" : "pypi",
        name: at > 0 ? pkg.slice(0, at) : pkg,
        version: at > 0 ? pkg.slice(at + 1) : "",
        args,
      },
      runtime: runtime(),
    };
  } else if (argv[0] === "docker" && argv[1] === "run") {
    /** Env entries of the container. */
    const env: NonNullable<ServerSpec["env"]> = [];
    /** Index of the image word. */
    let i = 2;
    for (; i < argv.length && argv[i]?.startsWith("-"); i++) {
      if (argv[i] === "-e" || argv[i] === "--env") {
        /** Option value NAME or NAME=value. */
        const [n = "", v = ""] = (argv[++i] ?? "").split(/=(.*)/s);
        if (SECRET_NAME.test(n) || v === "") {
          env.push({ name: n });
          secretEnv.push(n);
        } else {
          env.push({ name: n, literal: v });
        }
      }
    }
    /** Image reference. */
    const image = argv[i] ?? "";
    name = (image.split("/").pop() ?? "").split("@")[0]?.split(":")[0] ?? "";
    spec = {
      kind: "container-stdio",
      env,
      container: { image, args: argv.slice(i + 1) },
      runtime: runtime(),
    };
  } else {
    throw new HttpError(422, "validation failed", [
      { location: "body.text", message: UNRECOGNIZED },
    ]);
  }
  if (name === "") {
    throw new HttpError(422, "validation failed", [
      { location: "body.text", message: UNRECOGNIZED },
    ]);
  }
  if (spec.kind !== "remote") {
    name = name.replace(/^(mcp[-_])?server[-_](?=.)/i, "");
  }
  return { kind: spec.kind, slug: slug(name), displayName: name, spec, secretEnv, warnings: [] };
}
