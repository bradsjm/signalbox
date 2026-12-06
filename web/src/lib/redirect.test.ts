// Contract: `safeRedirect` passes same-origin paths and drops everything else, so the login
// `redirect` search parameter cannot lead off site.
// Defect: accepting `//evil.example`, `/\evil.example`, or an absolute URL turns the login page
// into an open redirect after a successful login.
// No stronger test covers it: no other code validates the parameter.
import { describe, expect, it } from "vitest";
import { safeRedirect } from "./redirect";

describe("safeRedirect", () => {
  it("keeps same-origin paths with query and hash", () => {
    expect(safeRedirect("/servers?tab=logs#top")).toBe("/servers?tab=logs#top");
    expect(safeRedirect("/")).toBe("/");
  });

  it("drops absolute URLs, protocol-relative URLs, backslash paths, and a missing value", () => {
    expect(safeRedirect("https://evil.example/x")).toBeUndefined();
    expect(safeRedirect("//evil.example")).toBeUndefined();
    expect(safeRedirect("/\\evil.example")).toBeUndefined();
    expect(safeRedirect("servers")).toBeUndefined();
    expect(safeRedirect(undefined)).toBeUndefined();
  });
});
