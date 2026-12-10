import { TriangleAlert } from "lucide-react";
import { ApiError } from "@/api/errors";
import { longToolNames } from "@/features/wizard/server-form";

/** Pattern of an alias and a preset name, as the API checks it. */
const NAME_PATTERN = /^[A-Za-z0-9_-]+$/;

/** Longest alias or preset name that the API accepts. */
const MAX_NAME = 64;

/** Field error of a 409 answer: another tool, alias, or preset of the server uses the name. */
export const NAME_TAKEN =
  "Another tool, alias, or preset of this server uses this name. Choose another name.";

/**
 * Returns the error text of an alias or a preset name, or undefined when it is valid. An empty
 * value is valid only when `optional` is true (an empty alias keeps the upstream name).
 */
export function nameError(value: string, optional: boolean): string | undefined {
  if (value === "") {
    return optional ? undefined : "Enter a value.";
  }
  if (value.length > MAX_NAME) {
    return `Use at most ${MAX_NAME} characters.`;
  }
  return NAME_PATTERN.test(value) ? undefined : "Use only letters, digits, _ and -.";
}

/** Returns true when an API error is the 409 name conflict of an alias or a preset name. */
export function isNameConflict(error: unknown): boolean {
  return error instanceof ApiError && error.status === 409;
}

/** Props of `ExposedNameHint`. */
type ExposedNameHintProps = {
  /** Slug of the server; it starts every exposed name. */
  slug: string;
  /** Tool separator from the settings. */
  separator: string;
  /** Name after the separator: an alias, an upstream tool name, or a preset name. */
  name: string;
};

/**
 * Hint content of a name field: the full exposed name, and a warning when it is longer than the
 * 64 characters that some clients accept. Render it inside the hint paragraph of a `FieldShell`.
 */
export function ExposedNameHint({ slug, separator, name }: ExposedNameHintProps) {
  /** Full exposed name that clients see. */
  const full = `${slug}${separator}${name}`;
  /** True when some clients reject the full name. */
  const long = longToolNames(slug, separator, [{ name }]).length > 0;
  return (
    <>
      Full name: <span className="font-mono wrap-anywhere text-foreground">{full}</span>
      {long ? (
        <span className="mt-1 flex items-start gap-1.5 text-warning">
          <TriangleAlert className="mt-px size-3.5 shrink-0" aria-hidden="true" />
          Longer than 64 characters. Some clients reject it.
        </span>
      ) : null}
    </>
  );
}
