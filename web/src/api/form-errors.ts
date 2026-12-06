import type { Problem } from "./errors";

/** Prefix that the API puts before the location of a request body field. */
const BODY_PREFIX = "body.";

/**
 * Maps the field errors of a problem to form field names: each `errors[].location` loses its
 * leading `body.` and keeps array indexes, for example `body.spec.env[0].name` becomes
 * `spec.env[0].name`. The first message wins when a field has several. Locations without the
 * `body.` prefix (path or query parameters) are kept as they are.
 */
export function fieldErrors(problem: Problem | undefined): Record<string, string> {
  /** Field name to message map under construction. */
  const out: Record<string, string> = {};
  /** One field error of the problem. */
  for (const error of problem?.errors ?? []) {
    if (!error.location || !error.message) {
      continue;
    }
    /** Form field name of this error. */
    const field = error.location.startsWith(BODY_PREFIX)
      ? error.location.slice(BODY_PREFIX.length)
      : error.location;
    if (!(field in out)) {
      out[field] = error.message;
    }
  }
  return out;
}
