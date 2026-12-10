// Contract (A4): a secret value that the user types in the UI is never returned by any API
// response and never rendered again; only the name is shown after a reload. The A3 remote test
// checks the server responses that reference this secret (wizard, server list, server detail).
// Defect it catches: an API response or UI view that echoes a stored secret value.
// Why no stronger test covers it: Go tests check the secret endpoints one by one; only this
// test sees every response that the real UI triggers, including list and detail requests.
import { expect, test } from "@playwright/test";
import { login, recordApiBodies, SECRET_NAME, SECRET_VALUE } from "./data";

test.describe.configure({ mode: "serial" });

test("a created secret value appears in no API response and no screen", async ({ page }) => {
  await login(page);

  await page.goto("/settings?section=secrets");
  const bodies = await recordApiBodies(page);
  await page.getByRole("button", { name: "New secret" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Name", { exact: true }).fill(SECRET_NAME);
  await dialog.getByLabel("Value", { exact: true }).fill(SECRET_VALUE);
  const created = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/v1/secrets" &&
      response.request().method() === "POST",
  );
  await dialog.getByRole("button", { name: "Create secret" }).click();
  expect((await created).status()).toBe(201);
  await expect(dialog).toBeHidden();
  await expect(page.getByRole("cell", { name: SECRET_NAME, exact: true })).toBeVisible();

  await page.reload();
  await expect(page.getByRole("cell", { name: SECRET_NAME, exact: true })).toBeVisible();
  await expect(page.locator("body")).not.toContainText(SECRET_VALUE);
  // The inputs of the page hold no value either: a secret has no value field outside the dialogs.
  await expect(page.locator(`input[value="${SECRET_VALUE}"]`)).toHaveCount(0);

  const recorded = await bodies();
  expect(recorded.length).toBeGreaterThan(3);
  expect(recorded.filter((body) => body.includes(SECRET_VALUE))).toEqual([]);
  expect(recorded.some((body) => body.includes(SECRET_NAME))).toBe(true);
});
