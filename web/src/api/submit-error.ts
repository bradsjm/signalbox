import { toast } from "sonner";
import { ApiError, errorMessage } from "./errors";
import { fieldErrors } from "./form-errors";

/**
 * Reports a failed submit: a problem with field errors (a 422, or a 403 with a field location)
 * fills the field error map so each message shows under its field; every other failure shows an
 * error toast that names the action and the reason. When `shownFields` lists the field name
 * prefixes that the form renders, a field error outside them also shows the toast, so no error
 * stays invisible. Without `shownFields`, field errors never show the toast.
 */
export function reportSubmitError(
  error: unknown,
  action: string,
  setFieldErrors: (errors: Record<string, string>) => void,
  shownFields?: readonly string[],
): void {
  if (error instanceof ApiError) {
    /** Field messages of the problem. */
    const mapped = fieldErrors(error.problem);
    if (Object.keys(mapped).length > 0) {
      setFieldErrors(mapped);
      /** True when a field error has no form field that renders it. */
      const unshown =
        shownFields !== undefined &&
        Object.keys(mapped).some(
          (field) => !shownFields.some((prefix) => field.startsWith(prefix)),
        );
      if (!unshown) {
        return;
      }
    }
  }
  reportFailure(error, action);
}

/** Shows an error toast that names the failed action (`<subject> failed.`) and the reason. */
export function reportFailure(error: unknown, subject: string): void {
  toast.error(`${subject} failed. ${errorMessage(error)}`);
}
