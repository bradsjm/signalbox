/**
 * Contract: the import dialog shows each API validation error with the document item that it is
 * about (kind, name from the document, field path), and shows the preview lists in the order
 * Servers, Profiles, Clients, Registry credentials, Secrets without empty lists, each with its
 * created, then updated, then unchanged items, with action counts over all lists for the toast.
 * Defect: an error names the wrong item (index off by one, wrong name field, a secret name with a
 * dot or space cut short), a settings or file error looks like an item error, a list is shown in
 * the wrong order or empty, unchanged items come before changes, or the counts skip a list.
 * No stronger test covers this: the Go tests check the locations that the API returns, not how
 * the UI maps them to items; the e2e import step has no validation errors.
 */
import { describe, expect, it } from "vitest";
import type { ConfigImportPreview } from "@/api/gen/signalbox";
import { actionCounts, importErrorRows, previewGroups } from "./config-import";

/** Document with two items in each list; the errors below point into it. */
const DOCUMENT = {
  version: 1,
  servers: [{ slug: "alpha" }, { slug: "beta" }],
  profiles: [{ name: "Default" }, { name: "Limited" }],
  clients: [{ name: "laptop" }, { name: "ci" }],
  registries: [{ registry: "ghcr.io" }, { registry: "docker.io" }],
  secrets: ["api token", "db.password"],
};

describe("importErrorRows", () => {
  it("attaches each location to its item, name, and field", () => {
    const rows = importErrorRows(DOCUMENT, [
      { location: "body.document.servers[1].spec.env[0].secretName", message: "m1" },
      { location: "body.document.profiles[1].rules[2].server", message: "m2" },
      { location: "body.document.clients[0].profile", message: "m3" },
      { location: "body.document.registries[1].registry", message: "m4" },
      { location: "body.document.secrets[1]", message: "m5" },
      { location: "body.secretValues.db.password", message: "m6" },
      { location: "body.secretValues.api token", message: "m7" },
      { location: "body.document.settings.toolSeparator", message: "m8" },
      { location: "body.document.version", message: "m9" },
      { location: "body.document", message: "m10" },
      { location: "body", message: "m11" },
    ]);
    expect(rows).toEqual([
      {
        kind: "servers",
        name: "beta",
        index: 1,
        field: "spec.env[0].secretName",
        message: "m1",
      },
      { kind: "profiles", name: "Limited", index: 1, field: "rules[2].server", message: "m2" },
      { kind: "clients", name: "laptop", index: 0, field: "profile", message: "m3" },
      { kind: "registries", name: "docker.io", index: 1, field: "registry", message: "m4" },
      { kind: "secrets", name: "db.password", index: 1, field: "", message: "m5" },
      { kind: "secrets", name: "db.password", index: -1, field: "", message: "m6" },
      { kind: "secrets", name: "api token", index: -1, field: "", message: "m7" },
      { kind: "settings", name: "", index: -1, field: "toolSeparator", message: "m8" },
      { kind: "document", name: "", index: -1, field: "version", message: "m9" },
      { kind: "document", name: "", index: -1, field: "", message: "m10" },
      { kind: "document", name: "", index: -1, field: "", message: "m11" },
    ]);
  });

  it("returns an empty name when the document has no usable name at the index", () => {
    const rows = importErrorRows(
      { servers: [{ slug: 7 }], profiles: "not a list", clients: [null] },
      [
        { location: "body.document.servers[0].slug", message: "m1" },
        { location: "body.document.servers[5].slug", message: "m2" },
        { location: "body.document.profiles[0].name", message: "m3" },
        { location: "body.document.clients[0]", message: "m4" },
      ],
    );
    expect(rows.map((row) => [row.kind, row.name, row.index])).toEqual([
      ["servers", "", 0],
      ["servers", "", 5],
      ["profiles", "", 0],
      ["clients", "", 0],
    ]);
    // A file that is not an object has no item names at all.
    expect(
      importErrorRows([], [{ location: "body.document.servers[0].slug", message: "m" }])[0]?.name,
    ).toBe("");
  });
});

describe("previewGroups and actionCounts", () => {
  /** Preview with items in every list but registries, which is null, and profiles, which is empty. */
  const preview: ConfigImportPreview = {
    secrets: [
      { name: "api token", action: "unchanged" },
      { name: "new", action: "create" },
    ],
    clients: [{ name: "ci", action: "create" }],
    profiles: [],
    registries: null,
    servers: [
      { name: "alpha", action: "update" },
      { name: "beta", action: "unchanged" },
      { name: "gamma", action: "create" },
    ],
    missingSecrets: ["new"],
    errors: null,
  };

  it("lists the non-empty lists in display order, each with its changes first", () => {
    expect(
      previewGroups(preview).map((group) => [group.key, group.items.map((item) => item.name)]),
    ).toEqual([
      ["servers", ["gamma", "alpha", "beta"]],
      ["clients", ["ci"]],
      ["secrets", ["new", "api token"]],
    ]);
  });

  it("counts the actions over every list", () => {
    expect(actionCounts(preview)).toEqual({ create: 3, update: 1, unchanged: 2 });
  });
});
