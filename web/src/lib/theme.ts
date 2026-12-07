import { useSyncExternalStore } from "react";

/** The user's color scheme choice: follow the system or pin light or dark. */
export type SchemeChoice = "system" | "light" | "dark";

/** The scheme that the page renders. */
export type RenderedScheme = "light" | "dark";

/** Storage key that holds a pinned scheme; `index.html` reads the same key before first paint. */
export const SCHEME_KEY = "sb-color-scheme";

/** Storage operations that the helpers use; `localStorage` satisfies it. */
export type SchemeStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

/** The part of the color-scheme meta element that the helpers write. */
export type SchemeMeta = { content: string };

/** Media query that matches a dark system scheme. */
const DARK_QUERY = "(prefers-color-scheme: dark)";

/** Meta element content for each choice; `light dark` means follow the system. */
const META_CONTENT: Record<SchemeChoice, string> = {
  system: "light dark",
  light: "light",
  dark: "dark",
};

/** Last choice applied in this page; the fallback snapshot when storage is blocked. */
let lastChoice: SchemeChoice | undefined;

/** Callbacks of mounted hooks; every scheme change calls them. */
const listeners = new Set<() => void>();

/** Calls every registered listener after a scheme change. */
function notify(): void {
  for (const listener of listeners) {
    listener();
  }
}

/** Returns the color-scheme meta element of the document, or null outside a browser. */
function documentMeta(): SchemeMeta | null {
  if (typeof document === "undefined") {
    return null;
  }
  return document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
}

/** Returns the browser storage, or undefined when it is missing or blocked. */
function browserStorage(): SchemeStorage | undefined {
  try {
    return typeof localStorage === "undefined" ? undefined : localStorage;
  } catch {
    return undefined;
  }
}

/**
 * Reads the stored choice; anything but `light` or `dark` means `system`. A blocked storage
 * returns the last choice applied in this page, or `system` before any.
 */
export function getStoredScheme(
  storage: SchemeStorage | undefined = browserStorage(),
): SchemeChoice {
  if (!storage) {
    return lastChoice ?? "system";
  }
  try {
    /** Raw stored value. */
    const raw = storage.getItem(SCHEME_KEY);
    return raw === "light" || raw === "dark" ? raw : "system";
  } catch {
    return lastChoice ?? "system";
  }
}

/**
 * Applies a choice: `system` removes the stored key, `light` and `dark` store it, and the meta
 * content follows. A blocked storage still updates the meta element.
 */
export function setScheme(
  choice: SchemeChoice,
  storage: SchemeStorage | undefined = browserStorage(),
  meta: SchemeMeta | null = documentMeta(),
): void {
  try {
    if (choice === "system") {
      storage?.removeItem(SCHEME_KEY);
    } else {
      storage?.setItem(SCHEME_KEY, choice);
    }
  } catch {
    // A blocked storage cannot persist the choice; the meta update below still applies it.
  }
  lastChoice = choice;
  if (meta) {
    meta.content = META_CONTENT[choice];
  }
  notify();
}

/** Subscribes to storage events of other tabs and to system scheme changes. */
function subscribe(onChange: () => void): () => void {
  /** Applies the stored choice to the meta element after another tab changed it, then notifies. */
  const onStorage = (event: StorageEvent) => {
    if (event.key !== null && event.key !== SCHEME_KEY) {
      return;
    }
    /** Meta element to update. */
    const meta = documentMeta();
    if (meta) {
      meta.content = META_CONTENT[getStoredScheme()];
    }
    notify();
  };
  /** Media query list of the system scheme. */
  const media = window.matchMedia(DARK_QUERY);
  listeners.add(onChange);
  window.addEventListener("storage", onStorage);
  media.addEventListener("change", onChange);
  return () => {
    listeners.delete(onChange);
    window.removeEventListener("storage", onStorage);
    media.removeEventListener("change", onChange);
  };
}

/** Returns the stored choice, the system scheme, and the scheme that the page renders; all update live. */
export function useColorScheme(): {
  choice: SchemeChoice;
  system: RenderedScheme;
  rendered: RenderedScheme;
} {
  /** Stored choice. */
  const choice = useSyncExternalStore(
    subscribe,
    () => getStoredScheme(),
    () => "system" as const,
  );
  /** True while the system scheme is dark. */
  const systemDark = useSyncExternalStore(
    subscribe,
    () => window.matchMedia(DARK_QUERY).matches,
    () => false,
  );
  /** The system scheme. */
  const system = systemDark ? "dark" : "light";
  return { choice, system, rendered: choice === "system" ? system : choice };
}
