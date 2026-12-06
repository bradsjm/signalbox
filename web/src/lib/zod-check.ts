import type { ZodType } from "zod";

/** Subset of a Zod issue that the message mapping reads. */
type Issue = {
  /** Zod issue code, for example `too_small`. */
  code: string;
  /** Value type that the issue refers to, for example `string` or `number`. */
  origin?: string;
  /** Lower bound of a `too_small` issue. */
  minimum?: number | bigint;
  /** Upper bound of a `too_big` issue. */
  maximum?: number | bigint;
  /** Zod's own message, used when no mapping applies. */
  message: string;
};

/**
 * Maps a Zod issue to a short user-facing sentence that names the violated bound. A format issue
 * (URL or pattern) returns `formatMessage`, because only the field knows what the format means.
 */
export function issueText(issue: Issue, formatMessage = "Enter a valid value."): string {
  if (issue.code === "too_small" && issue.origin === "string") {
    return issue.minimum === 1 ? "Enter a value." : `Use at least ${issue.minimum} characters.`;
  }
  if (issue.code === "too_big" && issue.origin === "string") {
    return `Use at most ${issue.maximum} characters.`;
  }
  if (issue.code === "too_small") {
    return `Enter ${issue.minimum} or more.`;
  }
  if (issue.code === "too_big") {
    return `Enter ${issue.maximum} or less.`;
  }
  if (issue.code === "invalid_format") {
    return formatMessage;
  }
  return issue.message;
}

/** Returns a TanStack Form validator that parses the value with a schema and returns the first issue text. */
export function zodCheck(
  schema: ZodType,
  formatMessage?: string,
): ({ value }: { value: unknown }) => string | undefined {
  return ({ value }) => {
    /** Parse result of the field value. */
    const result = schema.safeParse(value);
    return result.success ? undefined : issueText(result.error.issues[0] as Issue, formatMessage);
  };
}
