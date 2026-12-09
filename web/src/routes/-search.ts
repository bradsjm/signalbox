// Search parameter readers for the route files. The router plugin ignores this file because its
// name starts with `-`. Plain functions keep a schema library out of the entry chunk.

/** Returns the value when it is one of the allowed strings, and undefined for any other value. */
export function oneOf<const T extends readonly string[]>(
  value: unknown,
  allowed: T,
): T[number] | undefined {
  return allowed.find((item) => item === value);
}

/** Returns the value when it is a string, and undefined for any other value. */
export function text(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

/** Returns the value when it is a boolean, and undefined for any other value. */
export function flag(value: unknown): boolean | undefined {
  return typeof value === "boolean" ? value : undefined;
}

/**
 * Returns the entries of the object whose value is not undefined, with every key optional in the
 * type, so a search parameter that is absent or invalid is not a required key of the route search.
 */
export function optional<T extends Record<string, unknown>>(values: T): Partial<T> {
  return Object.fromEntries(
    Object.entries(values).filter(([, value]) => value !== undefined),
  ) as Partial<T>;
}
