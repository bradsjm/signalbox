import type { Profile } from "@/api/gen/signalbox";

/** One row of the parameter table of a tool input schema. */
export type SchemaParam = {
  /** Property name. */
  name: string;
  /** Type text: the JSON Schema type, a union joined with `|`, or `any`. */
  type: string;
  /** True when the schema lists the property under `required`. */
  required: boolean;
  /** Description of the property, or an empty string. */
  description: string;
};

/** Returns the type text of one property schema. */
function typeText(property: Record<string, unknown>): string {
  /** Declared `type`: a string or a list of strings. */
  const type = property.type;
  if (typeof type === "string") {
    return type === "array" &&
      typeof (property.items as { type?: unknown } | undefined)?.type === "string"
      ? `array of ${(property.items as { type: string }).type}`
      : type;
  }
  if (Array.isArray(type)) {
    return type.join(" | ");
  }
  return "any";
}

/** Reads the properties of an object schema as parameter rows in schema order. */
export function schemaParams(schema: Record<string, unknown>): SchemaParam[] {
  /** Property schemas by name. */
  const properties = (schema.properties ?? {}) as Record<string, Record<string, unknown>>;
  /** Names that the schema marks as required. */
  const required = Array.isArray(schema.required) ? (schema.required as string[]) : [];
  return Object.entries(properties).map(([name, property]) => ({
    name,
    type: typeText(property ?? {}),
    required: required.includes(name),
    description: typeof property?.description === "string" ? property.description : "",
  }));
}

/** Returns the names of the profiles whose rules include one tool of one server. */
export function profilesIncluding(
  profiles: Profile[],
  serverId: string,
  toolName: string,
): string[] {
  return profiles
    .filter((profile) =>
      (profile.rules ?? []).some(
        (rule) =>
          rule.kind === "all" ||
          (rule.kind === "server" && rule.serverId === serverId) ||
          (rule.kind === "tool" && rule.serverId === serverId && rule.toolName === toolName),
      ),
    )
    .map((profile) => profile.name);
}
