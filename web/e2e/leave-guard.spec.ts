// Contract: an edit form with unsaved changes holds an in-app navigation until the admin answers
// the leave dialog. Cancel keeps the page and the typed value; the destroy button leaves. A clean
// form navigates at once.
// Defect it catches: a missing or disabled navigation blocker, so a sidebar link silently drops the
// edits, or a blocker that also stops a clean form.
// Why no stronger test covers it: the Vitest suite runs without a DOM or a router, and no other
// spec navigates away from a dirty form.
import { expect, test } from "@playwright/test";
import { login } from "./data";

test("a dirty form asks before a sidebar link leaves it, and a clean form does not", async ({
  page,
}) => {
  await login(page);
  await page.goto("/settings?section=general");
  const field = page.locator("#general-public-url");
  const serversLink = page.getByRole("navigation", { name: "Main" }).locator('a[href="/servers"]');
  const dialog = page.getByRole("alertdialog");

  await field.fill("https://unsaved.example");
  await serversLink.click();
  await expect(dialog).toBeVisible();
  await dialog.locator('[data-slot="alert-dialog-cancel"]').click();
  await expect(dialog).toBeHidden();
  await expect(page).toHaveURL(/\/settings\?section=general$/);
  await expect(field).toHaveValue("https://unsaved.example");

  await serversLink.click();
  await dialog.locator('[data-variant="destroy"]').click();
  await expect(page).toHaveURL(/\/servers$/);

  await page.goto("/settings?section=general");
  await expect(field).toBeVisible();
  await serversLink.click();
  await expect(page).toHaveURL(/\/servers$/);
  await expect(dialog).toHaveCount(0);
});
