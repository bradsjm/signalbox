/**
 * Form model of a parameter preset: the base tool parameters as optional fields, and the stored
 * fixed arguments as form values (`formValues`; schema defaults are not filled in, because each
 * filled field becomes a fixed value). `buildArguments` of the Try form builds the fixed arguments
 * back, so numbers stay JSON numbers and empty fields are omitted. It also holds the names that a new
 * alias or preset name must not take.
 */
import { useGetServerCapabilities, useListToolPresets } from "@/api/gen/signalbox";
import { type EnumOption, type FieldModel, fieldsOf } from "@/features/try/schema-form";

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
