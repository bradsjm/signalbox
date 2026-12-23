// Contract (A3): a user adds each server kind (container stdio, container HTTP, remote, npm,
// PyPI, and an npm server from a pasted npx snippet) through the wizard without typing JSON; the test step lists the discovered tools before
// the server is created; the created server reaches Ready. A click outside or Escape does not
// discard the entered input (A3).
// Defect it catches: a wizard step, field, or request body that breaks one kind, a test step that
// shows no tools, a created server that never starts, or a dismiss that drops the input.
// Why no stronger test covers it: Vitest covers the pure form helpers with fake data; only this
// test drives the real dialog against real containers, packages, and a remote server.
import { expect, type Locator, type Page, test } from "@playwright/test";
import {
  chooseSource,
  ECHO_IMAGE,
  login,
  NPM_PACKAGE,
  PYPI_PACKAGE,
  REMOTE_URL,
  recordApiBodies,
  SECRET_NAME,
  SECRET_VALUE,
  SERVERS,
} from "./data";

test.describe.configure({ mode: "serial" });

// Registry lookups return no suggestions, so the suite needs no internet and no list covers Next.
test.beforeEach(async ({ page }) => {
  await page.route("**/api/v1/lookup/**", (route) => route.fulfill({ json: [] }));
});

/** Source card of the wizard step 1 by its accessible name. */
type Source = RegExp;

/** Timeout for a container server that needs no download. */
const READY_MS = 60_000;

/** Timeout for a package server: the runner image and the package must download first. */
const READY_PACKAGE_MS = 180_000;

/** Opens the wizard on the Servers page and picks the source card, which opens step 2. */
async function startWizard(page: Page, source: Source) {
  await page.goto("/servers");
  await page.getByRole("button", { name: "Add server" }).click();
  const dialog = page.getByRole("dialog", { name: "Add server" });
  await chooseSource(dialog, source);
  return dialog;
}

/** Fills step 3, runs the test on step 4, checks the tool list, and creates the server. */
async function finishWizard(
  page: Page,
  dialog: Locator,
  server: { slug: string; displayName: string; tool: string },
  readyMs: number,
) {
  await dialog.getByRole("button", { name: "Next" }).click();
  await dialog.getByLabel("Tool prefix", { exact: true }).fill(server.slug);
  await dialog.getByLabel("Display name", { exact: true }).fill(server.displayName);
  await dialog.getByRole("button", { name: "Next" }).click();

  const tools = dialog.getByRole("list", { name: "Discovered tools" });
  await expect(tools.getByText(server.tool, { exact: true })).toBeVisible({ timeout: readyMs });

  await dialog.getByRole("button", { name: "Create and start" }).click();
  await expect(dialog).toBeHidden();

  // The grid lists the new server; its state is the API enum value that the grid renders.
  await expect(page.getByRole("link", { name: server.displayName, exact: true })).toBeVisible();
  await expect
    .poll(
      async () => {
        const response = await page.request.get("/api/v1/servers");
        const servers = (await response.json()) as { slug: string; status: { state: string } }[];
        return servers.find((candidate) => candidate.slug === server.slug)?.status.state;
      },
      { timeout: readyMs },
    )
    .toBe("Ready");
}

test("container stdio server", async ({ page }) => {
  await login(page);
  const dialog = await startWizard(page, /^Docker image \(stdio\)/);
  await dialog.getByLabel("Image", { exact: true }).fill(ECHO_IMAGE);
  // After step 1, a click outside keeps the wizard, and Escape asks before it discards the input.
  await page.mouse.click(4, 4);
  await page.keyboard.press("Escape");
  const discard = page.getByRole("alertdialog");
  await expect(discard).toBeVisible();
  await discard.getByRole("button", { name: "Cancel" }).click();
  await expect(discard).toBeHidden();
  await expect(dialog.getByLabel("Image", { exact: true })).toHaveValue(ECHO_IMAGE);
  await finishWizard(page, dialog, SERVERS.stdio, READY_MS);
});

test("container HTTP server", async ({ page }) => {
  await login(page);
  const dialog = await startWizard(page, /^Docker image \(HTTP\)/);
  await dialog.getByLabel("Image", { exact: true }).fill(ECHO_IMAGE);
  await dialog.getByRole("button", { name: "Add argument" }).click();
  await dialog.getByRole("button", { name: "Add argument" }).click();
  await dialog.getByLabel("Argument 1", { exact: true }).fill("-transport");
  await dialog.getByLabel("Argument 2", { exact: true }).fill("http");
  await dialog.getByLabel("Container port", { exact: true }).fill("8080");
  await dialog.getByLabel(/^MCP path/).fill("/mcp");
  await finishWizard(page, dialog, SERVERS.http, READY_MS);
});

test("remote server with a bearer token from a secret", async ({ page }) => {
  await login(page);
  const dialog = await startWizard(page, /^Remote server/);
  // A4: responses about a server that references the secret must not contain its value.
  // Recording starts after the wizard's page navigation; later page changes are client-side.
  const bodies = await recordApiBodies(page);
  await dialog.getByLabel("URL", { exact: true }).fill(REMOTE_URL);
  await dialog.getByRole("combobox", { name: "Authentication" }).click();
  await page.getByRole("option", { name: "Bearer token from a secret" }).click();
  await dialog.getByRole("combobox", { name: "Bearer token secret" }).click();
  // The option name ends with the servers that use the secret, if any.
  await page.getByRole("option", { name: new RegExp(`^${SECRET_NAME}`) }).click();
  await finishWizard(page, dialog, SERVERS.remote, READY_MS);

  await page.getByRole("link", { name: SERVERS.remote.displayName, exact: true }).click();
  await page.getByRole("tab", { name: "Settings" }).click();
  await expect(page.getByLabel("URL", { exact: true })).toHaveValue(REMOTE_URL);
  const recorded = await bodies();
  expect(recorded.filter((body) => body.includes(SECRET_VALUE))).toEqual([]);
  // The recorder saw the server list and the server detail: more than one body holds the new slug.
  expect(
    recorded.filter((body) => body.includes(`"slug":"${SERVERS.remote.slug}"`)).length,
  ).toBeGreaterThan(1);
});

test("npm package server", async ({ page }) => {
  await login(page);
  const dialog = await startWizard(page, /^npm package/);
  await dialog.getByLabel("Package name", { exact: true }).fill(NPM_PACKAGE.name);
  await dialog.getByLabel(/^Version/).fill(NPM_PACKAGE.version);
  await finishWizard(page, dialog, SERVERS.npm, READY_PACKAGE_MS);
});

test("PyPI package server", async ({ page }) => {
  await login(page);
  const dialog = await startWizard(page, /^PyPI package/);
  await dialog.getByLabel("Package name", { exact: true }).fill(PYPI_PACKAGE.name);
  await dialog.getByLabel(/^Version/).fill(PYPI_PACKAGE.version);
  await finishWizard(page, dialog, SERVERS.pypi, READY_PACKAGE_MS);
});

test("npm package server from a pasted npx snippet", async ({ page }) => {
  await login(page);
  await page.goto("/servers");
  await page.getByRole("button", { name: "Add server" }).click();
  const dialog = page.getByRole("dialog", { name: "Add server" });
  await dialog
    .getByLabel("Paste a command, URL, or MCP config", { exact: true })
    .fill(`npx -y ${NPM_PACKAGE.name}@${NPM_PACKAGE.version}`);
  await expect(dialog.getByTestId("snippet-result")).toContainText(NPM_PACKAGE.name);
  await dialog.getByRole("button", { name: "Next" }).click();
  // The gateway parser fills step 2 with the package of the snippet.
  await expect(dialog.getByRole("heading", { name: "Configuration" })).toBeVisible();
  await expect(dialog.getByLabel("Package name", { exact: true })).toHaveValue(NPM_PACKAGE.name);
  await expect(dialog.getByLabel(/^Version/)).toHaveValue(NPM_PACKAGE.version);
  await finishWizard(page, dialog, SERVERS.snippet, READY_PACKAGE_MS);
});
