/**
 * Writes text to the clipboard. When the clipboard API is missing (non-secure context, such as a
 * gateway on plain HTTP) or rejects the write, it falls back to `document.execCommand("copy")`.
 * It rejects when both fail, so callers show their failure feedback.
 */
export async function copyText(text: string): Promise<void> {
  try {
    // A missing navigator.clipboard throws here, before the first await, so the fallback below
    // still runs synchronously inside the user's click, as execCommand requires.
    await navigator.clipboard.writeText(text);
  } catch {
    if (!legacyCopy(text)) {
      throw new Error("Copy failed");
    }
  }
}

/**
 * Copies text with the deprecated `execCommand` API through a hidden, selected text field.
 * Returns true when the browser reports a successful copy.
 */
function legacyCopy(text: string): boolean {
  /** Element that has focus before the copy; selecting the field moves focus away from it. */
  const previousFocus = document.activeElement;
  /** Hidden read-only field that holds the text to select. */
  const field = document.createElement("textarea");
  field.value = text;
  field.readOnly = true;
  field.style.cssText = "position:fixed;inset-block-start:0;opacity:0";
  /** Open modal dialog that holds the focus, or the body; a dialog's focus trap must contain the field. */
  const host = previousFocus?.closest("[role=dialog],[role=alertdialog]") ?? document.body;
  host.append(field);
  // Focus without scrolling first: select() alone scrolls a scrolled dialog to the field at its top.
  field.focus({ preventScroll: true });
  field.select();
  try {
    return document.execCommand("copy");
  } finally {
    field.remove();
    if (previousFocus instanceof HTMLElement) {
      previousFocus.focus({ preventScroll: true });
    }
  }
}
