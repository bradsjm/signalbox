// Contract: `copyText` writes with the clipboard API, falls back to `execCommand("copy")` when the
// API is missing (plain-HTTP gateway) or rejects, and rejects only when both fail, so the copy
// buttons work on plain HTTP and still reach their failure feedback.
// Defect: a missing navigator.clipboard throws or rejects without trying the fallback, or the
// fallback copies from a field that is outside the focused modal dialog or left in the page.
// No stronger test covers it: the e2e suite runs on localhost, a secure context with a clipboard.
import { afterEach, describe, expect, it, vi } from "vitest";
import { copyText } from "./clipboard";

/** Fake text field: records its value, its host, and whether it was selected. */
class FakeField {
  value = "";
  readOnly = false;
  style = { cssText: "" };
  selected = false;
  host: FakeHost | undefined;
  focus() {}
  select() {
    this.selected = true;
  }
  remove() {
    this.host?.children.delete(this);
    this.host = undefined;
  }
}

/** Fake container element (body or dialog) that tracks appended fields. */
class FakeHost {
  children = new Set<FakeField>();
  append(field: FakeField) {
    field.host = this;
    this.children.add(field);
  }
}

/**
 * Installs a fake document. `copies` is the result of execCommand; `inDialog` puts the focused
 * button inside a modal dialog. Returns the hosts, the texts that execCommand copied, and the host
 * of the field at each copy, and the focused button.
 */
function installDom(copies: boolean, inDialog = false) {
  const body = new FakeHost();
  const dialog = new FakeHost();
  const copied: string[] = [];
  /** Host of the field at each copy. */
  const hosts: FakeHost[] = [];
  /** Fields created by the code under test. */
  const fields: FakeField[] = [];
  /** Stand-in for the HTMLElement global, so the focused button passes the instanceof check. */
  class FakeElement {}
  /** Focused copy button; `focus` records the focus return. */
  const button = Object.assign(new FakeElement(), {
    closest: (selector: string) => (inDialog && selector.includes("role=dialog") ? dialog : null),
    focus: vi.fn(),
  });
  vi.stubGlobal("HTMLElement", FakeElement);
  vi.stubGlobal("document", {
    body,
    activeElement: button,
    createElement: () => {
      const field = new FakeField();
      fields.push(field);
      return field;
    },
    execCommand: (command: string) => {
      const field = fields.at(-1);
      if (command === "copy" && field?.selected && field.host) {
        copied.push(field.value);
        hosts.push(field.host);
      }
      return copies;
    },
  });
  return { body, dialog, copied, hosts, button };
}

describe("copyText", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("writes with the clipboard API and skips the fallback", async () => {
    const dom = installDom(true);
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    await copyText("abc");
    expect(writeText).toHaveBeenCalledWith("abc");
    expect(dom.copied).toEqual([]);
  });

  it("falls back to execCommand when navigator.clipboard is undefined", async () => {
    const dom = installDom(true);
    vi.stubGlobal("navigator", { clipboard: undefined });
    await copyText("token-123");
    expect(dom.copied).toEqual(["token-123"]);
    expect(dom.body.children.size).toBe(0);
    expect(dom.button.focus).toHaveBeenCalledOnce();
  });

  it("falls back to execCommand when the clipboard write rejects", async () => {
    const dom = installDom(true);
    vi.stubGlobal("navigator", {
      clipboard: { writeText: vi.fn().mockRejectedValue(new Error("denied")) },
    });
    await copyText("after-reject");
    expect(dom.copied).toEqual(["after-reject"]);
  });

  it("puts the fallback field inside the dialog that holds the focus", async () => {
    const dom = installDom(true, true);
    vi.stubGlobal("navigator", { clipboard: undefined });
    await copyText("in-dialog");
    expect(dom.copied).toEqual(["in-dialog"]);
    expect(dom.hosts).toEqual([dom.dialog]);
    expect(dom.dialog.children.size).toBe(0);
    expect(dom.body.children.size).toBe(0);
  });

  it("rejects when the write rejects and the fallback fails", async () => {
    installDom(false);
    vi.stubGlobal("navigator", {
      clipboard: { writeText: vi.fn().mockRejectedValue(new Error("denied")) },
    });
    await expect(copyText("x")).rejects.toBeInstanceOf(Error);
  });
});
