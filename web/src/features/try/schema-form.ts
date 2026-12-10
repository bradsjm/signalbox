/**
 * Form model of a JSON Schema object for the Try runner: maps each property to a form field,
 * prefills defaults, checks the entered values, and builds the call arguments.
 */

/** Fields that every form field kind shares. */
type FieldBase = {
  /** Dot and `[i]` path from the root, used for element ids and error keys. */
  path: string;
  /** Property name in the arguments object. */
  name: string;
  /** Visible label: the schema `title`, or the property name. */
  label: string;
  /** Schema description, or an empty string. */
  description: string;
  /** True when the parent schema lists the property under `required`. */
  required: boolean;
  /** Property schema after `normalize`. */
  schema: Record<string, unknown>;
};

/** One option of an enum field: its JSON value and its visible label. */
export type EnumOption = {
  /** Value that the arguments hold when the option is chosen. */
  value: string | number | boolean;
  /** Title of the option, or the value as text. */
  label: string;
};

/** One form field derived from one property schema. */
export type FieldModel =
  | (FieldBase & {
      /** Text field: a text area for free text, or the native input of a `format`. */
      kind: "string";
      /** Native input type of the `format`, for example `url`; undefined for free text. */
      inputType?: string;
      /** Minimum length in code points. */
      minLength?: number;
      /** Maximum length in code points. */
      maxLength?: number;
      /** Regular expression that the value must match. */
      pattern?: string;
    })
  | (FieldBase & {
      /** Number input. */
      kind: "number";
      /** True for the JSON Schema type `integer`. */
      integer: boolean;
      /** Inclusive lower bound. */
      minimum?: number;
      /** Inclusive upper bound. */
      maximum?: number;
      /** Exclusive lower bound. */
      exclusiveMinimum?: number;
      /** Exclusive upper bound. */
      exclusiveMaximum?: number;
    })
  | (FieldBase & {
      /** Switch for a required boolean, Not set, True, and False for an optional one. */
      kind: "boolean";
    })
  | (FieldBase & {
      /** Pick list of fixed values; the form value is the text of the chosen value. */
      kind: "enum";
      /** Allowed values with their labels. */
      options: EnumOption[];
    })
  | (FieldBase & {
      /** Read-only value that the arguments always hold. */
      kind: "const";
      /** The `const` value. */
      value: unknown;
    })
  | (FieldBase & {
      /** List of simple values with one control per item. */
      kind: "list";
      /** Field of one item; its path is the list path. */
      item: FieldModel & { kind: "string" | "number" | "enum" };
    })
  | (FieldBase & {
      /** Nested group of fields. */
      kind: "object";
      /** Fields of the nested object. */
      fields: FieldModel[];
    })
  | (FieldBase & {
      /** JSON text for a shape that the form cannot render as controls. */
      kind: "json";
    });

/** Value of one field: text, a boolean, list item texts, nested values, or unset. */
export type FormValue = string | boolean | undefined | string[] | FormValues;

/** Values of one level of fields by property name. */
export type FormValues = { [name: string]: FormValue };

/** Schema keywords that remain after `normalize` and that the form cannot render as controls. */
const UNSUPPORTED_KEYWORDS = ["oneOf", "anyOf", "allOf", "$ref", "not", "if"];

/** Native input types of the string formats that MCP elicitation allows, plus `time`. */
const FORMAT_INPUTS: Record<string, string> = {
  uri: "url",
  email: "email",
  date: "date",
  time: "time",
  "date-time": "datetime-local",
};

/**
 * Longest chain of references and unions that `normalize` follows, and deepest object nesting that
 * the form renders as fieldsets. A recursive schema stops there and becomes a JSON field.
 */
const MAX_DEPTH = 8;

/** Returns true for a plain JSON object. */
export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Returns the value when it is a finite number. */
function finite(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

/**
 * Returns the single type of a schema: the `type` string, the one non-null entry of a `type` list,
 * undefined without `type`, or null when the type list has no single entry.
 */
function singleType(schema: Record<string, unknown>): string | undefined | null {
  /** Declared type. */
  const type = schema.type;
  if (typeof type === "string") {
    return type;
  }
  if (Array.isArray(type)) {
    /** Declared types without `null`. */
    const types = type.filter((entry) => entry !== "null");
    return types.length === 1 && typeof types[0] === "string" ? types[0] : null;
  }
  return type === undefined ? undefined : null;
}

/**
 * Returns the options of an enum whose values are all strings, numbers, or booleans, labeled by
 * the legacy `enumNames` when present; undefined for any other `enum`.
 */
function enumOptions(schema: Record<string, unknown>): EnumOption[] | undefined {
  /** Labels by option position. */
  const names = Array.isArray(schema.enumNames) ? schema.enumNames : [];
  /** Allowed values. */
  const values: unknown[] = Array.isArray(schema.enum) ? schema.enum : [];
  return values.length > 0 &&
    values.every((value) => ["string", "number", "boolean"].includes(typeof value))
    ? (values as EnumOption["value"][]).map((value, index) => ({
        value,
        label: typeof names[index] === "string" ? names[index] : String(value),
      }))
    : undefined;
}

/**
 * Returns the schema in a shape that the form can map: a local `#/$defs/` or `#/definitions/`
 * reference is resolved, one `allOf` entry and the one non-null branch of an `anyOf` or `oneOf` are
 * merged in, and branches that are all `const` become an `enum` with their titles as `enumNames`.
 * Keywords next to the reference or union, such as the title, description, and default, win over
 * the merged schema. Other shapes stay as they are.
 */
export function normalize(
  schema: Record<string, unknown>,
  root: Record<string, unknown>,
  depth = 0,
): Record<string, unknown> {
  /** Reference and combinators, and the outer keywords next to them. */
  const { $ref, allOf, anyOf, oneOf, ...outer } = schema;
  /** Merges one resolved part under the outer keywords and normalizes the result. */
  const merge = (part: unknown) =>
    isRecord(part) ? normalize({ ...part, ...outer }, root, depth + 1) : schema;
  if (depth >= MAX_DEPTH) {
    return schema;
  }
  if (typeof $ref === "string") {
    /** Definitions group and name of a local reference; empty for any other reference. */
    const [, group = "", name = ""] = /^#\/(\$defs|definitions)\/([^/]+)$/.exec($ref) ?? [];
    return merge((root[group] as Record<string, unknown> | undefined)?.[name]);
  }
  /** Branches of a union, when the schema has exactly one combinator. */
  const branches = [allOf, anyOf, oneOf].filter(Array.isArray);
  if (branches.length !== 1) {
    return schema;
  }
  /** Branches with their own references and unions normalized. */
  const parts = (branches[0] as unknown[]).map((part) =>
    isRecord(part) ? normalize(part, root, depth + 1) : {},
  );
  if (allOf === undefined && parts.length > 0 && parts.every((part) => "const" in part)) {
    return {
      ...outer,
      enum: parts.map((part) => part.const),
      enumNames: parts.map((part) => (typeof part.title === "string" ? part.title : undefined)),
    };
  }
  /** Branches that allow more than `null`; a single one is merged in. */
  const values = parts.filter((part) => part.type !== "null");
  return values.length === 1 ? merge(values[0]) : schema;
}

/** Builds the field of one property; `root` holds the definitions that references point to. */
function fieldOf(
  name: string,
  property: Record<string, unknown>,
  path: string,
  required: boolean,
  root: Record<string, unknown>,
): FieldModel {
  /** Property schema with references and single-branch unions resolved. */
  const schema = normalize(property, root);
  /** Fields that every kind shares. */
  const base: FieldBase = {
    path,
    name,
    label: typeof schema.title === "string" && schema.title !== "" ? schema.title : name,
    description: typeof schema.description === "string" ? schema.description : "",
    required,
    schema,
  };
  /** JSON fallback field. */
  const json: FieldModel = { ...base, kind: "json" };
  /** Options of a simple enum. */
  const options = enumOptions(schema);
  if ("const" in schema) {
    return { ...base, kind: "const", value: schema.const };
  }
  if (options) {
    return { ...base, kind: "enum", options };
  }
  /** Single declared type, undefined without one, null for a mixed type. */
  const declared = singleType(schema);
  if (
    schema.enum !== undefined ||
    declared === null ||
    UNSUPPORTED_KEYWORDS.some((keyword) => keyword in schema)
  ) {
    return json;
  }
  switch (declared ?? (isRecord(schema.properties) ? "object" : undefined)) {
    case "string":
      return {
        ...base,
        kind: "string",
        inputType: FORMAT_INPUTS[String(schema.format)],
        minLength: finite(schema.minLength),
        maxLength: finite(schema.maxLength),
        pattern: typeof schema.pattern === "string" ? schema.pattern : undefined,
      };
    case "number":
    case "integer":
      return {
        ...base,
        kind: "number",
        integer: declared === "integer",
        minimum: finite(schema.minimum),
        maximum: finite(schema.maximum),
        exclusiveMinimum: finite(schema.exclusiveMinimum),
        exclusiveMaximum: finite(schema.exclusiveMaximum),
      };
    case "boolean":
      return { ...base, kind: "boolean" };
    case "array": {
      /** Field of one item, with the list path. */
      const item = isRecord(schema.items) ? fieldOf("", schema.items, path, true, root) : json;
      return item.kind === "string" || item.kind === "number" || item.kind === "enum"
        ? { ...base, kind: "list", item }
        : json;
    }
    case "object": {
      /** Nested fields, or undefined for an object without properties or nested too deep. */
      const fields = path.split(".").length < MAX_DEPTH ? fieldsOf(schema, path, root) : undefined;
      return fields ? { ...base, kind: "object", fields } : json;
    }
    default:
      return json;
  }
}

/**
 * Returns the fields of an object schema in property order, or undefined when the schema has no
 * non-empty `properties` object. The caller then shows one JSON field for all arguments. `root` is
 * the whole input schema, which holds the `$defs` that references point to.
 */
export function fieldsOf(
  schema: Record<string, unknown>,
  parentPath = "",
  root = schema,
): FieldModel[] | undefined {
  /** Property schemas by name. */
  const properties = schema.properties;
  if (!isRecord(properties) || Object.keys(properties).length === 0) {
    return undefined;
  }
  /** Names that the schema marks as required. */
  const required = Array.isArray(schema.required) ? schema.required : [];
  return Object.entries(properties).map(([name, property]) =>
    fieldOf(
      name,
      isRecord(property) ? property : {},
      parentPath ? `${parentPath}.${name}` : name,
      required.includes(name),
      root,
    ),
  );
}

/** Returns the start value of one field from its schema default. */
function initialValue(field: FieldModel): FormValue {
  /** Schema default. */
  const value = field.schema.default;
  switch (field.kind) {
    case "string":
      return typeof value === "string" ? value : "";
    case "number":
      return typeof value === "number" ? String(value) : "";
    case "boolean":
      return typeof value === "boolean" ? value : field.required ? false : undefined;
    case "enum":
      return field.options.some((option) => option.value === value) ? String(value) : "";
    case "const":
      return undefined;
    case "list":
      return Array.isArray(value)
        ? value.filter((item) => typeof item === "string" || typeof item === "number").map(String)
        : [];
    case "object":
      return initialValues(field.fields);
    case "json":
      // Pydantic writes `default: null` for every optional parameter; null means no value.
      return value === undefined || value === null ? "" : JSON.stringify(value, null, 2);
  }
}

/** Returns the start values of the fields, with schema defaults filled in. */
export function initialValues(fields: FieldModel[]): FormValues {
  return Object.fromEntries(fields.map((field) => [field.name, initialValue(field)]));
}

/** Returns true when any field of the level holds a value that the user set or a default set. */
function hasValue(fields: FieldModel[], values: FormValues): boolean {
  return fields.some((field) => {
    /** Value of the field. */
    const value = values[field.name];
    switch (field.kind) {
      case "boolean":
        return value === true || (!field.required && value !== undefined);
      case "list":
        return Array.isArray(value) && value.some((item) => item.trim() !== "");
      case "object":
        return isRecord(value) && hasValue(field.fields, value as FormValues);
      default:
        return typeof value === "string" && value.trim() !== "";
    }
  });
}

/** Display text of each error code; `{limit}` stands for the schema limit that the value breaks. */
const MESSAGES = {
  required: "Required.",
  number: "Enter a number.",
  integer: "Enter a whole number.",
  minimum: "Minimum is {limit}.",
  maximum: "Maximum is {limit}.",
  exclusiveMinimum: "Must be greater than {limit}.",
  exclusiveMaximum: "Must be less than {limit}.",
  minLength: "Minimum length is {limit}.",
  maxLength: "Maximum length is {limit}.",
  pattern: "Does not match the required pattern.",
  json: "Enter valid JSON.",
  object: "Enter a JSON object.",
};

/** One invalid value: its code and, for a bound, the schema limit. */
export type FieldError = {
  /** Stable kind of problem; `errorMessage` turns it into display text. */
  code: keyof typeof MESSAGES;
  /** Schema limit that the value breaks, for bound and length codes. */
  limit?: number;
  /** Message of the JSON parser, for the `json` code. */
  detail?: string;
};

/** Returns the display text of one field error; invalid JSON adds the parser message. */
export function errorMessage(error: FieldError): string {
  return `${MESSAGES[error.code].replace("{limit}", String(error.limit))} ${error.detail ?? ""}`.trim();
}

/**
 * Parses JSON text. Text that does not parse is tried again with curly double quotes, which phone
 * keyboards type, as straight quotes. A parse error keeps the parser message, which names the position.
 */
export function parseJson(text: string): { value?: unknown; error?: FieldError } {
  try {
    return { value: JSON.parse(text) };
  } catch (error) {
    try {
      // Valid JSON can hold curly quotes inside its strings, so only invalid text is changed.
      return { value: JSON.parse(text.replace(/[\u201C\u201D\u201E]/g, '"')) };
    } catch {
      return { error: { code: "json", detail: (error as SyntaxError).message } };
    }
  }
}

/** Returns the local wall-clock time of a date as `YYYY-MM-DDTHH:mm:ss`. */
function wallClock(date: Date): string {
  return new Date(date.getTime() - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 19);
}

/**
 * Returns the `datetime-local` input text of a date-time in local time, without zero seconds, or
 * an empty string when the text is not a date-time.
 */
export function localDateTime(text: string): string {
  /** Parsed date-time. */
  const date = new Date(text);
  return Number.isNaN(date.getTime()) ? "" : wallClock(date).replace(/:00$/, "");
}

/**
 * Returns the RFC 3339 date-time of a `datetime-local` input text, with the local offset of that
 * time, for example `2026-03-01T09:30:00+01:00`; an empty or partial input gives an empty string.
 */
export function rfc3339(local: string): string {
  /** Input time, which the browser reads as local time. */
  const date = new Date(local);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  /** Minutes east of UTC. */
  const offset = -date.getTimezoneOffset();
  /** Offset as `HH:mm`: the time of day that many minutes after midnight. */
  const hours = new Date(Math.abs(offset) * 60_000).toISOString().slice(11, 16);
  return `${wallClock(date)}${offset < 0 ? "-" : "+"}${hours}`;
}

/** Returns the first bound that the number breaks, or undefined. */
function boundError(field: FieldModel & { kind: "number" }, value: number): FieldError | undefined {
  if (field.minimum !== undefined && value < field.minimum) {
    return { code: "minimum", limit: field.minimum };
  }
  if (field.maximum !== undefined && value > field.maximum) {
    return { code: "maximum", limit: field.maximum };
  }
  if (field.exclusiveMinimum !== undefined && value <= field.exclusiveMinimum) {
    return { code: "exclusiveMinimum", limit: field.exclusiveMinimum };
  }
  if (field.exclusiveMaximum !== undefined && value >= field.exclusiveMaximum) {
    return { code: "exclusiveMaximum", limit: field.exclusiveMaximum };
  }
  return undefined;
}

/** Returns the error of a string value, or undefined when it is valid. */
function stringError(field: FieldModel & { kind: "string" }, text: string): FieldError | undefined {
  /** Length in code points, as JSON Schema counts it. */
  const length = [...text].length;
  if (field.minLength !== undefined && length < field.minLength) {
    return { code: "minLength", limit: field.minLength };
  }
  if (field.maxLength !== undefined && length > field.maxLength) {
    return { code: "maxLength", limit: field.maxLength };
  }
  try {
    if (field.pattern !== undefined && !new RegExp(field.pattern, "u").test(text)) {
      return { code: "pattern" };
    }
  } catch {
    // An invalid pattern skips the check.
  }
  return undefined;
}

/**
 * Returns the argument value of one field, or undefined to omit it. Errors go into `errors` under
 * the field path.
 */
function buildField(
  field: FieldModel,
  value: FormValue,
  errors: Record<string, FieldError>,
): unknown {
  /** Marks a required field without a value. */
  const missing = () => {
    if (field.required) {
      errors[field.path] = { code: "required" };
    }
    return undefined;
  };
  /** Records the error of the value, if any, and returns the value. */
  const check = (built: unknown, error: FieldError | undefined) => {
    if (error) {
      errors[field.path] = error;
    }
    return built;
  };
  /** Entered text; numbers and JSON ignore surrounding spaces. */
  const text = typeof value === "string" ? value : "";
  switch (field.kind) {
    case "string":
      return text === "" ? missing() : check(text, stringError(field, text));
    case "number": {
      /** Parsed number. */
      const number = Number(text.trim());
      return text.trim() === ""
        ? missing()
        : check(
            number,
            !Number.isFinite(number)
              ? { code: "number" }
              : field.integer && !Number.isInteger(number)
                ? { code: "integer" }
                : boundError(field, number),
          );
    }
    case "boolean":
      return typeof value === "boolean" ? value : missing();
    case "enum":
      return field.options.find((option) => String(option.value) === text)?.value ?? missing();
    case "const":
      return field.value;
    case "list": {
      /** Built items; empty items are dropped. */
      const built: unknown[] = [];
      (Array.isArray(value) ? value : []).forEach((item, index) => {
        if (item.trim() !== "") {
          built.push(buildField({ ...field.item, path: `${field.path}[${index}]` }, item, errors));
        }
      });
      return built.length === 0 ? missing() : built;
    }
    case "object": {
      /** Nested values. */
      const nested = isRecord(value) ? (value as FormValues) : {};
      if (!field.required && !hasValue(field.fields, nested)) {
        return undefined;
      }
      return buildLevel(field.fields, nested, errors);
    }
    case "json": {
      /** Parsed value or its error. */
      const parsed = parseJson(text);
      /** True when the schema needs an object and the text holds another value. */
      const notObject = field.schema.type === "object" && !isRecord(parsed.value);
      return text.trim() === ""
        ? missing()
        : check(parsed.value, parsed.error ?? (notObject ? { code: "object" } : undefined));
    }
  }
}

/** Builds the arguments object of one level of fields. */
function buildLevel(
  fields: FieldModel[],
  values: FormValues,
  errors: Record<string, FieldError>,
): Record<string, unknown> {
  /** Arguments of the level. */
  const args: Record<string, unknown> = {};
  for (const field of fields) {
    /** Argument value, undefined when omitted. */
    const built = buildField(field, values[field.name], errors);
    if (built !== undefined) {
      args[field.name] = built;
    }
  }
  return args;
}

/**
 * Builds the call arguments from the form values. Empty optional values are omitted. The errors map
 * holds one error per invalid field path; the arguments are valid only when it is empty.
 */
export function buildArguments(
  fields: FieldModel[],
  values: FormValues,
): { args: Record<string, unknown>; errors: Record<string, FieldError> } {
  /** Errors by field path. */
  const errors: Record<string, FieldError> = {};
  return { args: buildLevel(fields, values, errors), errors };
}

/** Field of a schema without declared properties: one JSON object that holds all arguments. */
export const ROOT_JSON_FIELD: FieldModel = {
  kind: "json",
  path: "",
  name: "",
  label: "Arguments",
  description: "",
  required: false,
  schema: { type: "object" },
};

/** Builds an object schema of string properties, for prompt arguments and template variables. */
export function stringsSchema(
  names: { name: string; description?: string; required?: boolean }[],
): Record<string, unknown> {
  return {
    type: "object",
    properties: Object.fromEntries(
      names.map((entry) => [entry.name, { type: "string", description: entry.description }]),
    ),
    required: names.filter((entry) => entry.required).map((entry) => entry.name),
  };
}
