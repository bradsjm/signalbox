/**
 * Form model of a parameter preset: the base tool parameters as optional fields, and the stored
 * fixed arguments as form values. `buildArguments` of the Try form builds the fixed arguments back,
 * so numbers stay JSON numbers and empty fields are omitted.
 */
import {
  type FieldModel,
  type FormValue,
  type FormValues,
  fieldsOf,
} from "@/features/try/schema-form";

/** Returns true for a plain JSON object. */
function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * Returns the fields of a base tool input schema for the preset form, or undefined when the schema
 * has no properties. Every top-level field is optional, because a preset fixes only the parameters
 * that the admin fills. Nested fields keep their `required` flags: a filled object is one fixed
 * value, so it must be complete.
 */
export function presetFields(schema: Record<string, unknown>): FieldModel[] | undefined {
  return fieldsOf(schema)?.map((field) => ({ ...field, required: false }));
}

/** Returns the form value of one field from a stored argument value; undefined gives an empty field. */
function fieldValue(field: FieldModel, value: unknown): FormValue {
  switch (field.kind) {
    case "string":
      return typeof value === "string" ? value : value === undefined ? "" : JSON.stringify(value);
    case "number":
      return typeof value === "number" ? String(value) : typeof value === "string" ? value : "";
    case "boolean":
      // A required nested switch starts off, as in the Try form; off does not count as a value.
      return typeof value === "boolean" ? value : field.required ? false : undefined;
    case "list":
      return Array.isArray(value)
        ? value.map((item) => (typeof item === "string" ? item : JSON.stringify(item)))
        : [];
    case "object":
      return presetValues(field.fields, isRecord(value) ? value : {});
    case "json":
      return value === undefined ? "" : JSON.stringify(value, null, 2);
  }
}

/**
 * Returns the form values of a preset from its fixed arguments. A parameter without a fixed value
 * starts empty: schema defaults are not filled in, because each filled field becomes a fixed value.
 */
export function presetValues(fields: FieldModel[], args: Record<string, unknown>): FormValues {
  return Object.fromEntries(
    fields.map((field) => [field.name, fieldValue(field, args[field.name])]),
  );
}
