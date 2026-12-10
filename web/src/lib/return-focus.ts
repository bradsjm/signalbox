/** Focusable controls, for the focus target after a dialog closes. */
const FOCUSABLE =
  "a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex='-1'])";

/**
 * Returns the focus target for a dialog close, for the `finalFocus` prop of a dialog: the control
 * that opened the dialog while it is still on the page, else the first control of its nearest
 * ancestor that still is. A control can leave the page while the dialog is open, for example a
 * Create token button once the client has a token, or Sign in once the server is ready; without
 * this the focus would fall to the page body. A menu item stands for the button of its menu, which
 * names it in `aria-labelledby`. Any other control outside `main`, such as a confirmation, keeps
 * the default.
 */
export function returnFocusOf(focused: Element | null): () => HTMLElement | true {
  /** Open menu of a focused menu item. */
  const menu = focused?.closest('[role="menu"]');
  /** Control on the page that requested the token. */
  const origin = menu
    ? document.getElementById(menu.getAttribute("aria-labelledby") ?? "")
    : focused;
  /** Ancestors of the origin up to `main`, nearest first, recorded while the origin is on the page. */
  const chain: Element[] = [];
  if (origin?.closest("main")) {
    for (let node: Element | null = origin; node && node.tagName !== "MAIN"; ) {
      chain.push(node);
      node = node.parentElement;
    }
  }
  return () => {
    /** One recorded ancestor, nearest first. */
    for (const node of chain) {
      if (!node.isConnected) {
        continue;
      }
      if (node === origin && node instanceof HTMLElement) {
        return node;
      }
      /** First control inside the ancestor. */
      const target = node.querySelector<HTMLElement>(FOCUSABLE);
      if (target) {
        return target;
      }
    }
    return true;
  };
}
