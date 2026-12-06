// Round-trip script for spike 5: it runs each payload through the generated
// Zod schema and through the running Go server, then prints both verdicts.
import { ValidateServerSpecBody } from "./gen/schemas";

// Case describes one round-trip payload under test.
type Case = {
  // id is the TDS spike label, from a to g.
  id: string;
  // label summarizes what the payload exercises.
  label: string;
  // body is the raw payload sent to both validators.
  body: unknown;
};

// baseContainer builds a valid container-stdio spec for mutation by cases.
function baseContainer(): Record<string, unknown> {
  // spec is the valid container-stdio starting point.
  const spec: Record<string, unknown> = {
    kind: "container-stdio",
    container: { image: "postgres:16", args: [] },
    env: [{ name: "PGDATA", literal: "/data" }],
    runtime: {
      cpus: 1,
      memoryMiB: 512,
      network: "none",
      mounts: [],
      readOnlyRootFs: true,
      keepDefaultCapabilities: false,
    },
  };
  return spec;
}

// cases holds the seven spike payloads from the task brief.
const cases: Case[] = [
  // aCase is the valid container-stdio spec.
  { id: "a", label: "valid container-stdio", body: baseContainer() },
  // bCase is the valid remote spec with bearer auth.
  {
    id: "b",
    label: "valid remote with bearer auth",
    body: {
      kind: "remote",
      remote: {
        url: "https://mcp.example.com/mcp",
        transport: "auto",
        headers: [],
        auth: { type: "bearer", secretId: "tok" },
      },
      env: [],
    },
  },
  // cBody omits container for a container-stdio kind.
  {
    id: "c",
    label: "missing container for container-stdio",
    body: { kind: "container-stdio", env: [] },
  },
  // dBody sets both literal and secretId on one env var.
  {
    id: "d",
    label: "env var with literal and secretId",
    body: {
      ...baseContainer(),
      env: [{ name: "X", literal: "a", secretId: "s" }],
    },
  },
  // eBody uses an env name that breaks the wizard name rule.
  {
    id: "e",
    label: "env name 1BAD",
    body: { ...baseContainer(), env: [{ name: "1BAD", literal: "x" }] },
  },
  // fBody uses a network value outside the enum.
  {
    id: "f",
    label: "runtime.network bridge",
    body: {
      ...baseContainer(),
      runtime: {
        cpus: 1,
        memoryMiB: 512,
        network: "bridge",
        mounts: [],
        readOnlyRootFs: true,
        keepDefaultCapabilities: false,
      },
    },
  },
  // gBody sends memoryMiB as a string.
  {
    id: "g",
    label: "memoryMiB as string",
    body: {
      ...baseContainer(),
      runtime: {
        cpus: 1,
        memoryMiB: "512",
        network: "none",
        mounts: [],
        readOnlyRootFs: true,
        keepDefaultCapabilities: false,
      },
    },
  },
];

// formatZodPath renders a Zod issue path in form-field style.
function formatZodPath(path: (string | number)[]): string {
  // out accumulates the rendered path segments.
  let out = "";
  for (const seg of path) {
    // seg is the current path segment under render.
    if (typeof seg === "number") {
      out += `[${seg}]`;
    } else if (out === "") {
      out = seg;
    } else {
      out += `.${seg}`;
    }
  }
  return out === "" ? "(root)" : out;
}

// HumaError names one problem-details error entry.
type HumaError = {
  // message is the human-readable failure.
  message?: string;
  // location is the Huma field path.
  location?: string;
};

// stripBody removes the leading body. prefix for form-field comparison.
function stripBody(location: string): string {
  // stripped is the location without the body prefix.
  const stripped = location.startsWith("body.") ? location.slice(5) : location;
  return stripped;
}

// runCase validates one payload with Zod and with the Go server.
async function runCase(c: Case): Promise<void> {
  // parsed is the local Zod verdict for the payload.
  const parsed = ValidateServerSpecBody.safeParse(c.body);
  // zodVerdict summarizes the Zod outcome and first issue path.
  let zodVerdict = "accept";
  if (!parsed.success) {
    // first is the first Zod issue for the report.
    const first = parsed.error.issues[0];
    zodVerdict = `reject issue=${formatZodPath(first.path as (string | number)[])}`;
  }
  // res is the Go server response for the payload.
  const res = await fetch("http://127.0.0.1:18085/api/v1/servers/validate", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(c.body),
  });
  // humaVerdict summarizes the server outcome and error locations.
  let humaVerdict = `status=${res.status}`;
  if (res.status !== 204) {
    // payload holds the parsed problem-details document.
    const payload = (await res.json()) as { errors?: HumaError[] };
    // locations lists each error location with its form-field mapping.
    const locations = (payload.errors ?? []).map(
      (e) => `${e.location ?? "?"} -> ${stripBody(e.location ?? "?")}`,
    );
    humaVerdict += ` locations=[${locations.join(", ")}]`;
  }
  console.log(`(${c.id}) ${c.label}\n  zod: ${zodVerdict}\n  huma: ${humaVerdict}`);
}

// main runs every case in definition order.
async function main(): Promise<void> {
  for (const c of cases) {
    // c is the case under test in this iteration.
    await runCase(c);
  }
}

await main();
