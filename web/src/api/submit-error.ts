import type { AnyFormApi } from "@tanstack/react-form";
import { toast } from "sonner";
import { ApiError, errorMessage } from "./errors";
import { fieldErrors } from "./form-errors";

/** Options of `reportSubmitError`. */
export type SubmitErrorOptions = {
  /**
   * Maps an API location to a form field and message, for example "defaultCallTimeoutMs" to
   * "timeoutSeconds", or "extraAllowedHosts[2]" to "extraAllowedHosts" with "Line 3: ...".
   */
  rename?: (key: string, message: string) => [string, string];
  /** Receives the messages without a mounted field instead of the error toast. */
  onUnmatched?: (errors: Record<string, string>) => void;
};

/**
 * Writes server messages into the fields of a form, where each one shows under its field until
 * that field changes, the form resets, or the next submit starts. Returns the messages whose field
 * is not mounted, for example a field that the form hides.
 */
export function applyFieldErrors(
  form: AnyFormApi,
  errors: Record<string, string>,
): Record<string, string> {
  /** Messages without a mounted field. */
  const unmatched: Record<string, string> = {};
  for (const [name, message] of Object.entries(errors)) {
    /** Mounted field of the name; `fieldInfo` has no entry or a null instance otherwise. */
    const field = form.fieldInfo[name]?.instance;
    if (field) {
      field.setMeta((meta) => ({ ...meta, errorMap: { ...meta.errorMap, onSubmit: message } }));
    } else {
      unmatched[name] = message;
    }
  }
  return unmatched;
}

/**
 * Reports a failed submit. A problem with field errors (a 422, or a 403 with a field location)
 * shows each message under its mounted field of `form`; the other messages go to `onUnmatched`, or
 * to the error toast "<action> failed. <messages>". Every other failure shows the toast of
 * `reportFailure`. The setter variant (a function and the shown field prefixes) is the earlier
 * form of the wizard and the sign-in section; slice W moves them to the form variant.
 */
export function reportSubmitError(
  error: unknown,
  action: string,
  form?: AnyFormApi | ((errors: Record<string, string>) => void),
  options: SubmitErrorOptions | string[] = {},
): void {
  /** Field messages of the problem by API location. */
  const found = error instanceof ApiError ? fieldErrors(error.problem) : {};
  if (Object.keys(found).length === 0) {
    reportFailure(error, action);
  } else if (typeof form === "function") {
    form(found);
    if (Array.isArray(options) && Object.keys(found).some((key) => !shownBy(options, key))) {
      reportFailure(error, action);
    }
  } else {
    /** Options of the form variant. */
    const { rename, onUnmatched }: SubmitErrorOptions = Array.isArray(options) ? {} : options;
    /** Messages by form field name; the first message of a field wins. */
    const renamed: Record<string, string> = {};
    for (const [key, message] of Object.entries(found)) {
      /** Form field and message of the API location. */
      const [name, text] = rename?.(key, message) ?? [key, message];
      renamed[name] ??= text;
    }
    /** Messages without a mounted field. */
    const unmatched = form ? applyFieldErrors(form, renamed) : renamed;
    if (Object.keys(unmatched).length > 0) {
      onUnmatched
        ? onUnmatched(unmatched)
        : toast.error(`${action} failed. ${Object.values(unmatched).join(" ")}`);
    }
  }
}

/** Returns true when a field name starts with one of the shown prefixes. */
const shownBy = (prefixes: readonly string[], key: string) =>
  prefixes.some((p) => key.startsWith(p));

/** Shows an error toast that names the failed action (`<subject> failed.`) and the reason. */
export function reportFailure(error: unknown, subject: string): void {
  toast.error(`${subject} failed. ${errorMessage(error)}`);
}
