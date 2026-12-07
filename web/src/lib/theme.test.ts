// Contract: `setScheme` persists a pinned scheme under `sb-color-scheme`, removes the key for
// `system`, and keeps the color-scheme meta content in step; `getStoredScheme` reads only
// `light` or `dark` and treats every other value as `system`.
// Defect: a `system` choice that leaves the stored value in place, a meta element that is not
// updated, or a blocked storage that throws would pin the wrong scheme or break the theme menu.
// With storage blocked or missing, `getStoredScheme` returns the last applied choice so the theme
// menu matches the page.
// No stronger test covers it: the Go tests stop at the API, and index.html has its own inline
// script that this module must stay compatible with (same key and values).
import { afterEach, describe, expect, it, vi } from "vitest";
import { getStoredScheme, SCHEME_KEY, type SchemeStorage, setScheme } from "./theme";

/** Builds an in-memory storage over a plain object. */
function fakeStorage(initial: Record<string, string> = {}): SchemeStorage & {
  /** Current stored entries. */
  data: Record<string, string>;
} {
  /** Entries that the fake holds. */
  const data = { ...initial };
  return {
    data,
    getItem: (key) => data[key] ?? null,
    setItem: (key, value) => {
      data[key] = value;
    },
    removeItem: (key) => {
      delete data[key];
    },
  };
}

// Resets the module's last applied choice so no test depends on the order of the others.
afterEach(() => {
  setScheme("system", fakeStorage(), null);
});

describe("setScheme", () => {
  it("stores a pinned scheme, removes the key for system, and updates the meta content", () => {
    const storage = fakeStorage();
    const meta = { content: "light dark" };

    setScheme("dark", storage, meta);
    expect(storage.data).toEqual({ "sb-color-scheme": "dark" });
    expect(meta.content).toBe("dark");

    setScheme("light", storage, meta);
    expect(storage.data).toEqual({ "sb-color-scheme": "light" });
    expect(meta.content).toBe("light");

    setScheme("system", storage, meta);
    expect(storage.data).toEqual({});
    expect(meta.content).toBe("light dark");
  });

  it("still updates the meta content when the storage is blocked", () => {
    const blocked: SchemeStorage = {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
      removeItem: () => {
        throw new Error("blocked");
      },
    };
    const meta = { content: "light dark" };

    setScheme("dark", blocked, meta);

    expect(meta.content).toBe("dark");
    expect(getStoredScheme(blocked)).toBe("dark");
  });

  it("keeps the applied choice when the browser storage is missing", () => {
    vi.stubGlobal("localStorage", undefined);
    try {
      setScheme("light", undefined, { content: "light dark" });
      expect(getStoredScheme()).toBe("light");
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe("getStoredScheme", () => {
  it("returns a pinned scheme and falls back to system for any other value", () => {
    expect(getStoredScheme(fakeStorage({ [SCHEME_KEY]: "dark" }))).toBe("dark");
    expect(getStoredScheme(fakeStorage({ [SCHEME_KEY]: "light" }))).toBe("light");
    expect(getStoredScheme(fakeStorage({ [SCHEME_KEY]: "sepia" }))).toBe("system");
    expect(getStoredScheme(fakeStorage())).toBe("system");
  });
});
