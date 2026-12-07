/**
 * Contract: `hostLineNumber` maps the index that the API reports (counted over the non-blank
 * lines that the form sends) back to the line number in the textarea.
 * Defect: the error points at the wrong line when blank lines precede the rejected host.
 * No stronger test covers this: no other test reads the hosts error.
 */
import { describe, expect, it } from "vitest";
import { hostLineNumber } from "./general-tab";

describe("hostLineNumber", () => {
  it("skips blank and whitespace-only lines", () => {
    expect(hostLineNumber("a.test\n\n  \nb.test\n", 0)).toBe(1);
    expect(hostLineNumber("a.test\n\n  \nb.test\n", 1)).toBe(4);
  });
});
