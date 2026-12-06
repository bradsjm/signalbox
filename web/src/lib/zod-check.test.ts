// Contract: `zodCheck` validates a field value against a generated Zod schema: it returns a
// message for a value outside the schema limits and undefined for a valid value, and it returns
// the caller's message unchanged for a format issue.
// Defect: a validator that returns undefined for an out-of-range value lets a form submit data
// that the API rejects with a 422; one that rejects a boundary value blocks a valid input.
// No stronger test covers it: the Go tests check the server limits, and the generated schemas
// carry the same limits but no validator wiring.
import { describe, expect, it } from "vitest";
import { SetupBody } from "@/api/gen/signalbox.zod";
import { zodCheck } from "./zod-check";

describe("zodCheck", () => {
  it("accepts a password of 12 to 256 characters and rejects 11 and 257", () => {
    const check = zodCheck(SetupBody.shape.password);

    expect(check({ value: "x".repeat(11) })).toBeTypeOf("string");
    expect(check({ value: "x".repeat(12) })).toBeUndefined();
    expect(check({ value: "x".repeat(256) })).toBeUndefined();
    expect(check({ value: "x".repeat(257) })).toBeTypeOf("string");
  });

  it("returns the caller's message for a public URL that is not http or https", () => {
    const check = zodCheck(SetupBody.shape.publicURL, "caller message");

    expect(check({ value: "not a url" })).toBe("caller message");
    expect(check({ value: "ftp://box.example" })).toBe("caller message");
    expect(check({ value: "https://box.example" })).toBeUndefined();
  });
});
