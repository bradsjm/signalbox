// Contract: the preset form shows every top-level parameter of the base tool as optional, starts a
// new preset without schema defaults, and turns stored fixed arguments into form values that build
// back to the same arguments with their JSON types (numbers stay numbers, false and 0 stay set).
// Defect: a required parameter that blocks a preset which fixes only some values, a schema default
// that silently becomes a fixed value, a number saved as a string, or an edit that drops a stored
// value such as `false`, `0`, a list, or a nested object.
// No stronger existing test covers this: `schema-form.test.ts` covers the Try form, which keeps the
// required flags and fills schema defaults; the preset mapping changes both.
import { describe, expect, it } from "vitest";
import { buildArguments } from "@/features/try/schema-form";
import { presetFields, presetValues } from "./preset-form";

/** Base tool schema with each field kind, required parameters, and schema defaults. */
const SCHEMA = {
  type: "object",
  properties: {
    owner: { type: "string", default: "acme" },
    limit: { type: "integer", default: 30 },
    ratio: { type: "number" },
    draft: { type: "boolean", default: true },
    labels: { type: "array", items: { type: "string" } },
    ids: { type: "array", items: { type: "integer" } },
    filter: {
      type: "object",
      properties: { state: { type: "string" }, closed: { type: "boolean" } },
      required: ["state", "closed"],
    },
    extra: { oneOf: [{ type: "string" }, { type: "object" }] },
    level: { type: "integer", enum: [1, 2, 3], default: 1 },
    version: { const: "v1" },
  },
  required: ["owner", "limit", "draft", "filter"],
};

describe("presetFields and presetValues", () => {
  it("starts a new preset empty, without defaults, and builds no fixed argument", () => {
    const fields = presetFields(SCHEMA) ?? [];
    const built = buildArguments(fields, presetValues(fields, {}));
    expect(built).toEqual({ args: {}, errors: {} });
  });

  it("builds stored fixed arguments back unchanged, with their JSON types", () => {
    const fields = presetFields(SCHEMA) ?? [];
    const args = {
      owner: "octo",
      limit: 0,
      ratio: 1.5,
      draft: false,
      labels: ["bug", "ui"],
      ids: [7, 12],
      filter: { state: "open", closed: false },
      extra: { any: [1, "two"] },
      level: 2,
      version: "v1",
    };
    const built = buildArguments(fields, presetValues(fields, args));
    expect(built.errors).toEqual({});
    expect(built.args).toStrictEqual(args);
  });

  it("keeps the fixed arguments that the admin fills and omits the other parameters", () => {
    const fields = presetFields(SCHEMA) ?? [];
    const values = { ...presetValues(fields, {}), limit: "25", draft: true };
    expect(buildArguments(fields, values)).toEqual({
      args: { limit: 25, draft: true },
      errors: {},
    });
  });

  it("keeps the required parameters of a nested object that the admin fills", () => {
    const fields = presetFields(SCHEMA) ?? [];
    const values = { ...presetValues(fields, {}), filter: { state: "", closed: true } };
    expect(buildArguments(fields, values).errors).toEqual({ "filter.state": { code: "required" } });
  });

  it("returns no fields for a base tool without parameters", () => {
    expect(presetFields({ type: "object" })).toBeUndefined();
  });
});
