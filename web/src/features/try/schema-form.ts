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
  /** Property schema. */
  schema: Record<string, unknown>;
};

/** One form field derived from one property schema. */
export type FieldModel =
  | (FieldBase & {
      /** Text input, or a select when `enumValues` is set. */
      kind: "string";
      /** Allowed values of a string enum. */
      enumValues?: string[];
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
      /** Switch for a required boolean, three-state select for an optional one. */
      kind: "boolean";
    })
  | (FieldBase & {
      /** List of simple values with one input per item. */
      kind: "list";
      /** Kind of each item. */
      item: "string" | "number" | "integer";
      /** Allowed values of string enum items. */
      enumValues?: string[];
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

/** Schema keywords that the form cannot render as controls. */
const UNSUPPORTED_KEYWORDS = ["oneOf", "anyOf", "allOf", "$ref", "not", "if", "const"];

/** Returns true for a plain JSON object. */
function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Returns the value when it is a finite number. */
function finite(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

/** Returns true when the schema uses a keyword that the form cannot render. */
function unsupported(schema: Record<string, unknown>): boolean {
  return UNSUPPORTED_KEYWORDS.some((keyword) => keyword in schema);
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

/** Returns the enum values when they are all strings, or undefined. */
function stringEnum(schema: Record<string, unknown>): string[] | undefined {
  return Array.isArray(schema.enum) && schema.enum.every((value) => typeof value === "string")
    ? (schema.enum as string[])
    : undefined;
}

/** Builds the field of one property. */
function fieldOf(
  name: string,
  schema: Record<string, unknown>,
  path: string,
  required: boolean,
): FieldModel {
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
  if (unsupported(schema)) {
    return json;
  }
  /** Single declared type, undefined without one, null for a mixed type. */
  const declared = singleType(schema);
  if (declared === null) {
    return json;
  }
  /** String enum values, when the enum holds only strings. */
  const enumValues = stringEnum(schema);
  /** Effective type: the declared one, or one inferred from `enum` or `properties`. */
  const type =
    declared ?? (enumValues ? "string" : isRecord(schema.properties) ? "object" : undefined);
  switch (type) {
    case "string":
      if (schema.enum !== undefined && !enumValues) {
        return json;
      }
      return {
        ...base,
        kind: "string",
        enumValues,
        minLength: finite(schema.minLength),
        maxLength: finite(schema.maxLength),
        pattern: typeof schema.pattern === "string" ? schema.pattern : undefined,
      };
    case "number":
    case "integer":
      return {
        ...base,
        kind: "number",
        integer: type === "integer",
        minimum: finite(schema.minimum),
        maximum: finite(schema.maximum),
        exclusiveMinimum: finite(schema.exclusiveMinimum),
        exclusiveMaximum: finite(schema.exclusiveMaximum),
      };
    case "boolean":
      return { ...base, kind: "boolean" };
    case "array": {
      /** Item schema. */
      const items = schema.items;
      if (!isRecord(items) || unsupported(items)) {
        return json;
      }
      /** Single item type. */
      const itemType = singleType(items);
      /** String enum values of the items. */
      const itemEnum = stringEnum(items);
      if (itemEnum && (itemType === undefined || itemType === "string")) {
        return { ...base, kind: "list", item: "string", enumValues: itemEnum };
      }
      if (
        items.enum === undefined &&
        (itemType === "string" || itemType === "number" || itemType === "integer")
      ) {
        return { ...base, kind: "list", item: itemType };
      }
      return json;
    }
    case "object": {
      /** Nested fields, or undefined for an object without properties. */
      const fields = fieldsOf(schema, path);
      return fields ? { ...base, kind: "object", fields } : json;
    }
    default:
      return json;
  }
}

/**
 * Returns the fields of an object schema in property order, or undefined when the schema has no
 * non-empty `properties` object. The caller then shows one JSON field for all arguments.
 */
export function fieldsOf(
  schema: Record<string, unknown>,
  parentPath = "",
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
    case "list":
      return Array.isArray(value)
        ? value.filter((item) => typeof item === "string" || typeof item === "number").map(String)
        : [];
    case "object":
      return initialValues(field.fields);
    case "json":
      return value === undefined ? "" : JSON.stringify(value, null, 2);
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

/** Stable code of one invalid value; `errorMessage` turns it into display text. */
export type FieldErrorCode =
  | "required"
  | "number"
  | "integer"
  | "minimum"
  | "maximum"
  | "exclusiveMinimum"
  | "exclusiveMaximum"
  | "minLength"
  | "maxLength"
  | "pattern"
  | "json"
  | "object";

/** One invalid value: its code and, for a bound, the schema limit. */
export type FieldError = {
  /** Kind of problem. */
  code: FieldErrorCode;
  /** Schema limit that the value breaks, for bound and length codes. */
  limit?: number;
};

/** Returns the display text of one field error. */
export function errorMessage(error: FieldError): string {
  switch (error.code) {
    case "required":
      return "Required.";
    case "number":
      return "Enter a number.";
    case "integer":
      return "Enter a whole number.";
    case "minimum":
      return `Minimum is ${error.limit}.`;
    case "maximum":
      return `Maximum is ${error.limit}.`;
    case "exclusiveMinimum":
      return `Must be greater than ${error.limit}.`;
    case "exclusiveMaximum":
      return `Must be less than ${error.limit}.`;
    case "minLength":
      return `Minimum length is ${error.limit}.`;
    case "maxLength":
      return `Maximum length is ${error.limit}.`;
    case "pattern":
      return "Does not match the required pattern.";
    case "json":
      return "Enter valid JSON.";
    case "object":
      return "Enter a JSON object.";
  }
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
  if (field.pattern !== undefined) {
    /** Compiled pattern; an invalid pattern skips the check. */
    let pattern: RegExp | undefined;
    try {
      pattern = new RegExp(field.pattern, "u");
    } catch {
      pattern = undefined;
    }
    if (pattern && !pattern.test(text)) {
      return { code: "pattern" };
    }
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
  switch (field.kind) {
    case "string": {
      /** Entered text. */
      const text = typeof value === "string" ? value : "";
      if (text === "") {
        return missing();
      }
      /** Error of the value. */
      const error = stringError(field, text);
      if (error) {
        errors[field.path] = error;
      }
      return text;
    }
    case "number": {
      /** Entered text without surrounding spaces. */
      const text = typeof value === "string" ? value.trim() : "";
      if (text === "") {
        return missing();
      }
      /** Parsed number. */
      const number = Number(text);
      /** Error of the value. */
      const error: FieldError | undefined = !Number.isFinite(number)
        ? { code: "number" }
        : field.integer && !Number.isInteger(number)
          ? { code: "integer" }
          : boundError(field, number);
      if (error) {
        errors[field.path] = error;
      }
      return number;
    }
    case "boolean":
      return typeof value === "boolean" ? value : missing();
    case "list": {
      /** Item texts. */
      const items = Array.isArray(value) ? value : [];
      /** Item schema for the item checks. */
      const itemSchema = isRecord(field.schema.items) ? field.schema.items : {};
      /** Built items; empty items are dropped. */
      const built: unknown[] = [];
      items.forEach((item, index) => {
        if (item.trim() === "") {
          return;
        }
        built.push(
          buildField(fieldOf("", itemSchema, `${field.path}[${index}]`, true), item, errors),
        );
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
      /** Entered text without surrounding spaces. */
      const text = typeof value === "string" ? value.trim() : "";
      if (text === "") {
        return missing();
      }
      try {
        return JSON.parse(text);
      } catch {
        errors[field.path] = { code: "json" };
        return undefined;
      }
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

/** Parses the text of the root JSON field: empty text is `{}`, other text must be a JSON object. */
export function rootJsonArguments(text: string): {
  args?: Record<string, unknown>;
  error?: FieldError;
} {
  if (text.trim() === "") {
    return { args: {} };
  }
  /** Parsed value. */
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    return { error: { code: "json" } };
  }
  return isRecord(parsed) ? { args: parsed } : { error: { code: "object" } };
}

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
