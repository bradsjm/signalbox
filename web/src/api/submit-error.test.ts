// Contract: a server field error lands in the TanStack field meta of its mounted field and shows
// until that field changes or the form resets; a change of another field keeps it. A message for a
// field that is not mounted comes back as unmatched (or reaches `onUnmatched`), so it is never lost.
// A resubmit without edits reaches `onSubmit` again, also when the server error sits on a field
// without validators. A submit shows the error of a field that the admin never edited.
// Defect it catches: server errors kept in a side state that one edit clears for every field, a
// hidden field whose error vanishes, or a server error that blocks every later submit.
// Why no stronger test covers it: the forms render only in the browser specs, which cannot force a
// 422 for each case; this test drives a real form-core `FormApi` and `FieldApi`.
// Every asserted message is fixture data that this file defines, not product wording.
import { FieldApi, FormApi } from "@tanstack/react-form";
import { toast } from "sonner";
import { describe, expect, it, vi } from "vitest";
import { submitFormApi } from "@/components/submit-form";
import { ApiError } from "./errors";
import { applyFieldErrors, reportSubmitError } from "./submit-error";

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

/** Builds a mounted form with `name` (required, with a validator) and `note` (no validators). */
function setup(onSubmit: () => void = () => undefined) {
  // `onSubmitMeta` sets the submit meta type, so the form matches `AnyFormApi` as `useForm` does.
  const form = new FormApi({
    defaultValues: { name: "", note: "", title: "" },
    onSubmitMeta: {},
    onSubmit,
  });
  form.mount();
  const required = ({ value }: { value: string }) => (value === "" ? "Enter a value." : undefined);
  const name = new FieldApi({ form, name: "name", validators: { onChange: required } });
  const note = new FieldApi({ form, name: "note" });
  const title = new FieldApi({ form, name: "title", validators: { onChange: required } });
  name.mount();
  const unmountNote = note.mount();
  title.mount();
  return { form, name, note, title, unmountNote };
}

describe("applyFieldErrors", () => {
  it("puts a server error into the meta errors of its field", () => {
    const { form, name } = setup();

    expect(applyFieldErrors(form, { name: "Name is taken." })).toEqual({});
    expect(name.state.meta.errors).toEqual(["Name is taken."]);
  });

  it("clears an error on its own field's change and keeps it on another field's change", () => {
    const { form, name, note } = setup();
    applyFieldErrors(form, { name: "Name is taken.", note: "Note is too long." });

    note.handleChange("short");
    expect(note.state.meta.errors).toEqual([]);
    expect(name.state.meta.errors).toEqual(["Name is taken."]);

    name.handleChange("other");
    expect(name.state.meta.errors).toEqual([]);
  });

  it("returns the errors of fields that are not mounted", () => {
    const { form, unmountNote } = setup();
    unmountNote();

    expect(applyFieldErrors(form, { note: "Too long.", "rules[0]": "Unknown server." })).toEqual({
      note: "Too long.",
      "rules[0]": "Unknown server.",
    });
  });

  it("clears the errors on reset", () => {
    const { form, name, note } = setup();
    applyFieldErrors(form, { name: "Name is taken.", note: "Note is too long." });

    form.reset();
    expect(name.state.meta.errors).toEqual([]);
    expect(note.state.meta.errors).toEqual([]);
  });
});

describe("submitFormApi", () => {
  it("reaches onSubmit again on a resubmit without edits after server errors", async () => {
    const onSubmit = vi.fn();
    const { form, name, title } = setup(onSubmit);
    name.handleChange("taken");
    title.handleChange("Title");
    onSubmit.mockImplementationOnce(() => {
      applyFieldErrors(form, { name: "Name is taken.", note: "Note is too long." });
    });

    await submitFormApi(form);
    expect(onSubmit).toHaveBeenCalledTimes(1);
    expect(form.state.canSubmit).toBe(false);

    await submitFormApi(form);
    expect(onSubmit).toHaveBeenCalledTimes(2);
  });

  it("shows the error of a never-edited field when another field is already invalid", async () => {
    const onSubmit = vi.fn();
    const { form, name, title } = setup(onSubmit);
    name.handleChange("x");
    name.handleChange("");

    await submitFormApi(form);
    expect(onSubmit).not.toHaveBeenCalled();
    expect(title.state.meta.errors).toEqual(["Enter a value."]);
  });
});

describe("reportSubmitError", () => {
  /** API error with field errors at the given body locations. */
  const problem = (locations: Record<string, string>) =>
    new ApiError(422, {
      detail: "validation failed",
      errors: Object.entries(locations).map(([location, message]) => ({
        location: `body.${location}`,
        message,
      })),
    });

  it("renames API locations and hands the unmatched errors to onUnmatched without a toast", () => {
    vi.mocked(toast.error).mockClear();
    const { form, title } = setup();
    const onUnmatched = vi.fn();

    reportSubmitError(problem({ heading: "Too long.", "rules[1]": "Unknown." }), "Save", form, {
      rename: (key, message) => (key === "heading" ? ["title", message] : [key, message]),
      onUnmatched,
    });

    expect(title.state.meta.errors).toEqual(["Too long."]);
    expect(onUnmatched).toHaveBeenCalledWith({ "rules[1]": "Unknown." });
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("shows one toast for unmatched errors and for a failure without field errors", () => {
    vi.mocked(toast.error).mockClear();
    const { form } = setup();

    reportSubmitError(problem({ name: "Taken." }), "Save", form);
    expect(toast.error).not.toHaveBeenCalled();

    reportSubmitError(problem({ "spec.runtime": "Not allowed." }), "Save", form);
    expect(toast.error).toHaveBeenCalledTimes(1);

    reportSubmitError(new Error("offline"), "Save", form);
    expect(toast.error).toHaveBeenCalledTimes(2);
  });
});
