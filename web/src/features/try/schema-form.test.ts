// Contract: the Try runner form maps each JSON Schema property to the right field kind, also through
// the shapes that MCP servers emit (pydantic `anyOf` with null, `$ref` to `$defs`, single `allOf`,
// `oneOf` const titles, `enumNames`, typed enums, `const`), prefills schema defaults, omits empty
// optional values, reports each invalid value at its field path, sends typed enum values with their
// JSON type, and turns a `datetime-local` value into RFC 3339 with the local offset.
// Defect: a wrong kind (for example an optional string rendered as a JSON box), a reference cycle
// that never ends, a dropped default, an empty optional value sent to the tool, an off-by-one bound
// check, a numeric enum sent as a string, or a date-time without its offset or with the wrong one.
// No stronger existing test covers this: `schema-params.ts` only lists top-level parameters for
// display, and the e2e Try test uses a tool without properties.
import { afterEach, describe, expect, it } from "vitest";
import {
  buildArguments,
  type FieldModel,
  fieldsOf,
  initialValues,
  localDateTime,
  parseJson,
  ROOT_JSON_FIELD,
  rfc3339,
  stringFields,
} from "./schema-form";

/** Returns the fields of a schema with one property `p` of the given schema. */
function one(property: Record<string, unknown>, required = false, defs = {}): FieldModel[] {
  return fieldsOf({
    type: "object",
    properties: { p: property },
    required: required ? ["p"] : [],
    $defs: defs,
  }) as FieldModel[];
}

describe("fieldsOf", () => {
  it.each([
    [{ type: "string" }, "string"],
    [{ type: ["string", "null"] }, "string"],
    [{ type: ["string", "number"] }, "json"],
    [{ enum: ["a", "b"] }, "enum"],
    [{ enum: [1, 2] }, "enum"],
    [{ enum: [{ a: 1 }] }, "json"],
    [{ enum: [] }, "json"],
    [{ type: "integer" }, "number"],
    [{ type: "number" }, "number"],
    [{ type: "boolean" }, "boolean"],
    [{ type: "array", items: { type: "string" } }, "list"],
    [{ type: "array", items: { type: "integer" } }, "list"],
    [{ type: "array", items: { enum: ["x", "y"] } }, "list"],
    [{ type: "array", items: { type: "object", properties: { a: {} } } }, "json"],
    [{ type: "array", items: { anyOf: [{ type: "string" }, { type: "null" }] } }, "list"],
    [{ type: "array", items: { anyOf: [{ type: "string" }, { type: "number" }] } }, "json"],
    [{ type: "array" }, "json"],
    [{ type: "object", properties: { a: { type: "string" } } }, "object"],
    [{ properties: { a: { type: "string" } } }, "object"],
    [{ type: "object" }, "json"],
    [{ type: "object", additionalProperties: { type: "string" } }, "json"],
    [{ oneOf: [{ type: "string" }] }, "string"],
    [{ anyOf: [{ type: "string" }, { type: "null" }] }, "string"],
    [{ anyOf: [{ type: "string" }, { type: "integer" }] }, "json"],
    [{ anyOf: [{ type: "string" }], oneOf: [{ type: "string" }] }, "json"],
    [{ allOf: [{ type: "string" }] }, "string"],
    [{ allOf: [{ type: "string" }, { minLength: 1 }] }, "json"],
    [{ $ref: "#/$defs/missing" }, "json"],
    [{ $ref: "https://example.com/schema" }, "json"],
    [{ type: "string", const: "x" }, "const"],
    [{ not: { type: "string" } }, "json"],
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

  it("merges a pydantic optional parameter into its non-null branch, outer keywords first", () => {
    const [field] = one({
      anyOf: [{ type: "string", title: "Inner", maxLength: 9 }, { type: "null" }],
      default: null,
      title: "Owner",
      description: "Repository owner.",
    });
    expect(field).toMatchObject({
      kind: "string",
      label: "Owner",
      description: "Repository owner.",
    });
    // The limit of the non-null branch still applies.
    expect(buildArguments(field ? [field] : [], { p: "0123456789" }).errors).toEqual({
      p: { code: "maxLength", limit: 9 },
    });
    expect(initialValues(field ? [field] : [])).toEqual({ p: "" });
  });

  it("resolves `$defs` and `definitions` references, also inside unions and nested models", () => {
    const defs = {
      Color: { enum: ["red", "green"], type: "string", title: "Color" },
      Filter: { type: "object", properties: { color: { $ref: "#/$defs/Color" } } },
    };
    const [color] = one({ $ref: "#/$defs/Color", description: "Paint." }, false, defs);
    expect(color).toMatchObject({ kind: "enum", label: "Color", description: "Paint." });
    const [optional] = one({ anyOf: [{ $ref: "#/$defs/Color" }, { type: "null" }] }, false, defs);
    expect(optional?.kind).toBe("enum");
    const [filter] = one({ allOf: [{ $ref: "#/$defs/Filter" }] }, false, defs);
    expect(filter?.kind === "object" ? filter.fields[0]?.kind : undefined).toBe("enum");
    const legacy = fieldsOf({
      properties: { p: { $ref: "#/definitions/N" } },
      definitions: { N: { type: "integer" } },
    });
    expect(legacy?.[0]?.kind).toBe("number");
  });

  it("stops at recursive references and renders the deepest level as JSON", () => {
    const defs = {
      Loop: { $ref: "#/$defs/Back" },
      Back: { $ref: "#/$defs/Loop" },
      Node: { type: "object", properties: { parent: { $ref: "#/$defs/Node" } } },
    };
    expect(one({ $ref: "#/$defs/Loop" }, false, defs)[0]?.kind).toBe("json");
    /** Kinds along the `parent` chain of the recursive model. */
    const kinds: string[] = [];
    let field = one({ $ref: "#/$defs/Node" }, false, defs)[0];
    while (field) {
      kinds.push(field.kind);
      field = field.kind === "object" ? field.fields[0] : undefined;
    }
    expect(kinds.at(-1)).toBe("json");
    expect(kinds.slice(0, -1).every((kind) => kind === "object")).toBe(true);
  });

  it("labels enum options by `oneOf` const titles and by `enumNames`", () => {
    const [titled] = one({
      oneOf: [
        { const: "a", title: "Alpha" },
        { const: "b", title: "Beta" },
      ],
    });
    expect(titled?.kind === "enum" ? titled.options : []).toEqual([
      { value: "a", label: "Alpha" },
      { value: "b", label: "Beta" },
    ]);
    const [legacy] = one({ type: "string", enum: ["a", "b"], enumNames: ["Alpha"] });
    expect(legacy?.kind === "enum" ? legacy.options : []).toEqual([
      { value: "a", label: "Alpha" },
      { value: "b", label: "b" },
    ]);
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
        j: { anyOf: [{ type: "string" }, { type: "number" }], default: { k: 1 } },
        pj: { anyOf: [{ type: "object" }, { type: "null" }], default: null },
        o: { type: "object", properties: { t: { type: "string" } } },
        e: { enum: [1, 2], default: 2 },
        u: { enum: ["a"], default: "z" },
        c: { const: 5 },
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
      pj: "",
      o: { t: "" },
      e: "2",
      u: "",
      c: undefined,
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
        e: { enum: ["a"] },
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
      e: "",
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
        e: { enum: ["a"] },
        o: { type: "object", properties: { t: { type: "string" } }, required: ["t"] },
      },
      required: ["s", "n", "l", "j", "e", "o"],
    }) as FieldModel[];
    expect(buildArguments(fields, initialValues(fields)).errors).toEqual({
      s: { code: "required" },
      n: { code: "required" },
      l: { code: "required" },
      j: { code: "required" },
      e: { code: "required" },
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
    [{ type: ["string", "number"] }, "{bad", { code: "json", detail: expect.any(String) }],
    [{ type: "object" }, "[1]", { code: "object" }],
    [{ type: "object" }, "{}", undefined],
  ])("checks %j with %j", (property, text, error) => {
    expect(buildArguments(one(property), { p: text }).errors.p).toEqual(error);
  });

  it("converts numbers, typed enum values, and consts, and parses JSON fields", () => {
    expect(buildArguments(one({ type: "number" }), { p: " 2.5 " }).args).toEqual({ p: 2.5 });
    expect(buildArguments(one({ type: "integer", enum: [1, 2] }), { p: "2" }).args).toEqual({
      p: 2,
    });
    expect(buildArguments(one({ enum: [true, false] }), { p: "false" }).args).toEqual({ p: false });
    expect(buildArguments(one({ const: 7 }), {}).args).toEqual({ p: 7 });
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
    expect(buildArguments(one({ type: "array", items: { enum: [1, 2] } }), { p: ["2"] })).toEqual({
      args: { p: [2] },
      errors: {},
    });
  });

  it.each([
    ["", { args: {}, errors: {} }],
    ["  ", { args: {}, errors: {} }],
    ['{"text":"hi"}', { args: { "": { text: "hi" } }, errors: {} }],
    ["[]", { args: { "": [] }, errors: { "": { code: "object" } } }],
    ['"x"', { args: { "": "x" }, errors: { "": { code: "object" } } }],
  ])("builds the root JSON field from %j", (text, expected) => {
    expect(buildArguments([ROOT_JSON_FIELD], { "": text })).toEqual(expected);
  });
});

describe("parseJson", () => {
  it("reads curly double quotes as straight ones and keeps the parser message", () => {
    expect(parseJson("{\u201Ca\u201D: \u201Cb\u201D}")).toEqual({ value: { a: "b" } });
    expect(parseJson('["\u201C, \u201D"]')).toEqual({ value: ["\u201C, \u201D"] });
    expect(parseJson("{bad").error).toEqual({ code: "json", detail: expect.any(String) });
    expect(parseJson("{bad").error?.detail).not.toBe("");
  });
});

describe("date-time conversion", () => {
  /** Time zone of the test process before a test changes it. */
  const zone = process.env.TZ;
  afterEach(() => {
    if (zone === undefined) {
      delete process.env.TZ;
    } else {
      process.env.TZ = zone;
    }
  });

  it.each([
    ["Europe/Berlin", "2026-01-15T09:30", "2026-01-15T09:30:00+01:00"],
    ["Europe/Berlin", "2026-07-15T09:30:15", "2026-07-15T09:30:15+02:00"],
    ["America/St_Johns", "2026-01-15T09:30", "2026-01-15T09:30:00-03:30"],
    ["UTC", "2026-01-15T09:30", "2026-01-15T09:30:00+00:00"],
  ])("in %s turns %j into %j and back", (tz, local, expected) => {
    process.env.TZ = tz;
    expect(rfc3339(local)).toBe(expected);
    expect(localDateTime(expected)).toBe(local);
  });

  it("keeps an empty or partial input empty", () => {
    expect(rfc3339("")).toBe("");
    expect(rfc3339("2026-01-15T")).toBe("");
  });

  it("shows a date-time of another offset in local time", () => {
    process.env.TZ = "Europe/Berlin";
    expect(localDateTime("2026-07-15T07:30:00Z")).toBe("2026-07-15T09:30");
    expect(localDateTime("not a date")).toBe("");
  });
});

describe("stringFields", () => {
  it("builds text fields with the required names", () => {
    expect(
      stringFields([
        { name: "who", description: "Who to greet.", required: true },
        { name: "tone" },
      ]),
    ).toMatchObject([
      { kind: "string", name: "who", description: "Who to greet.", required: true },
      { kind: "string", name: "tone", description: "", required: false },
    ]);
    expect(stringFields([])).toEqual([]);
  });
});
