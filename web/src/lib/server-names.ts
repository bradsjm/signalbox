import type { Server } from "@/api/gen/signalbox";

/**
 * Server ID of the built-in Signalbox tools in call records, call summaries, and live edges
 * (TDS 5.11.2). No server has this ID, so the UI shows it by name and links it nowhere.
 */
export const SIGNALBOX_SERVER_ID = "signalbox";

/** Display name of the built-in Signalbox tools wherever the UI shows a server name. */
export const SIGNALBOX_SERVER_NAME = "Signalbox tools";

/** Returns the name of each item by ID, for example of each client or profile. */
export function namesById(items: { id: string; name: string }[]): Map<string, string> {
  return new Map(items.map((item) => [item.id, item.name]));
}

/** Returns the display name of each server by ID, with the built-in Signalbox tools. */
export function serverNames(servers: Server[]): Map<string, string> {
  return new Map([
    [SIGNALBOX_SERVER_ID, SIGNALBOX_SERVER_NAME],
    ...servers.map((server): [string, string] => [server.id, server.displayName]),
  ]);
}
