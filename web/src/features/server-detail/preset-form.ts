/**
 * Form model of a parameter preset: the base tool parameters as optional fields, and the stored
 * fixed arguments as form values. `buildArguments` of the Try form builds the fixed arguments back,
 * so numbers stay JSON numbers and empty fields are omitted. It also holds the names that a new
 * alias or preset name must not take.
 */
import { useGetServerCapabilities, useListToolPresets } from "@/api/gen/signalbox";
import {
  type EnumOption,
  type FieldModel,
  type FormValue,
  type FormValues,
  fieldsOf,
  isRecord,
} from "@/features/try/schema-form";

/**
 * Returns the fields of a base tool input schema for the preset form, or undefined when the schema
 * has no properties. Every top-level field is optional, because a preset fixes only the parameters
 * that the admin fills. Nested fields keep their `required` flags: a filled object is one fixed
 * value, so it must be complete. A top-level `const` becomes a pick list with its one value, so the
 * preset fixes it only when the admin picks it.
 */
export function presetFields(schema: Record<string, unknown>): FieldModel[] | undefined {
  return fieldsOf(schema)?.map((field): FieldModel => {
    /** The value of a `const`, as the one option of its pick list. */
    const value = field.kind === "const" ? (field.value as EnumOption["value"]) : undefined;
    return value === undefined
      ? { ...field, required: false }
      : { ...field, required: false, kind: "enum", options: [{ value, label: String(value) }] };
  });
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
    case "enum":
      return value === undefined ? "" : String(value);
    case "const":
      return undefined;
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

/**
 * Returns the names that another tool, alias, or preset of the server uses, from the cached tool
 * and preset queries, as the API checks them: the names of the tool `exceptTool` and the preset
 * with the ID `exceptPreset` do not count.
 */
export function useTakenNames(serverId: string, exceptTool = "", exceptPreset = ""): Set<string> {
  /** Cached tools with their aliases. */
  const tools = useGetServerCapabilities(serverId).data?.tools ?? [];
  /** Cached presets of the server. */
  const presets = useListToolPresets(serverId).data ?? [];
  return new Set(
    [
      ...tools
        .filter((tool) => tool.name !== exceptTool)
        .flatMap((tool) => [tool.name, tool.alias]),
      ...presets.filter((preset) => preset.id !== exceptPreset).map((preset) => preset.name),
    ].filter((name) => name !== ""),
  );
}
