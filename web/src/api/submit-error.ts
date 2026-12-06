import { toast } from "sonner";
import { ApiError } from "./errors";
import { fieldErrors } from "./form-errors";

/**
 * Reports a failed submit: a problem with field errors (a 422, or a 403 with a field location)
 * fills the field error map so each message shows under its field; every other failure shows an
 * error toast that names the action and the reason.
 */
export function reportSubmitError(
  error: unknown,
  action: string,
  setFieldErrors: (errors: Record<string, string>) => void,
): void {
  if (error instanceof ApiError) {
    /** Field messages of the problem. */
    const mapped = fieldErrors(error.problem);
    if (Object.keys(mapped).length > 0) {
      setFieldErrors(mapped);
      return;
    }
  }
  toast.error(`${action} failed. ${error instanceof Error ? error.message : String(error)}`);
}
