import type { Server } from "@/api/gen/signalbox";

/** Source of the secret in the reason of `NeedsConfig`, as `internal/upstream` writes it. */
const REASON = /^secret: (?:(env|header) "([^"]+)"|(auth)|(client secret)): /;

/**
 * Returns the ID of the secret whose value the admin must fix: the credential that the upstream
 * rejected (`NeedsAuth`), or the secret that the gateway could not read (`NeedsConfig`). It is
 * undefined when the server names no single secret, for example for a registry password.
 */
export function neededSecret(server: Pick<Server, "spec" | "status">): string | undefined {
  /** Source of the server. */
  const { env, remote } = server.spec;
  /** Header entries of a remote server. */
  const headers = remote?.headers ?? [];
  if (server.status.state === "NeedsAuth") {
    if (remote?.auth.type === "bearer") {
      return remote.auth.secretId;
    }
    /** Headers with a secret value; only a single one is certain to be the credential. */
    const secret = headers.filter((header) => header.secretId);
    return secret.length === 1 ? secret[0]?.secretId : undefined;
  }
  if (server.status.state !== "NeedsConfig") {
    return undefined;
  }
  /** Parts of the reason: the list and the name of an entry, the bearer token, or the OAuth secret. */
  const [, list, name, bearer, clientSecret] = REASON.exec(server.status.reason) ?? [];
  if (list) {
    return (list === "env" ? (env ?? []) : headers).find((entry) => entry.name === name)?.secretId;
  }
  return bearer ? remote?.auth.secretId : clientSecret ? remote?.auth.clientSecretId : undefined;
}
