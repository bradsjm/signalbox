// Contract: a field shows no error while the admin types into it for the first time; it shows its
// current error after it lost focus once or after a submit attempt, and nothing when it is valid.
// Defect it catches: errors that show on the first keystroke (the earlier `isTouched` rule, which
// TanStack Form sets on the first change), or errors that never show after a submit.
// Why no stronger test covers it: the forms render only in the browser specs, which do not type one
// character and check for the absence of an error.
// The error values are fixture data that this file defines, not product wording.
import { describe, expect, it } from "vitest";
import { visibleError } from "./field-shell";

describe("visibleError", () => {
  it.each([
    { errors: ["Enter a value."], isBlurred: false, submitted: false, shown: undefined },
    { errors: ["Enter a value."], isBlurred: true, submitted: false, shown: "Enter a value." },
    { errors: ["Enter a value."], isBlurred: false, submitted: true, shown: "Enter a value." },
    {
      errors: ["Enter a value.", "Too long."],
      isBlurred: true,
      submitted: true,
      shown: "Enter a value.",
    },
    { errors: [], isBlurred: true, submitted: true, shown: undefined },
    { errors: [{ message: "object" }], isBlurred: true, submitted: true, shown: undefined },
  ])(
    "blurred $isBlurred, submitted $submitted, errors $errors",
    ({ errors, isBlurred, submitted, shown }) => {
      expect(visibleError({ errors, isBlurred }, submitted)).toBe(shown);
    },
  );
});
