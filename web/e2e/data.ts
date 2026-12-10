// Fixture data shared by the end-to-end specs. The specs run in one order against one
// gateway (see playwright.config.ts), so later specs reuse what earlier specs created.
import { expect, type Locator, type Page, type Response } from "@playwright/test";

/** Admin password that the setup spec sets and every later spec logs in with. */
export const ADMIN_PASSWORD = "e2e-admin-password-1";

/** Secret created by the A4 spec and used by the remote server in the A3 spec. */
export const SECRET_NAME = "e2e-token";

/** Value of the secret; the A4 spec proves that no API response contains it. */
export const SECRET_VALUE = "e2e-secret-value-7f3a";

/** Echo fixture image that `scripts/e2e.sh` builds. */
export const ECHO_IMAGE = "signalbox-echo-mcp:e2e";

/** Pinned npm package for the A3 npm wizard test (latest stable on 2026-12-06). */
export const NPM_PACKAGE = { name: "@modelcontextprotocol/server-everything", version: "2.4.1" };

/** Pinned PyPI package for the A3 PyPI wizard test (latest stable on 2026-12-06). */
export const PYPI_PACKAGE = { name: "mcp-server-time", version: "2026.12.5" };

/**
 * Records the body of every non-streaming `/api/` response that the page receives from now on.
 * The returned function stops the recording, then waits for all bodies and returns them; a body
 * that cannot be read fails the caller, so an unread response never counts as free of a secret.
 * Start the recording after a navigation, so no response of the previous document is read.
 */
export function recordApiBodies(page: Page): () => Promise<string[]> {
  /** Pending body reads, one per recorded response. */
  const bodies: Promise<string>[] = [];
  /** Response listener that starts one body read per API response. */
  const onResponse = (response: Response) => {
    /** Path of the response URL. */
    const path = new URL(response.url()).pathname;
    /** True for an SSE response, whose body never ends while the page is open. */
    const stream = response.headers()["content-type"]?.includes("text/event-stream");
    if (path.startsWith("/api/") && !stream) {
      bodies.push(response.text());
    }
  };
  page.on("response", onResponse);
  return () => {
    page.off("response", onResponse);
    return Promise.all(bodies);
  };
}

/** URL of the remote echo server that `scripts/e2e.sh` starts on the host. */
export const REMOTE_URL = process.env.E2E_REMOTE_URL ?? "";

/** Slug, display name, and first tool of each server that the A3 spec creates. */
export const SERVERS = {
  stdio: { slug: "e2e-stdio", displayName: "E2E stdio", tool: "echo" },
  http: { slug: "e2e-http", displayName: "E2E http", tool: "echo" },
  remote: { slug: "e2e-remote", displayName: "E2E remote", tool: "echo" },
  npm: { slug: "e2e-npm", displayName: "E2E npm", tool: "echo" },
  pypi: { slug: "e2e-pypi", displayName: "E2E pypi", tool: "get_current_time" },
  snippet: { slug: "e2e-snippet", displayName: "E2E snippet", tool: "echo" },
} as const;

/** Name of the profile and the client that the A6 spec creates. */
export const LIMITED = { profile: "Limited", client: "e2e-limited" } as const;

/**
 * Selects a wizard source card. The radio input is visually hidden, so the click goes to the
 * card label that wraps it.
 */
export async function chooseSource(dialog: Locator, name: RegExp): Promise<void> {
  const radio = dialog.getByRole("radio", { name });
  // The `has` locator is matched inside each label, so it starts at the page, not at the dialog.
  await dialog
    .locator("label")
    .filter({ has: dialog.page().getByRole("radio", { name }) })
    .click();
  await expect(radio).toBeChecked();
}

/** Logs in through the API so the browser context holds a session cookie. */
export async function login(page: Page): Promise<void> {
  const response = await page.request.post("/api/v1/auth/login", {
    data: { password: ADMIN_PASSWORD },
  });
  if (!response.ok()) {
    throw new Error(`login failed with status ${response.status()}`);
  }
}
