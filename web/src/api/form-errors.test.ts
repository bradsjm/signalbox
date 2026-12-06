// Contract: `fieldErrors` turns the API problem locations into form field names by removing the
// leading `body.`, keeps array indexes, keeps the first message per field, and ignores errors
// without a location or message.
// Defect: a location that keeps `body.` or loses its index shows the server error under no
// field, so the user sees a failed save with no hint where to fix it.
// No stronger test covers it: the Go tests assert the locations the server sends, not the
// mapping the web form applies.
import { describe, expect, it } from "vitest";
import { fieldErrors } from "./form-errors";

describe("fieldErrors", () => {
  it("removes the body prefix, keeps indexes, and keeps the first message per field", () => {
    expect(
      fieldErrors({
        errors: [
          { location: "body.publicURL", message: "must be an absolute URL" },
          { location: "body.spec.env[0].name", message: "invalid name" },
          { location: "body.spec.env[0].name", message: "second message" },
          { location: "query.limit", message: "too large" },
          { location: "body.slug" },
          { message: "no location" },
        ],
      }),
    ).toEqual({
      publicURL: "must be an absolute URL",
      "spec.env[0].name": "invalid name",
      "query.limit": "too large",
    });
  });

  it("returns an empty map without a problem or without errors", () => {
    expect(fieldErrors(undefined)).toEqual({});
    expect(fieldErrors({ title: "Conflict", status: 409 })).toEqual({});
  });
});
