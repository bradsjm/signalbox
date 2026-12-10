// Contract: Settings, Data exports the configuration as a file without secret values, and an
// import of that file into the same gateway reports and applies no change: every preview item is
// unchanged, no secret value is asked for, and the apply returns no created or updated item.
// Defect it catches: an Export button that saves no file or a file with a secret value, an export
// that an import does not read back to the same configuration (a field that export and import
// map differently), or a dialog that does not send the file or apply it.
// Why no stronger test covers it: Go tests round-trip documents through the API without a
// browser, and Vitest covers the preview mapping without the API; only this test runs the
// download, the file input, and the apply against the configuration of the earlier specs.
import { readFile } from "node:fs/promises";
import { expect, test } from "@playwright/test";
import { LIMITED, login, SECRET_NAME, SECRET_VALUE, SERVERS } from "./data";

/** Import result as the API returns it; the test reads only the actions. */
type ImportResult = Record<string, { name: string; action: string }[] | null>;

test("an exported configuration imports back with no changes", async ({ page }) => {
  await login(page);
  await page.goto("/settings?section=data");

  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.getByTestId("export-config").click(),
  ]);
  const path = await download.path();
  const text = await readFile(path, "utf8");
  expect(text).not.toContain(SECRET_VALUE);
  const document = JSON.parse(text) as {
    secrets: string[];
    servers: { slug: string }[];
    clients: { name: string }[];
  };
  expect(document.secrets).toContain(SECRET_NAME);
  expect(document.servers.map((server) => server.slug)).toContain(SERVERS.remote.slug);
  expect(document.clients.map((client) => client.name)).toContain(LIMITED.client);

  await page.getByTestId("import-config").click();
  const dialog = page.getByRole("dialog");
  await dialog.getByTestId("import-file").setInputFiles(path);
  await expect(dialog.getByTestId("import-preview")).toBeVisible();
  await expect(dialog.getByTestId("import-errors")).toHaveCount(0);
  await expect(dialog.getByTestId("import-secret-value")).toHaveCount(0);
  await expect(dialog.locator('[data-action="create"], [data-action="update"]')).toHaveCount(0);
  await expect(
    dialog.locator('[data-group="servers"][data-action="unchanged"]', {
      hasText: SERVERS.remote.slug,
    }),
  ).toHaveCount(1);
  await expect(
    dialog.locator('[data-group="clients"][data-action="unchanged"]', {
      hasText: LIMITED.client,
    }),
  ).toHaveCount(1);

  const applied = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/v1/config/import" &&
      response.request().method() === "POST",
  );
  await dialog.getByTestId("apply-import").click();
  const response = await applied;
  expect(response.status()).toBe(200);
  const result = (await response.json()) as ImportResult;
  const changed = ["servers", "profiles", "clients", "registries", "secrets"].flatMap((key) =>
    (result[key] ?? []).filter((item) => item.action !== "unchanged"),
  );
  expect(changed).toEqual([]);
  await expect(dialog).toBeHidden();
});
