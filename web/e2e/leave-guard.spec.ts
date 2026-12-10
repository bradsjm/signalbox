// Contract 1: an edit form with unsaved changes holds an in-app navigation until the admin answers
// the leave dialog. Cancel keeps the page and the typed value; the destroy button leaves. A clean
// form navigates at once.
// Contract 2: Enter in a field of a clean settings form sends no save request; Enter after an edit
// sends one, and a click on Save keeps the focus on Save.
// Defect it catches: a missing or disabled navigation blocker, so a sidebar link silently drops the
// edits, or a blocker that also stops a clean form; a Save button whose `aria-disabled` state still
// lets the implicit submit of Enter through, or a save that remounts the form and drops the focus.
// Why no stronger test covers it: the Vitest suite runs without a DOM or a router, and no other
// spec navigates away from a dirty form or presses Enter in a settings field.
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

test("Enter in a clean settings field sends no save, and Save keeps the focus", async ({
  page,
}) => {
  await login(page);
  /** Saved settings; the stubbed save returns them, so the test changes no stored setting. */
  const settings = await (await page.request.get("/api/v1/settings")).json();
  /** Public URLs of the save requests that the page sent, in order. */
  const saves: string[] = [];
  await page.route("**/api/v1/settings", async (route) => {
    if (route.request().method() !== "PATCH") {
      await route.fallback();
      return;
    }
    saves.push(route.request().postDataJSON().publicURL);
    await route.fulfill({ json: settings });
  });
  await page.goto("/settings?section=general");
  const field = page.locator("#general-public-url");
  const save = page.locator('form button[type="submit"]');
  await expect(field).toHaveValue(settings.publicURL);

  await field.press("Enter");
  await field.fill("https://enter.example");
  await field.press("Enter");
  await expect.poll(() => saves).toEqual(["https://enter.example"]);
  // The form resets to the settings that the save returns; edit only after that reset.
  await expect(field).toHaveValue(settings.publicURL);

  await field.fill("https://click.example");
  await save.click();
  await expect.poll(() => saves).toEqual(["https://enter.example", "https://click.example"]);
  await expect(field).toHaveValue(settings.publicURL);
  await expect(save).toBeFocused();
});
