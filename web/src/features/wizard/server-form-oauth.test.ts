// Contract: step 2 of `validateStep` blocks the OAuth specs that the API rejects, at the field
// locations of the API: OAuth on the Legacy SSE transport (`spec.remote.transport`) and a client
// secret without a client ID (`spec.remote.auth.clientId`). Other auth types keep Legacy SSE.
// Defect: without the check, the wizard continues to a create request that fails with the internal
// Go message; a check that ignores the auth type blocks valid bearer servers on Legacy SSE.
// No stronger test covers it: the Go tests check the API rules, not the browser form checks.
import { describe, expect, it } from "vitest";
import { defaultFormValues, type ServerFormValues, validateStep } from "./server-form";

/** Returns valid remote form values with one auth type, transport, and pre-registered client. */
function remote(
  type: "none" | "bearer" | "oauth",
  transport: "auto" | "streamable-http" | "sse",
  clientId = "",
  clientSecretId = "",
): ServerFormValues {
  /** Remote form values with a valid URL. */
  const values = defaultFormValues("remote");
  values.spec.remote.url = "https://mcp.example.test/mcp";
  values.spec.remote.transport = transport;
  values.spec.remote.auth = { type, secretId: "", clientId, clientSecretId };
  return values;
}

/** Returns the sorted field names that step 2 reports. */
const step2 = (values: ServerFormValues) => Object.keys(validateStep(values, 2, [])).sort();

describe("validateStep OAuth rules", () => {
  it("reports OAuth on Legacy SSE at the transport field and accepts the other transports", () => {
    expect(step2(remote("oauth", "sse"))).toEqual(["spec.remote.transport"]);
    expect(step2(remote("oauth", "auto"))).toEqual([]);
    expect(step2(remote("oauth", "streamable-http"))).toEqual([]);
    expect(step2(remote("none", "sse"))).toEqual([]);
  });

  it("reports a client secret without a client ID at the client ID field", () => {
    expect(step2(remote("oauth", "auto", "", "sec_1"))).toEqual(["spec.remote.auth.clientId"]);
    expect(step2(remote("oauth", "auto", "   ", "sec_1"))).toEqual(["spec.remote.auth.clientId"]);
    expect(step2(remote("oauth", "auto", "client-1", "sec_1"))).toEqual([]);
    expect(step2(remote("oauth", "auto", "client-1", ""))).toEqual([]);
  });
});
