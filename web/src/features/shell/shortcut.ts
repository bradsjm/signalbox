/**
 * True on macOS, iPadOS, and iOS, where the palette shortcut uses the Command key. iPadOS reports
 * a Mac platform, so it also counts.
 */
const APPLE_PLATFORM = /Mac|iPhone|iPad|iPod/.test(navigator.platform || navigator.userAgent);

/** Visible label of the command palette shortcut for this platform. */
export const PALETTE_SHORTCUT = APPLE_PLATFORM ? "⌘K" : "Ctrl K";

/** `aria-keyshortcuts` value of the command palette shortcut for this platform. */
export const PALETTE_KEYS = APPLE_PLATFORM ? "Meta+K" : "Control+K";

/** Text of the top-bar search button and the palette search field; one string so both match. */
export const PALETTE_PLACEHOLDER = "Search servers, clients, and actions";
