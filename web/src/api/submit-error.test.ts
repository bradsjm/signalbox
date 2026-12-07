// Contract: when a form names the field prefixes that it renders, `reportSubmitError` shows the
// error toast for a field error outside them, and no toast for a field error that the form shows.
// Defect: a container policy error at `spec.runtime` went into the field error map, no field
// rendered it, and no toast showed, so the save failed with no visible reason.
// No stronger test covers it: `form-errors.test.ts` covers the location mapping, not the toast.
import { toast } from "sonner";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "./errors";
import { reportSubmitError } from "./submit-error";

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

describe("reportSubmitError", () => {
  it("shows the toast only for a field error that no shown field covers", () => {
    const error = new ApiError(422, {
      detail: "validation failed",
      errors: [{ location: "body.spec.runtime", message: "x" }],
    });
    const setFieldErrors = vi.fn();

    reportSubmitError(error, "Save", setFieldErrors, ["spec.env"]);
    expect(setFieldErrors).toHaveBeenLastCalledWith({ "spec.runtime": "x" });
    expect(toast.error).toHaveBeenCalledTimes(1);

    vi.mocked(toast.error).mockClear();
    reportSubmitError(error, "Save", setFieldErrors, ["spec.runtime"]);
    expect(setFieldErrors).toHaveBeenLastCalledWith({ "spec.runtime": "x" });
    expect(toast.error).not.toHaveBeenCalled();
  });
});
