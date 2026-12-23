// Contract: `neededSecret` returns the ID of the one secret that the admin must fix, from the
// state, the reason text of the gateway (`internal/upstream` writes it), and the server spec. It
// returns undefined when no single secret is certain.
// Defect: "Update secret" opens the wrong secret, and the admin replaces a value that works.
// No stronger test covers it: the Go tests check the error, not this mapping, and no e2e spec has
// a server that waits for a secret.
import { describe, expect, it } from "vitest";
import type { Server } from "@/api/gen/signalbox";
import { neededSecret } from "./needed-secret";

/** Builds the state and spec of a server; the double sets only the fields that the function reads. */
const server = (state: string, reason: string, spec: object) =>
  ({ status: { state, reason }, spec: { env: null, ...spec } }) as unknown as Server;

/** Env list with a name that is also a header name. */
const ENV = [
  { name: "OTHER", secretId: "s-other" },
  { name: "TOKEN", secretId: "s-env" },
];

/** Remote source with every place of a secret. */
const REMOTE = {
  headers: [
    { name: "TOKEN", secretId: "s-header" },
    { name: "X-Team", literal: "a" },
  ],
  auth: { type: "bearer", secretId: "s-bearer", clientSecretId: "s-client" },
};

describe("neededSecret", () => {
  it.each([
    ['secret: env "TOKEN": secret not found', "s-env"],
    ['secret: header "TOKEN": secret not found', "s-header"],
    ["secret: auth: secret not found", "s-bearer"],
    ["secret: client secret: secret not found", "s-client"],
    ['secret: env "GONE": secret not found', undefined],
    ["secret: registry ghcr.io: secret not found", undefined],
    ["runtime limits are invalid", undefined],
  ])("reads the NeedsConfig reason %s", (reason, expected) => {
    expect(neededSecret(server("NeedsConfig", reason, { env: ENV, remote: REMOTE }))).toBe(
      expected,
    );
  });

  it("returns the rejected credential of NeedsAuth, and nothing for two secret headers", () => {
    expect(neededSecret(server("NeedsAuth", "", { remote: REMOTE }))).toBe("s-bearer");
    /** Remote source without a bearer token. */
    const headers = { ...REMOTE, auth: { type: "none" } };
    expect(neededSecret(server("NeedsAuth", "", { remote: headers }))).toBe("s-header");
    /** Second header with a secret value. */
    const second = { name: "X-Key", secretId: "s-key" };
    expect(
      neededSecret(
        server("NeedsAuth", "", { remote: { ...headers, headers: [...REMOTE.headers, second] } }),
      ),
    ).toBeUndefined();
  });

  it("returns nothing for a state that needs no secret", () => {
    expect(neededSecret(server("Ready", "", { env: ENV, remote: REMOTE }))).toBeUndefined();
  });
});
