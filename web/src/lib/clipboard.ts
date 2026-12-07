/**
 * Writes text to the clipboard. A missing clipboard API (non-secure context) returns a rejected
 * promise, so callers handle it on the same path as a rejected write.
 */
export function copyText(text: string): Promise<void> {
  return navigator.clipboard?.writeText(text) ?? Promise.reject(new Error("Clipboard unavailable"));
}
