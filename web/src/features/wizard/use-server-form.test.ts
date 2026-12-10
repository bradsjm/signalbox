// Contract: the server form error model (`shownErrors` behind `useStepErrors`, A5 and S7) shows a
// validation message only for a key at or below a shown key (a blurred field or a key that Next
// revealed), and an API message only while the value at its key is still the value that the
// request sent; a validation message wins over an API message for the same key.
// Defect: a new list row starts red before Next, a prefix match leaks the error of row 10 into
// row 1, or a server error stays under a field after the user changed it (or disappears from an
// unchanged field), so the user cannot tell which values the gateway still rejects.
// No stronger test covers it: `server-form.test.ts` checks which messages `validateStep` returns,
// not which of them the form shows.
import { describe, expect, it } from "vitest";
import { defaultFormValues } from "./server-form";
import { shownErrors } from "./use-server-form";

describe("shownErrors", () => {
  it("shows validation messages at or below the shown keys only", () => {
    /** Messages of a step with row 1, row 10, and two plain fields. */
    const found = {
      slug: "slug message",
      // A key that only starts with the same text is not below "slug".
      slugs: "other message",
      displayName: "name message",
      "spec.env[1].name": "row 1 message",
      "spec.env[10].name": "row 10 message",
    };
    expect(shownErrors(found, ["slug", "spec.env[1]"], defaultFormValues())).toEqual({
      slug: "slug message",
      "spec.env[1].name": "row 1 message",
    });
    expect(shownErrors(found, ["spec.env"], defaultFormValues())).toEqual({
      "spec.env[1].name": "row 1 message",
      "spec.env[10].name": "row 10 message",
    });
    expect(shownErrors(found, [], defaultFormValues())).toEqual({});
  });

  it("keeps an API message while its value is unchanged and lets validation win", () => {
    /** Values that the rejected request sent. */
    const sent = defaultFormValues();
    sent.slug = "taken";
    sent.spec.env = [
      { name: "A", literal: "1", secret: false, secretId: "" },
      { name: "B", literal: "", secret: true, secretId: "s1" },
    ];
    /** Values after the user edited row 0 only; row 1 and the slug keep their values. */
    const edited = {
      ...sent,
      spec: { ...sent.spec, env: sent.spec.env.map((row, i) => (i === 0 ? { ...row } : row)) },
    };
    /** API messages of the rejected request. */
    const api = {
      errors: { slug: "api slug", "spec.env[0]": "api row 0", "spec.env[1]": "api row 1" },
      values: sent,
    };
    expect(shownErrors({ slug: "local slug" }, ["slug"], edited, api)).toEqual({
      slug: "local slug",
      "spec.env[1]": "api row 1",
    });
    expect(shownErrors({}, [], sent, api)).toEqual(api.errors);
  });
});
