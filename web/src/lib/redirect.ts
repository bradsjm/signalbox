/**
 * Returns the path when it is a same-origin path (one leading slash, no second slash or
 * backslash after it), otherwise undefined. The login page uses it so a crafted `redirect`
 * search parameter cannot send the user to another site after login.
 */
export function safeRedirect(raw: string | undefined): string | undefined {
  if (raw?.startsWith("/") && !raw.startsWith("//") && !raw.startsWith("/\\")) {
    return raw;
  }
  return undefined;
}
