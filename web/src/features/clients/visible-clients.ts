import type { Client } from "@/api/gen/signalbox";

/** ID of the built-in anonymous client. */
export const ANONYMOUS_CLIENT_ID = "anonymous";

/**
 * Returns the clients that the UI shows and counts. The built-in anonymous client is included only
 * in client authentication mode `none`; in token mode it cannot connect, so it is left out.
 */
export function visibleClients(clients: Client[], clientAuthMode: string | undefined): Client[] {
  return clients.filter((client) => client.id !== ANONYMOUS_CLIENT_ID || clientAuthMode === "none");
}
