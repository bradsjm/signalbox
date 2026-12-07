// Contract: `copyText` rejects, instead of throwing synchronously, when the clipboard API is
// missing, so the copy buttons reach their failure feedback.
// Defect: calling navigator.clipboard.writeText directly throws a TypeError in non-secure contexts.
// No stronger test covers it: copy buttons only run it in a browser with a clipboard.
import { afterEach, describe, expect, it, vi } from "vitest";
import { copyText } from "./clipboard";

describe("copyText", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("rejects when navigator.clipboard is undefined", async () => {
    vi.stubGlobal("navigator", { clipboard: undefined });
    await expect(copyText("x")).rejects.toBeInstanceOf(Error);
  });

  it("writes the text when the clipboard exists", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    await copyText("abc");
    expect(writeText).toHaveBeenCalledWith("abc");
  });
});
