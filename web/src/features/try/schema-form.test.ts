// Contract: the Try runner form maps each JSON Schema property to the right field kind, prefills
// schema defaults, omits empty optional values, and reports each invalid value at its field path.
// Defect: a wrong kind (for example a union rendered as a text input), a dropped default, an empty
// optional value sent to the tool, or an off-by-one bound check.
// No stronger existing test covers this: the form model is new; `schema-params.ts` only lists
// top-level parameters for display.
import { describe, expect, it } from "vitest";
import {
  buildArguments,
  type FieldModel,
  fieldsOf,
  initialValues,
  rootJsonArguments,
  stringsSchema,
} from "./schema-form";

/** Returns the fields of a schema with one property `p` of the given schema. */
function one(property: Record<string, unknown>, required = false): FieldModel[] {
  return fieldsOf({
    type: "object",
    properties: { p: property },
    required: required ? ["p"] : [],
  }) as FieldModel[];
}

describe("fieldsOf", () => {
  it.each([
    [{ type: "string" }, "string"],
    [{ type: ["string", "null"] }, "string"],
    [{ type: ["string", "number"] }, "json"],
    [{ enum: ["a", "b"] }, "string"],
    [{ type: "string", enum: [1, 2] }, "json"],
    [{ type: "integer" }, "number"],
    [{ type: "number" }, "number"],
    [{ type: "boolean" }, "boolean"],
    [{ type: "array", items: { type: "string" } }, "list"],
    [{ type: "array", items: { type: "integer" } }, "list"],
    [{ type: "array", items: { enum: ["x", "y"] } }, "list"],
    [{ type: "array", items: { type: "object", properties: { a: {} } } }, "json"],
    [{ type: "array", items: { anyOf: [{ type: "string" }] } }, "json"],
    [{ type: "array" }, "json"],
    [{ type: "object", properties: { a: { type: "string" } } }, "object"],
    [{ properties: { a: { type: "string" } } }, "object"],
    [{ type: "object" }, "json"],
    [{ type: "object", additionalProperties: { type: "string" } }, "json"],
    [{ oneOf: [{ type: "string" }] }, "json"],
    [{ anyOf: [{ type: "string" }] }, "json"],
    [{ allOf: [{ type: "string" }] }, "json"],
    [{ $ref: "#/$defs/x" }, "json"],
    [{ type: "string", const: "x" }, "json"],
    [{}, "json"],
  ])("maps %j to %s", (property, kind) => {
    expect(one(property)[0]?.kind).toBe(kind);
  });

  it("returns undefined for an object schema without properties", () => {
    expect(fieldsOf({ type: "object" })).toBeUndefined();
    expect(fieldsOf({ type: "object", properties: {} })).toBeUndefined();
  });

  it("keeps property order, required flags, titles, and nested paths", () => {
    const fields = fieldsOf({
      type: "object",
      properties: {
        b: { type: "string", title: "Bee" },
        a: { type: "object", properties: { c: { type: "number" } }, required: ["c"] },
      },
      required: ["a"],
    }) as FieldModel[];
    expect(fields.map((field) => [field.name, field.label, field.required])).toEqual([
      ["b", "Bee", false],
      ["a", "a", true],
    ]);
    const nested = fields[1];
    expect(nested?.kind === "object" ? nested.fields.map((f) => [f.path, f.required]) : []).toEqual(
      [["a.c", true]],
    );
  });
});

describe("initialValues", () => {
  it("prefills schema defaults and empty values", () => {
    const fields = fieldsOf({
      type: "object",
      properties: {
        s: { type: "string", default: "x" },
        n: { type: "integer", default: 5 },
        b: { type: "boolean" },
        rb: { type: "boolean" },
        l: { type: "array", items: { type: "number" }, default: [1, 2] },
        j: { anyOf: [{ type: "string" }], default: { k: 1 } },
        o: { type: "object", properties: { t: { type: "string" } } },
      },
      required: ["rb"],
    }) as FieldModel[];
    expect(initialValues(fields)).toEqual({
      s: "x",
      n: "5",
      b: undefined,
      rb: false,
      l: ["1", "2"],
      j: '{\n  "k": 1\n}',
      o: { t: "" },
    });
  });
});

describe("buildArguments", () => {
  it("omits empty optional values and keeps set ones", () => {
    const fields = fieldsOf({
      type: "object",
      properties: {
        s: { type: "string" },
        n: { type: "number" },
        b: { type: "boolean" },
        l: { type: "array", items: { type: "string" } },
        o: { type: "object", properties: { t: { type: "string" } }, required: ["t"] },
        j: { type: "object" },
        f: { type: "boolean" },
      },
    }) as FieldModel[];
    const { args, errors } = buildArguments(fields, {
      s: "",
      n: " ",
      b: undefined,
      l: ["", " "],
      o: { t: "" },
      j: "",
      f: false,
    });
    expect(errors).toEqual({});
    expect(args).toEqual({ f: false });
  });

  it("reports required empty values at their paths", () => {
    const fields = fieldsOf({
      type: "object",
      properties: {
        s: { type: "string" },
        n: { type: "number" },
        l: { type: "array", items: { type: "string" } },
        j: { type: "object" },
        o: { type: "object", properties: { t: { type: "string" } }, required: ["t"] },
      },
      required: ["s", "n", "l", "j", "o"],
    }) as FieldModel[];
    expect(buildArguments(fields, initialValues(fields)).errors).toEqual({
      s: { code: "required" },
      n: { code: "required" },
      l: { code: "required" },
      j: { code: "required" },
      "o.t": { code: "required" },
    });
  });

  it("validates an optional object only when one child is set", () => {
    const fields = one({
      type: "object",
      properties: { a: { type: "string" }, b: { type: "integer" } },
      required: ["a"],
    });
    expect(buildArguments(fields, { p: { a: "", b: "" } })).toEqual({ args: {}, errors: {} });
    expect(buildArguments(fields, { p: { a: "", b: "3" } })).toEqual({
      args: { p: { b: 3 } },
      errors: { "p.a": { code: "required" } },
    });
    expect(buildArguments(fields, { p: { a: "x", b: "3" } })).toEqual({
      args: { p: { a: "x", b: 3 } },
      errors: {},
    });
  });

  it.each([
    [{ type: "number" }, "abc", { code: "number" }],
    [{ type: "number" }, "Infinity", { code: "number" }],
    [{ type: "integer" }, "1.5", { code: "integer" }],
    [{ type: "integer" }, "2", undefined],
    [{ type: "number", minimum: 1 }, "1", undefined],
    [{ type: "number", minimum: 1 }, "0.99", { code: "minimum", limit: 1 }],
    [{ type: "number", maximum: 10 }, "10", undefined],
    [{ type: "number", maximum: 10 }, "10.01", { code: "maximum", limit: 10 }],
    [{ type: "number", exclusiveMinimum: 0 }, "0.01", undefined],
    [{ type: "number", exclusiveMinimum: 0 }, "0", { code: "exclusiveMinimum", limit: 0 }],
    [{ type: "number", exclusiveMaximum: 5 }, "4.99", undefined],
    [{ type: "number", exclusiveMaximum: 5 }, "5", { code: "exclusiveMaximum", limit: 5 }],
    [{ type: "string", minLength: 2 }, "ab", undefined],
    [{ type: "string", minLength: 2 }, "a", { code: "minLength", limit: 2 }],
    [{ type: "string", maxLength: 2 }, "ab", undefined],
    [{ type: "string", maxLength: 2 }, "abc", { code: "maxLength", limit: 2 }],
    [{ type: "string", maxLength: 1 }, "😀", undefined],
    [{ type: "string", pattern: "^a+$" }, "aaa", undefined],
    [{ type: "string", pattern: "^a+$" }, "ab", { code: "pattern" }],
    [{ type: "string", pattern: "(" }, "anything", undefined],
    [{ anyOf: [{ type: "string" }] }, "{bad", { code: "json" }],
  ])("checks %j with %j", (property, text, error) => {
    expect(buildArguments(one(property), { p: text }).errors.p).toEqual(error);
  });

  it("converts numbers and parses JSON fields", () => {
    expect(buildArguments(one({ type: "number" }), { p: " 2.5 " }).args).toEqual({ p: 2.5 });
    expect(buildArguments(one({ anyOf: [] }), { p: '{"a":[1]}' }).args).toEqual({
      p: { a: [1] },
    });
  });

  it("drops empty list items and reports item errors at their index", () => {
    const fields = one({ type: "array", items: { type: "integer", minimum: 0 } });
    expect(buildArguments(fields, { p: ["1", "", "x", "-1"] })).toEqual({
      args: { p: [1, Number.NaN, -1] },
      errors: { "p[2]": { code: "number" }, "p[3]": { code: "minimum", limit: 0 } },
    });
    expect(buildArguments(fields, { p: ["", "4"] })).toEqual({ args: { p: [4] }, errors: {} });
  });
});

describe("rootJsonArguments", () => {
  it.each([
    ["", { args: {} }],
    ["  ", { args: {} }],
    ['{"text":"hi"}', { args: { text: "hi" } }],
    ["[]", { error: { code: "object" } }],
    ['"x"', { error: { code: "object" } }],
    ["{bad", { error: { code: "json" } }],
  ])("parses %j", (text, expected) => {
    expect(rootJsonArguments(text)).toEqual(expected);
  });
});

describe("stringsSchema", () => {
  it("builds string properties with the required names", () => {
    expect(
      stringsSchema([
        { name: "who", description: "Who to greet.", required: true },
        { name: "tone" },
      ]),
    ).toEqual({
      type: "object",
      properties: {
        who: { type: "string", description: "Who to greet." },
        tone: { type: "string", description: undefined },
      },
      required: ["who"],
    });
  });
});
