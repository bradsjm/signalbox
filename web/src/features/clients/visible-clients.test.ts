/**
 * Contract: `visibleClients` leaves the built-in anonymous client out of every client grid and
 * count unless client authentication is `none` (TDS 5.5.2).
 * Defect: a profile summary or a Clients column that counts the anonymous client in token mode,
 * where it cannot connect, shows a client that does not exist for the user.
 * No stronger test exists: the Go tests cover the anonymous principal, not what the UI lists.
 */
import { describe, expect, it } from "vitest";
import type { Client } from "@/api/gen/signalbox";
import { visibleClients } from "./visible-clients";

/** Builds a client with the given ID. */
const client = (id: string): Client => ({
  createdAt: "2026-01-01T00:00:00Z",
  description: "",
  id,
  name: id,
  profileId: "default",
  exposure: "direct",
  pinnedTools: [],
  tokenPrefix: "",
});

describe("visibleClients", () => {
  /** The anonymous client and one named client. */
  const all = [client("anonymous"), client("c1")];

  it("leaves out the anonymous client in token mode and while settings are unknown", () => {
    expect(visibleClients(all, "token").map((c) => c.id)).toEqual(["c1"]);
    expect(visibleClients(all, undefined).map((c) => c.id)).toEqual(["c1"]);
  });

  it("keeps the anonymous client in mode none", () => {
    expect(visibleClients(all, "none").map((c) => c.id)).toEqual(["anonymous", "c1"]);
  });
});
